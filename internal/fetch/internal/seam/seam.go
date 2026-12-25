// Package seam lets fetchtest replace the network under a fetch.Client. Go's
// internal rule keeps it out of reach of everything outside internal/fetch, so no
// setting or other package can switch the address guard off.
package seam

import "net/http"

// Transport is a replacement for the guarded network.
type Transport struct{ rt http.RoundTripper }

// New wraps rt.
func New(rt http.RoundTripper) Transport { return Transport{rt: rt} }

// RoundTripper returns the wrapped transport.
func (t Transport) RoundTripper() http.RoundTripper { return t.rt }
