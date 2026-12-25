// Package fetchtest gives tests a fetch.Client with fake shops instead of the
// internet.
//
//	c := fetchtest.New(t, fetchtest.Shops{
//		"www.proshop.dk": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ... }),
//	})
//	res, err := c.Get(ctx, "https://www.proshop.dk/x/1")
//
// Links look exactly as in production, https included, but no socket is opened. The
// checks on the link itself, redirects, status codes, limits and backoff are the
// real ones. Only the pause between requests is removed.
package fetchtest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/fetch/internal/seam"
)

// Shops maps a host name, exactly as in the link, to the handler that plays it.
type Shops map[string]http.Handler

// New returns a Client that can only reach shops. A request to any other host fails
// both the request and the test.
func New(t testing.TB, shops Shops) *fetch.Client {
	t.Helper()
	return fetch.NewWithTransport(fetch.Options{MinInterval: time.Nanosecond}, seam.New(transport{t, shops}))
}

// Page returns a handler that always answers with body as HTML.
func Page(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(body))
	})
}

type transport struct {
	t     testing.TB
	shops Shops
}

func (tr transport) RoundTrip(req *http.Request) (*http.Response, error) {
	h, ok := tr.shops[req.URL.Host]
	if !ok {
		tr.t.Errorf("request to %s, which is not a fake shop in this test", req.URL)
		return nil, fmt.Errorf("no fake shop for %s", req.URL.Host)
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	in := req.Clone(req.Context())
	in.RequestURI = req.URL.RequestURI()
	if in.Body == nil {
		in.Body = http.NoBody
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, in)
	res := w.Result()
	res.Request = req
	return res, nil
}
