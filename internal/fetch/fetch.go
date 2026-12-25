// Package fetch is the only way out to the internet for shop pages, images and
// exchange rates.
//
//	c := fetch.New(fetch.Options{})
//	res, err := c.Get(ctx, "https://www.example.dk/product/1")
//	res, err = c.Get(ctx, sitemapURL, fetch.MaxBytes(fetch.LargeBody))
//	res, err = c.PostJSON(ctx, apiURL, payload, fetch.Header("Accept", "application/json"))
//
// What it guarantees:
//
//   - Only http and https on ports 80 and 443, and only public IPv4 addresses. The
//     address is checked when connecting, for the first request and every redirect,
//     so neither a redirect nor a changing DNS answer reaches the home network.
//     Proxy settings in the environment are ignored.
//   - One request at a time per host, with a pause after each. Redirects count as
//     requests. www.shop.dk and shop.dk are one host.
//   - After 429 or 503, or any other error with a Retry-After, that host is left alone
//     for as long as it asks. After three refusals (403) in a row it is left alone too,
//     longer each time. Calls in the meantime fail at once with a *BackoffError that
//     says until when. The cooldown lives in memory only.
//   - The body is read in full, up to a limit counted after decompression, and text
//     is converted to UTF-8. Gzipped files, such as sitemap.xml.gz, are unpacked.
//
// Errors work with errors.Is and errors.As: shop.ErrBlocked (401, 403),
// shop.ErrNotFound (404, 410), *BackoffError, *StatusError (any status that is not
// 2xx, except 429 and 503), ErrForbidden, ErrTooLarge. Error texts never include
// the query string of a URL, because it can hold an API key.
//
// Tests of code that uses a Client should use package fetchtest.
package fetch

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html/charset"

	"github.com/Marcowich0/Shopcom/internal/fetch/internal/seam"
	"github.com/Marcowich0/Shopcom/internal/shop"
)

const (
	// UserAgent is honest about being a program and says nothing about its user.
	UserAgent = "PriceListReader/1.0"

	// DefaultBody is the size limit for a page. The largest page seen is 2 MB.
	DefaultBody = 8 << 20
	// LargeBody is a limit for sitemaps, which may be 50 MB by their standard.
	LargeBody = 64 << 20

	maxRedirects = 5
	errorBody    = 64 << 10
)

var (
	// ErrForbidden means the link points somewhere the app must not go.
	ErrForbidden = errors.New("this address is not allowed")
	// ErrTooLarge means the response was larger than the limit.
	ErrTooLarge = errors.New("the response is too large")
	// ErrRedirects means the page kept redirecting.
	ErrRedirects = errors.New("too many redirects")
)

// BackoffError means a shop asked for fewer requests and is left alone until Until.
type BackoffError struct {
	Host  string
	Until time.Time
	// Refused means that the shop did not ask for a pause, but refused several
	// requests in a row.
	Refused bool
}

func (e *BackoffError) Error() string {
	if e.Refused {
		return fmt.Sprintf("%s refuses requests and is left alone until %s", e.Host, e.Until.UTC().Format(time.RFC3339))
	}
	return fmt.Sprintf("%s asked for a pause until %s", e.Host, e.Until.UTC().Format(time.RFC3339))
}

// StatusError is a response with an unexpected status.
type StatusError struct {
	Code int
	// URL is without the query string.
	URL string
	// Body is the start of the response, for APIs that explain the error there.
	Body []byte
}

func (e *StatusError) Error() string { return fmt.Sprintf("%s answered with status %d", e.URL, e.Code) }

// Unwrap returns the shop error the status stands for, if any.
func (e *StatusError) Unwrap() error {
	switch e.Code {
	case http.StatusUnauthorized, http.StatusForbidden:
		return shop.ErrBlocked
	case http.StatusNotFound, http.StatusGone:
		return shop.ErrNotFound
	}
	return nil
}

// Response is a successful (2xx) response, read in full.
type Response struct {
	// URL is the final address, after redirects.
	URL    *url.URL
	Status int
	Header http.Header
	// ContentType is the media type in lower case, without parameters. It is what
	// the server claims; check the bytes before trusting it.
	ContentType string
	// Body is UTF-8 if the content is text.
	Body []byte
}

// Options configures a Client. The zero value is ready to use.
type Options struct {
	// MinInterval is the pause between two requests to one host. Default 1.5 s.
	MinInterval time.Duration
	// Timeout is for one request, not counting the wait for its turn. Default 30 s.
	Timeout time.Duration
}

// Client fetches pages. It is safe for concurrent use. Share one Client in the whole
// app, since the pacing lives in it.
type Client struct {
	opts Options
	http *http.Client

	mu    sync.Mutex
	hosts map[string]*host
}

// New returns a Client that can only reach public addresses.
func New(o Options) *Client { return newClient(o, newTransport()) }

// NewWithTransport is for package fetchtest. No other package can make a
// seam.Transport.
func NewWithTransport(o Options, t seam.Transport) *Client { return newClient(o, t.RoundTripper()) }

func newClient(o Options, rt http.RoundTripper) *Client {
	if o.MinInterval <= 0 {
		o.MinInterval = 1500 * time.Millisecond
	}
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	return &Client{
		opts: o,
		http: &http.Client{
			Transport: rt,
			// Redirects are followed in do, so that each one is checked and paced.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		hosts: map[string]*host{},
	}
}

// Option changes one request.
type Option func(*request)

// Header sets a request header. Headers set this way are dropped when a redirect
// leaves the original host, since they can hold a key. The User-Agent is fixed.
func Header(name, value string) Option {
	return func(r *request) { r.header.Set(name, value) }
}

// MaxBytes sets the size limit of the response.
func MaxBytes(n int64) Option {
	return func(r *request) { r.maxBytes = n }
}

// Timeout replaces Options.Timeout, for large files.
func Timeout(d time.Duration) Option {
	return func(r *request) { r.timeout = d }
}

// WithKey says that the request holds an API key. A refusal (403) is then about the key,
// and does not count towards leaving the host alone.
func WithKey() Option {
	return func(r *request) { r.keyed = true }
}

type request struct {
	method   string
	body     []byte
	header   http.Header
	maxBytes int64
	timeout  time.Duration
	keyed    bool
}

// Get fetches rawURL.
func (c *Client) Get(ctx context.Context, rawURL string, opts ...Option) (*Response, error) {
	return c.do(ctx, rawURL, request{method: http.MethodGet, header: http.Header{}}, opts)
}

// PostJSON sends v as JSON to rawURL.
func (c *Client) PostJSON(ctx context.Context, rawURL string, v any, opts ...Option) (*Response, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	r := request{method: http.MethodPost, body: b, header: http.Header{}}
	r.header.Set("Content-Type", "application/json")
	r.header.Set("Accept", "application/json")
	return c.do(ctx, rawURL, r, opts)
}

func (c *Client) do(ctx context.Context, rawURL string, r request, opts []Option) (*Response, error) {
	r.maxBytes, r.timeout = DefaultBody, c.opts.Timeout
	for _, o := range opts {
		o(&r)
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("%w: the link cannot be read", ErrForbidden)
	}
	for hop := 0; ; hop++ {
		if err := checkURL(u); err != nil {
			return nil, err
		}
		res, next, err := c.hop(ctx, u, r)
		if err != nil || next == nil {
			return res, err
		}
		if hop == maxRedirects {
			return nil, fmt.Errorf("%s: %w", withoutQuery(u), ErrRedirects)
		}
		if next.Host != u.Host || next.Scheme != u.Scheme {
			r.header = http.Header{}
			if r.body != nil {
				r.header.Set("Content-Type", "application/json")
			}
		}
		if res.Status != http.StatusTemporaryRedirect && res.Status != http.StatusPermanentRedirect && r.body != nil {
			r.method, r.body = http.MethodGet, nil
			r.header.Del("Content-Type")
		}
		u = next
	}
}

// hop sends one request when it is the host's turn. For a redirect it returns the
// next address, and a Response with only the status.
func (c *Client) hop(ctx context.Context, u *url.URL, r request) (_ *Response, next *url.URL, err error) {
	h := c.host(u)
	if err := h.acquire(ctx); err != nil {
		return nil, nil, err
	}
	defer h.release(c.opts.MinInterval)

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var body io.Reader
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, u.String(), body)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: the link cannot be read", ErrForbidden)
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "da,en;q=0.7")
	for k, v := range r.header {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", UserAgent)

	res, err := c.http.Do(req)
	if err != nil {
		return nil, nil, requestError(u, err)
	}
	defer res.Body.Close()

	switch res.StatusCode {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return nil, nil, h.busy(res.Header)
	case http.StatusForbidden:
		h.forbidden(res.Header, r.keyed)
	default:
		h.answered()
		if res.StatusCode >= 400 {
			h.pause(res.Header)
		}
	}

	switch res.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		next, err := u.Parse(res.Header.Get("Location"))
		if err != nil || res.Header.Get("Location") == "" {
			return nil, nil, &StatusError{Code: res.StatusCode, URL: withoutQuery(u)}
		}
		return &Response{Status: res.StatusCode}, next, nil
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, errorBody))
		return nil, nil, &StatusError{Code: res.StatusCode, URL: withoutQuery(u), Body: b}
	}

	b, err := readBody(res.Body, r.maxBytes)
	if err != nil {
		return nil, nil, requestError(u, err)
	}
	mediaType, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if isText(mediaType) {
		b = toUTF8(b, res.Header.Get("Content-Type"))
	}
	return &Response{URL: u, Status: res.StatusCode, Header: res.Header, ContentType: mediaType, Body: b}, nil, nil
}

func (c *Client) host(u *url.URL) *host {
	key := paceKey(u)
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.hosts[key]
	if h == nil {
		h = &host{name: key, slot: make(chan struct{}, 1)}
		c.hosts[key] = h
	}
	return h
}

// readBody reads at most limit bytes, and unpacks a gzipped file within the same
// limit. (Compression of the transfer itself is already undone by net/http.)
func readBody(r io.Reader, limit int64) ([]byte, error) {
	b, err := readLimited(r, limit)
	if err != nil || !bytes.HasPrefix(b, []byte{0x1f, 0x8b}) {
		return b, err
	}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("unpack: %w", err)
	}
	return readLimited(z, limit)
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, ErrTooLarge
	}
	return b, nil
}

func isText(mediaType string) bool {
	return mediaType == "" || strings.HasPrefix(mediaType, "text/") ||
		strings.HasSuffix(mediaType, "json") || strings.HasSuffix(mediaType, "xml") ||
		strings.HasSuffix(mediaType, "javascript")
}

// toUTF8 converts text. Text that already is valid UTF-8 is kept whatever the page
// claims, because a wrong claim is more common than another encoding that happens
// to be valid UTF-8.
func toUTF8(b []byte, contentType string) []byte {
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	if utf8.Valid(b) {
		return b
	}
	enc, _, _ := charset.DetermineEncoding(b, contentType)
	out, err := enc.NewDecoder().Bytes(b)
	if err != nil {
		return bytes.ToValidUTF8(b, []byte("\ufffd"))
	}
	return bytes.TrimPrefix(out, []byte("\ufeff"))
}

// requestError names the page without its query string, which *url.Error would show.
func requestError(u *url.URL, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("%s: %w", withoutQuery(u), err)
}

func withoutQuery(u *url.URL) string {
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
}
