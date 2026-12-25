package fetch

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/Marcowich0/Shopcom/internal/shop"
)

// testClient sends every request, whatever its host, to one local server.
func testClient(t *testing.T, o Options, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}}
	t.Cleanup(tr.CloseIdleConnections)
	if o.MinInterval == 0 {
		o.MinInterval = time.Nanosecond
	}
	return newClient(o, tr)
}

func TestGet(t *testing.T) {
	c := testClient(t, Options{}, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != UserAgent {
			t.Errorf("User-Agent = %q", got)
		}
		if got := r.Header.Get("Accept-Language"); !strings.HasPrefix(got, "da") {
			t.Errorf("Accept-Language = %q", got)
		}
		if got := r.Header.Get("X-Extra"); got != "1" {
			t.Errorf("X-Extra = %q", got)
		}
		w.Header().Set("Content-Type", "Text/HTML; charset=utf-8")
		_, _ = io.WriteString(w, "<p>blå</p>")
	})
	res, err := c.Get(context.Background(), "http://shop.example/a?b=c", Header("X-Extra", "1"), Header("User-Agent", "Mozilla/5.0"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 200 || res.ContentType != "text/html" || string(res.Body) != "<p>blå</p>" || res.URL.String() != "http://shop.example/a?b=c" {
		t.Errorf("got %d %q %q %s", res.Status, res.ContentType, res.Body, res.URL)
	}
}

func TestPostJSON(t *testing.T) {
	c := testClient(t, Options{}, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || string(b) != `{"a":1}` {
			t.Errorf("got %s %s %s", r.Method, r.Header.Get("Content-Type"), b)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	})
	if _, err := c.PostJSON(context.Background(), "http://shop.example/api", map[string]int{"a": 1}); err != nil {
		t.Fatal(err)
	}
}

func TestStatusErrors(t *testing.T) {
	c := testClient(t, Options{}, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/401":
			w.WriteHeader(401)
		case "/403":
			w.WriteHeader(403)
		case "/404":
			w.WriteHeader(404)
		case "/410":
			w.WriteHeader(410)
		default:
			w.WriteHeader(500)
			_, _ = io.WriteString(w, "why")
		}
	})
	for path, want := range map[string]error{"/401": shop.ErrBlocked, "/403": shop.ErrBlocked, "/404": shop.ErrNotFound, "/410": shop.ErrNotFound} {
		if _, err := c.Get(context.Background(), "http://shop.example"+path); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", path, err, want)
		}
	}
	_, err := c.Get(context.Background(), "http://shop.example/500?key=secret")
	var se *StatusError
	if !errors.As(err, &se) || se.Code != 500 || string(se.Body) != "why" {
		t.Errorf("500: %#v", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("the error shows the query: %v", err)
	}
}

func TestErrorsHideQuery(t *testing.T) {
	c := testClient(t, Options{}, func(w http.ResponseWriter, r *http.Request) {
		conn, _, _ := w.(http.Hijacker).Hijack()
		conn.Close()
	})
	_, err := c.Get(context.Background(), "http://shop.example/a?key=secret")
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("got %v", err)
	}
}

func TestRedirects(t *testing.T) {
	c := testClient(t, Options{}, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hop1":
			http.Redirect(w, r, "/hop2", http.StatusMovedPermanently)
		case "/hop2":
			if r.Header.Get("X-Key") != "k" {
				t.Error("the header was lost on the same host")
			}
			http.Redirect(w, r, "http://other.example/end", http.StatusFound)
		case "/end":
			if r.Host != "other.example" || r.Header.Get("X-Key") != "" {
				t.Errorf("host %s got key %q", r.Host, r.Header.Get("X-Key"))
			}
			_, _ = io.WriteString(w, "end")
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/lan":
			http.Redirect(w, r, "http://192.168.1.1/admin", http.StatusFound)
		case "/port":
			http.Redirect(w, r, "http://shop.example:8080/", http.StatusFound)
		case "/scheme":
			w.Header().Set("Location", "file:///etc/passwd")
			w.WriteHeader(302)
		case "/nowhere":
			w.WriteHeader(302)
		default:
			t.Errorf("reached %s%s", r.Host, r.URL.Path)
		}
	})
	res, err := c.Get(context.Background(), "http://shop.example/hop1", Header("X-Key", "k"))
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Body) != "end" || res.URL.String() != "http://other.example/end" {
		t.Errorf("got %q from %s", res.Body, res.URL)
	}
	for path, want := range map[string]error{"/loop": ErrRedirects, "/lan": ErrForbidden, "/port": ErrForbidden, "/scheme": ErrForbidden} {
		if _, err := c.Get(context.Background(), "http://shop.example"+path); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", path, err, want)
		}
	}
	var se *StatusError
	if _, err := c.Get(context.Background(), "http://shop.example/nowhere"); !errors.As(err, &se) {
		t.Errorf("/nowhere: %v", err)
	}
}

func TestPostRedirect(t *testing.T) {
	c := testClient(t, Options{}, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/303":
			http.Redirect(w, r, "/get", http.StatusSeeOther)
		case "/308":
			http.Redirect(w, r, "/post", http.StatusPermanentRedirect)
		case "/get":
			if r.Method != "GET" || len(b) != 0 {
				t.Errorf("got %s %q", r.Method, b)
			}
		case "/post":
			if r.Method != "POST" || string(b) != "1" {
				t.Errorf("got %s %q", r.Method, b)
			}
		}
	})
	for _, path := range []string{"/303", "/308"} {
		if _, err := c.PostJSON(context.Background(), "http://shop.example"+path, 1); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func gzipped(b []byte) []byte {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	_, _ = z.Write(b)
	_ = z.Close()
	return buf.Bytes()
}

func TestSizeLimit(t *testing.T) {
	big := bytes.Repeat([]byte("a"), 1<<20)
	c := testClient(t, Options{}, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/plain":
			_, _ = w.Write(big)
		case "/encoded":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(gzipped(big))
		case "/file.gz":
			w.Header().Set("Content-Type", "application/gzip")
			_, _ = w.Write(gzipped(big))
		}
	})
	for _, path := range []string{"/plain", "/encoded", "/file.gz"} {
		res, err := c.Get(context.Background(), "http://shop.example"+path, MaxBytes(1<<20))
		if err != nil || !bytes.Equal(res.Body, big) {
			t.Errorf("%s at the limit: %v", path, err)
		}
		if _, err := c.Get(context.Background(), "http://shop.example"+path, MaxBytes(1<<20-1)); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s over the limit: %v, want ErrTooLarge", path, err)
		}
	}
}

func TestTimeout(t *testing.T) {
	c := testClient(t, Options{}, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	if _, err := c.Get(context.Background(), "http://shop.example/", Timeout(20*time.Millisecond)); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v, want a deadline error", err)
	}
}

func TestToUTF8(t *testing.T) {
	latin, _ := charmap.Windows1252.NewEncoder().String("blå €")
	ascii := strings.Repeat("a", 2000)
	tests := []struct{ name, in, contentType, want string }{
		{"utf-8", "blå", "text/html; charset=utf-8", "blå"},
		{"utf-8, wrongly declared", "blå", "text/html; charset=iso-8859-1", "blå"},
		{"utf-8 far down, not declared", ascii + "blå", "text/html", ascii + "blå"},
		{"byte order mark", "\ufeffblå", "text/html", "blå"},
		{"latin, from the header", latin, "text/html; charset=windows-1252", "blå €"},
		{"latin, from the page", `<meta charset="windows-1252">` + latin, "text/html", `<meta charset="windows-1252">blå €`},
		{"latin, not declared", latin, "text/html", "blå €"},
		{"one broken byte in utf-8", "blå\xff", "text/html; charset=utf-8", "blå\ufffd"},
	}
	for _, tt := range tests {
		if got := string(toUTF8([]byte(tt.in), tt.contentType)); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestBinaryIsUntouched(t *testing.T) {
	img := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00}
	c := testClient(t, Options{}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(img)
	})
	res, err := c.Get(context.Background(), "http://shop.example/a.jpg")
	if err != nil || !bytes.Equal(res.Body, img) {
		t.Errorf("got %v, %v", res, err)
	}
}

// answer is an in-memory transport, for tests with fake time.
type answer func(*http.Request) *http.Response

func (f answer) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	return f(r), nil
}

func reply(code int, retryAfter string) *http.Response {
	h := http.Header{}
	if retryAfter != "" {
		h.Set("Retry-After", retryAfter)
	}
	return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(""))}
}

func TestPacing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var running int
		at := map[string][]time.Duration{}
		done := make(chan struct{}, 10)
		c := newClient(Options{MinInterval: 2 * time.Second}, answer(func(r *http.Request) *http.Response {
			key := paceKey(r.URL)
			if key == "a.example" {
				if running++; running > 1 {
					t.Error("two requests to one host at once")
				}
				defer func() { running-- }()
				at[key] = append(at[key], time.Since(start))
				time.Sleep(time.Second)
			} else if time.Since(start) != 0 {
				t.Error("another host had to wait")
			}
			return reply(200, "")
		}))
		urls := []string{"https://a.example/1", "https://www.a.example/2", "https://A.example/3", "https://b.example/"}
		for _, u := range urls {
			go func() {
				if _, err := c.Get(context.Background(), u); err != nil {
					t.Error(err)
				}
				done <- struct{}{}
			}()
		}
		for range urls {
			<-done
		}
		// Each request takes 1 s, and the pause of 2 s follows it.
		want := []time.Duration{0, 3 * time.Second, 6 * time.Second}
		for i, w := range want {
			if at["a.example"][i] != w {
				t.Errorf("requests at %v, want %v", at["a.example"], want)
				break
			}
		}
	})
}

func TestWaitingStopsWithContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sent := 0
		c := newClient(Options{MinInterval: time.Hour}, answer(func(*http.Request) *http.Response {
			sent++
			return reply(200, "")
		}))
		if _, err := c.Get(context.Background(), "https://a.example/"); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		errs := make(chan error, 2)
		for range 2 { // one waits for the pause, one for its turn
			go func() {
				_, err := c.Get(ctx, "https://a.example/")
				errs <- err
			}()
		}
		for range 2 {
			if err := <-errs; !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("got %v", err)
			}
		}
		// The turn must have been given back.
		time.Sleep(time.Hour)
		if _, err := c.Get(context.Background(), "https://a.example/"); err != nil || sent != 2 {
			t.Errorf("after the wait: %v, %d requests", err, sent)
		}
	})
}

func TestBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var next *http.Response
		sent := 0
		c := newClient(Options{MinInterval: time.Second}, answer(func(*http.Request) *http.Response { sent++; return next }))
		// try sends one request and returns how long the host is left alone.
		try := func(res *http.Response) time.Duration {
			t.Helper()
			next = res
			before := sent
			_, err := c.Get(context.Background(), "https://a.example/")
			if sent != before+1 {
				t.Fatalf("%d requests were sent, want 1 (%v)", sent-before, err)
			}
			var be *BackoffError
			if !errors.As(err, &be) {
				if err != nil {
					t.Fatal(err)
				}
				return 0
			}
			return time.Until(be.Until)
		}

		if got := try(reply(429, "30")); got != 30*time.Second {
			t.Errorf("Retry-After in seconds: %v", got)
		}
		// During the cooldown nothing is sent, also for www.
		time.Sleep(29 * time.Second)
		_, err := c.Get(context.Background(), "https://www.a.example/other")
		var be *BackoffError
		if !errors.As(err, &be) || sent != 1 || time.Until(be.Until) != time.Second || be.Host != "a.example" {
			t.Errorf("during the cooldown: %v, %d requests", err, sent)
		}
		time.Sleep(time.Second)
		try(reply(200, ""))

		// Without a usable header the wait doubles, up to an hour.
		for i, want := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
			header := []string{"", "0", "soon", "-5", "", "", "", ""}[i]
			got := try(reply(503, header))
			if got != want*time.Minute {
				t.Errorf("refusal %d: %v, want %v", i+1, got, want*time.Minute)
			}
			time.Sleep(got)
		}
		// Repeated refusals use the longer of the two waits.
		if got := try(reply(429, "10")); got != time.Hour {
			t.Errorf("repeated refusal: %v", got)
		}
		time.Sleep(time.Hour)
		try(reply(200, ""))

		time.Sleep(time.Second)
		if got := try(reply(429, time.Now().Add(5*time.Minute).UTC().Format(http.TimeFormat))); got != 5*time.Minute {
			t.Errorf("Retry-After as a date: %v", got)
		}
		time.Sleep(5 * time.Minute)
		try(reply(200, ""))
		if got := try(reply(429, "999999999999")); got != 24*time.Hour {
			t.Errorf("absurd Retry-After: %v", got)
		}
	})
}

func TestForbidden(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var next *http.Response
		sent := 0
		c := newClient(Options{MinInterval: time.Second}, answer(func(*http.Request) *http.Response { sent++; return next }))
		// try asks once and returns the cooldown it meets, or nil if a request was sent.
		try := func(res *http.Response, opts ...Option) *BackoffError {
			t.Helper()
			next = res
			before := sent
			_, err := c.Get(context.Background(), "https://a.example/", opts...)
			var be *BackoffError
			if errors.As(err, &be) == (sent != before) {
				t.Fatalf("%v, with %d requests", err, sent-before)
			}
			if be == nil && res.StatusCode == 403 && !errors.Is(err, shop.ErrBlocked) {
				t.Fatalf("got %v", err)
			}
			return be
		}
		cooldown := func(want time.Duration, refused bool) {
			t.Helper()
			be := try(reply(200, ""))
			if be == nil {
				t.Fatalf("no cooldown, want %v", want)
			}
			if got := time.Until(be.Until); got != want || be.Refused != refused {
				t.Fatalf("cooldown %v, refused %v, want %v, %v", got, be.Refused, want, refused)
			}
			time.Sleep(want)
		}

		// Two can be about single pages, and an answer in between starts over.
		for _, code := range []int{403, 403, 200, 403, 404, 403, 403, 403} {
			if be := try(reply(code, "")); be != nil {
				t.Fatalf("after %d: %v", code, be)
			}
		}
		for _, minutes := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
			cooldown(minutes*time.Minute, true)
			try(reply(403, ""))
		}
		cooldown(time.Hour, true)
		try(reply(200, ""))

		try(reply(403, "3600"))
		cooldown(time.Hour, false)
		try(reply(500, "90"))
		cooldown(90*time.Second, false)
		try(reply(200, "90"))

		for range 5 { // about the key
			if be := try(reply(403, ""), WithKey()); be != nil {
				t.Fatal(be)
			}
		}
		if be := try(reply(200, "")); be != nil {
			t.Error(be)
		}
	})
}

func TestPaceKey(t *testing.T) {
	for _, group := range [][]string{
		{"https://www.computersalg.dk/i/1", "http://computersalg.dk", "https://www.csmegastore.dk/i/1", "https://CSMEGASTORE.dk./"},
		{"https://www.proshop.dk/", "https://proshop.dk:443/"},
	} {
		for _, link := range group {
			a, _ := url.Parse(group[0])
			b, _ := url.Parse(link)
			if paceKey(a) != paceKey(b) {
				t.Errorf("%s and %s are paced apart", a, b)
			}
		}
	}
}

// A request that was already waiting must not be sent once the host refuses.
func TestBackoffStopsQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sent := 0
		c := newClient(Options{}, answer(func(*http.Request) *http.Response {
			sent++
			time.Sleep(time.Second)
			return reply(429, "60")
		}))
		errs := make(chan error, 3)
		for range 3 {
			go func() {
				_, err := c.Get(context.Background(), "https://a.example/")
				errs <- err
			}()
		}
		for range 3 {
			var be *BackoffError
			if err := <-errs; !errors.As(err, &be) {
				t.Errorf("got %v", err)
			}
		}
		if sent != 1 {
			t.Errorf("%d requests were sent, want 1", sent)
		}
	})
}
