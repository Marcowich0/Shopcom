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
)

// host is the pacing state of one server.
type host struct {
	name string
	// slot holds one token while a request is running.
	slot chan struct{}

	mu      sync.Mutex
	ready   time.Time // earliest start of the next request
	until   time.Time // end of the current cooldown
	strikes int       // refusals in a row
}

// cooling returns a BackoffError while a cooldown is running.
func (h *host) cooling() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Now().Before(h.until) {
		return &BackoffError{Host: h.name, Until: h.until}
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

// refused starts a cooldown after a 429 or 503. The shop's own Retry-After is
// honoured; if it keeps refusing, or gives none, the wait doubles each time.
func (h *host) refused(header http.Header) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	wait := min(retryAfter(header, now), maxRetryAfter)
	if wait <= 0 || h.strikes > 0 {
		wait = max(wait, min(firstBackoff<<min(h.strikes, 10), maxBackoff))
	}
	h.strikes++
	h.until = now.Add(wait)
	return &BackoffError{Host: h.name, Until: h.until}
}

// answered forgets earlier refusals.
func (h *host) answered() {
	h.mu.Lock()
	h.strikes = 0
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
