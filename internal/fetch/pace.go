package fetch

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	firstBackoff = time.Minute
	maxBackoff   = time.Hour
	// maxRetryAfter caps what a shop can ask for, so a broken header cannot switch
	// a shop off for good. A day matches the daily refresh.
	maxRetryAfter = 24 * time.Hour
	// maxForbidden is how many refusals in a row are taken to be about single pages.
	maxForbidden = 2
)

// host is the pacing state of one server.
type host struct {
	name string
	// slot holds one token while a request is running.
	slot chan struct{}

	mu      sync.Mutex
	ready   time.Time // earliest start of the next request
	until   time.Time // end of the current cooldown
	refused bool      // the cooldown is for repeated 403s
	strikes int       // 429s and 503s in a row
	denials int       // 403s in a row
}

// cooling returns a BackoffError while a cooldown is running.
func (h *host) cooling() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Now().Before(h.until) {
		return &BackoffError{Host: h.name, Until: h.until, Refused: h.refused}
	}
	return nil
}

// acquire waits for this host's turn. It fails at once during a cooldown.
func (h *host) acquire(ctx context.Context) error {
	if err := h.cooling(); err != nil {
		return err
	}
	select {
	case h.slot <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	// The request we queued behind may have started a cooldown.
	if err := h.cooling(); err != nil {
		<-h.slot
		return err
	}
	h.mu.Lock()
	wait := time.Until(h.ready)
	h.mu.Unlock()
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			<-h.slot
			return ctx.Err()
		}
	}
	return nil
}

// release gives the turn to the next caller, who may start after interval.
func (h *host) release(interval time.Duration) {
	h.mu.Lock()
	h.ready = time.Now().Add(interval)
	h.mu.Unlock()
	<-h.slot
}

// busy starts a cooldown after a 429 or 503. The shop's own Retry-After is honoured; if
// it keeps answering like that, or gives none, the wait doubles each time.
func (h *host) busy(header http.Header) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	wait := min(retryAfter(header, now), maxRetryAfter)
	if wait <= 0 || h.strikes > 0 {
		wait = max(wait, growing(h.strikes))
	}
	h.strikes++
	h.until, h.refused = now.Add(wait), false
	return &BackoffError{Host: h.name, Until: h.until}
}

// forbidden starts a cooldown after a 403 that has a Retry-After, or that is one of
// several in a row. A 403 about an API key does not count as one of those.
func (h *host) forbidden(header http.Header, keyed bool) {
	h.pause(header)
	if keyed {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.denials++; h.denials <= maxForbidden {
		return
	}
	if until := time.Now().Add(growing(h.denials - maxForbidden - 1)); until.After(h.until) {
		h.until, h.refused = until, true
	}
}

// pause starts a cooldown if an error page has a Retry-After.
func (h *host) pause(header http.Header) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	if wait := min(retryAfter(header, now), maxRetryAfter); wait > 0 {
		h.until, h.refused = now.Add(wait), false
	}
}

// growing returns the wait after n earlier refusals: a minute, doubling up to an hour.
func growing(n int) time.Duration { return min(firstBackoff<<min(n, 10), maxBackoff) }

// answered forgets earlier refusals.
func (h *host) answered() {
	h.mu.Lock()
	h.strikes, h.denials = 0, 0
	h.mu.Unlock()
}

// retryAfter reads the header as seconds or as a date. It returns 0 if there is
// none that can be used.
func retryAfter(header http.Header, now time.Time) time.Duration {
	v := strings.TrimSpace(header.Get("Retry-After"))
	if s, err := strconv.ParseInt(v, 10, 64); err == nil {
		return time.Duration(max(0, min(s, int64(maxRetryAfter/time.Second)))) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(0, t.Sub(now))
	}
	return 0
}
