package auth

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/store"
)

const password = "correct horse battery"

var cheap = Cost{Memory: 64, Passes: 1, Threads: 1}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newAuth(t *testing.T, plain bool) (*Auth, *store.Store, *clock) {
	t.Helper()
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	c := &clock{time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	a, err := New(t.Context(), Options{Store: db, PlainHTTP: plain, Cost: cheap, Now: c.now}, password)
	if err != nil {
		t.Fatal(err)
	}
	return a, db, c
}

func request(c *http.Cookie) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	if c != nil {
		r.AddCookie(c)
	}
	return r
}

func signIn(t *testing.T, a *Auth) *http.Cookie {
	t.Helper()
	c, err := a.SignIn(t.Context(), "me", password)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestFirstPassword(t *testing.T) {
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	o := Options{Store: db, Cost: cheap}
	if _, err := New(t.Context(), o, ""); !errors.Is(err, ErrNoPassword) {
		t.Errorf("without a password: %v", err)
	}
	if _, err := New(t.Context(), o, "eleven char"); !errors.Is(err, ErrWeak) || strings.Contains(err.Error(), "eleven") {
		t.Errorf("a short password: %v", err)
	}
	if _, err := New(t.Context(), o, password); err != nil {
		t.Fatal(err)
	}
	// Later the variable is ignored, whatever it says.
	a, err := New(t.Context(), o, "another long password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SignIn(t.Context(), "me", "another long password"); !errors.Is(err, ErrWrong) {
		t.Errorf("the variable replaced the password: %v", err)
	}
	signIn(t, a)
	if _, err := New(t.Context(), o, ""); err != nil {
		t.Errorf("without the variable: %v", err)
	}
}

func TestPasswordHash(t *testing.T) {
	h := cheap.hash(password)
	if h == cheap.hash(password) {
		t.Error("the salt is always the same")
	}
	if !matches(h, password) || matches(h, password+" ") {
		t.Error("the hash does not tell passwords apart")
	}
	for _, bad := range []string{"", "x", "$argon2id$v=19$m=64,t=0,p=1$AAAA$AAAA", "$argon2id$v=19$m=64,t=1,p=1$AAAA$"} {
		if matches(bad, "") {
			t.Errorf("%q matches", bad)
		}
	}
	if defaultCost.Memory < 19<<10 {
		t.Error("the default cost is too low")
	}
}

func TestCookie(t *testing.T) {
	a, _, _ := newAuth(t, false)
	c := signIn(t, a)
	if c.Name != "__Host-shopcom" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
		t.Errorf("cookie: %+v", c)
	}
	plain, _, _ := newAuth(t, true)
	if c := signIn(t, plain); c.Secure || strings.HasPrefix(c.Name, "__") || !c.HttpOnly {
		t.Errorf("cookie without https: %+v", c)
	}
}

func TestSessionEnds(t *testing.T) {
	a, _, clock := newAuth(t, false)
	if err := a.Check(request(nil)); !errors.Is(err, ErrNoSession) {
		t.Errorf("without a cookie: %v", err)
	}
	c := signIn(t, a)
	forged := *c
	forged.Value = strings.Repeat("A", len(c.Value))
	if err := a.Check(request(&forged)); !errors.Is(err, ErrNoSession) {
		t.Errorf("a made-up token: %v", err)
	}

	clock.t = clock.t.Add(idleFor + time.Hour)
	if err := a.Check(request(c)); !errors.Is(err, ErrNoSession) {
		t.Errorf("after not using it: %v", err)
	}

	c = signIn(t, a)
	start := clock.t
	for clock.t.Sub(start) < absoluteFor-24*time.Hour {
		if err := a.Check(request(c)); err != nil {
			t.Fatalf("after %v of use: %v", clock.t.Sub(start), err)
		}
		clock.t = clock.t.Add(20 * 24 * time.Hour)
	}
	clock.t = start.Add(absoluteFor + time.Hour)
	if err := a.Check(request(c)); !errors.Is(err, ErrNoSession) {
		t.Errorf("after the longest time: %v", err)
	}

	c = signIn(t, a)
	cleared, err := a.SignOut(request(c))
	if err != nil || cleared.MaxAge >= 0 || cleared.Value != "" {
		t.Errorf("signing out: %+v, %v", cleared, err)
	}
	if err := a.Check(request(c)); !errors.Is(err, ErrNoSession) {
		t.Errorf("after signing out: %v", err)
	}
}

func TestTokensAreNotStored(t *testing.T) {
	a, db, _ := newAuth(t, false)
	c := signIn(t, a)
	err := db.View(t.Context(), func(tx *store.Tx) error {
		if _, err := tx.Session(c.Value); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("the token itself is in the database: %v", err)
		}
		_, err := tx.Session(hashToken(c.Value))
		return err
	})
	if err != nil {
		t.Error(err)
	}
}

func TestChangePassword(t *testing.T) {
	a, _, _ := newAuth(t, false)
	here, there := signIn(t, a), signIn(t, a)
	const next = "a new long password"
	if err := a.ChangePassword(request(here), "me", "wrong password", next); !errors.Is(err, ErrWrong) {
		t.Errorf("with a wrong password: %v", err)
	}
	if err := a.ChangePassword(request(here), "me", password, "short"); !errors.Is(err, ErrWeak) {
		t.Errorf("to a short password: %v", err)
	}
	if err := a.ChangePassword(request(here), "me", password, next); err != nil {
		t.Fatal(err)
	}
	if err := a.Check(request(here)); err != nil {
		t.Errorf("this device was signed out: %v", err)
	}
	if err := a.Check(request(there)); !errors.Is(err, ErrNoSession) {
		t.Errorf("the other device is still signed in: %v", err)
	}
	if _, err := a.SignIn(t.Context(), "me", password); !errors.Is(err, ErrWrong) {
		t.Errorf("the old password: %v", err)
	}
	if _, err := a.SignIn(t.Context(), "me", next); err != nil {
		t.Errorf("the new password: %v", err)
	}
}

func TestAttemptsAreLimited(t *testing.T) {
	a, _, clock := newAuth(t, false)
	guess := func(client, p string) time.Duration {
		t.Helper()
		_, err := a.SignIn(t.Context(), client, p)
		var limited *LimitedError
		if errors.As(err, &limited) {
			return limited.Wait
		}
		if p != password && !errors.Is(err, ErrWrong) {
			t.Fatal(err)
		}
		return 0
	}
	for n := range freeAttempts {
		if w := guess("a", "wrong"); w != 0 {
			t.Fatalf("attempt %d had to wait %v", n+1, w)
		}
	}
	last := time.Duration(0)
	for range 12 {
		w := guess("a", password) // the right password does not help either
		if w <= last && last < maxWait || w > maxWait {
			t.Fatalf("waiting %v after %v", w, last)
		}
		last = w
		clock.t = clock.t.Add(w)
		if w := guess("a", "wrong"); w != 0 {
			t.Fatalf("still %v after waiting", w)
		}
	}
	if w := guess("b", password); w != 0 {
		t.Errorf("another client has to wait %v", w)
	}
	clock.t = clock.t.Add(last)
	if w := guess("a", password); w != 0 {
		t.Errorf("after waiting: %v", w)
	}
	for n := range freeAttempts {
		if w := guess("a", "wrong"); w != 0 {
			t.Fatalf("mistakes were not forgotten after signing in: attempt %d waits %v", n+1, w)
		}
	}

	// Many clients together are limited as well, but not for long.
	for n := range 2 * freeAttemptsGlobal {
		if w := guess(fmt.Sprint("bot", n), "wrong"); w > maxWaitGlobal {
			t.Fatalf("everyone waits %v", w)
		}
	}
	if guess("c", password) == 0 {
		t.Error("a crowd can guess without limit")
	}
}

func TestParallelGuessesCount(t *testing.T) {
	a, _, _ := newAuth(t, false)
	var mu sync.Mutex
	var wg sync.WaitGroup
	checked := 0
	for range 50 {
		wg.Go(func() {
			_, err := a.SignIn(t.Context(), "a", "wrong")
			mu.Lock()
			defer mu.Unlock()
			if errors.Is(err, ErrWrong) {
				checked++
			}
		})
	}
	wg.Wait()
	if checked > freeAttempts {
		t.Errorf("%d guesses at once were checked", checked)
	}
}

func TestClientsAreBounded(t *testing.T) {
	a := newAttempts()
	now := time.Now()
	for n := range 3 * maxClients {
		a.all = tally{}
		a.begin(fmt.Sprint(n), now.Add(time.Duration(n)))
	}
	if len(a.clients) > maxClients {
		t.Errorf("%d clients in memory", len(a.clients))
	}
}

func TestClient(t *testing.T) {
	for _, c := range []struct {
		remote, value string
		header        string
		want          string
	}{
		{"192.0.2.1:1234", "", AddressHeader, "192.0.2.1"},
		{"192.0.2.1:1234", "198.51.100.7", AddressHeader, "198.51.100.7"},
		{"192.0.2.1:1234", "198.51.100.7", "", "192.0.2.1"},
		{"192.0.2.1:1234", "198.51.100.7", "X-Real-Ip", "192.0.2.1"},
		{"192.0.2.1:1234", "1.2.3.4, 198.51.100.7", AddressHeader, "198.51.100.7"}, // the first was sent by the visitor
		{"[2001:db8:1:2:3::4]:1", "", "", "2001:db8:1:2::/64"},
		{"[::ffff:192.0.2.1]:1", "", "", "192.0.2.1"},
		{"192.0.2.1:1234", "nonsense", AddressHeader, "unknown"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		r.Header.Set("X-Forwarded-For", "203.0.113.9") // never used
		if c.value != "" {
			r.Header.Set(AddressHeader, c.value)
		}
		if got := Client(r, c.header); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
	}
}
