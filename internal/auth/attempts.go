package auth

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	// A client may be wrong this often before it has to wait, and all clients
	// together this often. The wait doubles with each further mistake.
	freeAttempts       = 5
	freeAttemptsGlobal = 25

	firstWait = 15 * time.Second
	maxWait   = time.Hour
	// maxWaitGlobal is short, so that a stranger cannot lock Marc out for long.
	maxWaitGlobal = 5 * time.Minute

	// forgetAfter is when mistakes stop counting.
	forgetAfter = 24 * time.Hour
	maxClients  = 1000
)

// attempts limits how fast passwords can be guessed. It lives in memory.
type attempts struct {
	mu      sync.Mutex
	clients map[string]*tally
	all     tally
}

type tally struct {
	wrong int
	last  time.Time
	until time.Time // no attempts before this
}

func newAttempts() *attempts { return &attempts{clients: map[string]*tally{}} }

// begin counts an attempt as wrong, or returns how long the client has to wait first.
func (a *attempts) begin(client string, now time.Time) (wait time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.clients[client]
	if t == nil {
		t = &tally{}
	}
	for _, t := range []*tally{t, &a.all} {
		if now.Sub(t.last) > forgetAfter {
			*t = tally{}
		}
		wait = max(wait, t.until.Sub(now))
	}
	if wait > 0 {
		return wait
	}
	a.makeRoom(now)
	a.clients[client] = t
	t.add(now, freeAttempts, maxWait)
	a.all.add(now, freeAttemptsGlobal, maxWaitGlobal)
	return 0
}

func (t *tally) add(now time.Time, free int, most time.Duration) {
	t.wrong++
	t.last = now
	if over := t.wrong - free; over >= 0 {
		t.until = now.Add(min(firstWait<<min(over, 12), most))
	}
}

// succeed forgets the mistakes of a client that knew the password in the end.
func (a *attempts) succeed(client string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.clients[client]; t != nil {
		a.all.wrong = max(0, a.all.wrong-t.wrong)
		if a.all.wrong < freeAttemptsGlobal {
			a.all.until = time.Time{}
		}
		delete(a.clients, client)
	}
}

// makeRoom keeps the number of clients bounded. When there are too many, the oldest is
// dropped; the limit for all together still holds.
func (a *attempts) makeRoom(now time.Time) {
	if len(a.clients) < maxClients {
		return
	}
	oldest, seen := "", now
	for c, t := range a.clients {
		if now.Sub(t.last) > forgetAfter {
			delete(a.clients, c)
		} else if !t.last.After(seen) {
			oldest, seen = c, t.last
		}
	}
	if len(a.clients) >= maxClients {
		delete(a.clients, oldest)
	}
}

// Client names who sent r, for the limit on attempts. Behind a proxy every connection
// comes from the proxy, and the visitor's address is in a header. Anyone can write a
// header, so header must be empty unless something in front of Shopcom is known to set
// it. When a header holds a list, the last address is the one that the proxy itself saw.
func Client(r *http.Request, header string) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if header != "" {
		if h := r.Header.Get(header); h != "" {
			host = strings.TrimSpace(h[strings.LastIndexByte(h, ',')+1:])
		}
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return "unknown"
	}
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		// One home has a whole /64 to choose addresses from.
		p, _ := ip.Prefix(64)
		return p.String()
	}
	return ip.String()
}
