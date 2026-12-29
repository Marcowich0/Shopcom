package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/auth"
	"github.com/Marcowich0/Shopcom/internal/store"
)

const googleID = "1-a.apps.googleusercontent.com"

// fakeGoogle gives tokens for the code "good", if the verifier fits the challenge.
type fakeGoogle struct {
	t         *testing.T
	challenge string
	claims    map[string]any
	down      bool
	asked     int
}

func (g *fakeGoogle) RoundTrip(r *http.Request) (*http.Response, error) {
	g.asked++
	if g.down {
		return nil, errors.New("connection refused")
	}
	if r.Method != "POST" || r.URL.String() != "https://oauth2.googleapis.com/token" {
		g.t.Errorf("asked %s %s", r.Method, r.URL)
	}
	if err := r.ParseForm(); err != nil {
		g.t.Error(err)
	}
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	answer := func(status int, v any) (*http.Response, error) {
		b, err := json.Marshal(v)
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(b))), Request: r}, err
	}
	if r.PostForm.Get("code") != "good" || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge ||
		r.PostForm.Get("client_id") != googleID || r.PostForm.Get("client_secret") != "shh" ||
		r.PostForm.Get("redirect_uri") != "https://"+host+"/api/session/google/callback" {
		return answer(http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
	}
	b, err := json.Marshal(g.claims)
	if err != nil {
		return nil, err
	}
	return answer(http.StatusOK, map[string]string{"id_token": "e30." + base64.RawURLEncoding.EncodeToString(b) + ".c2ln"})
}

// withGoogle makes a site where Google is used in place of the password.
func withGoogle(t *testing.T) (*site, *fakeGoogle) {
	t.Helper()
	s := newSite(t, noShops(t), false)
	g := &fakeGoogle{t: t, claims: map[string]any{
		"iss": "https://accounts.google.com", "aud": googleID, "exp": time.Now().Add(time.Hour).Unix(),
		"email": "Me@example.com", "email_verified": true,
	}}
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	// Without any password.
	door, err := auth.New(t.Context(), auth.Options{Store: db, Google: auth.NewGoogle(googleID, "shh", "me@example.com", g)}, "")
	if err != nil {
		t.Fatal(err)
	}
	s.srv.Auth = door
	return s, g
}

// start begins to sign in, and returns the cookie and the state.
func (g *fakeGoogle) start(s *site, to string) (*http.Cookie, string) {
	g.t.Helper()
	w := s.do(s.request("GET", "/api/session/google?to="+url.QueryEscape(to), nil))
	at, err := url.Parse(w.Header().Get("Location"))
	if err != nil || w.Code != http.StatusSeeOther || at.Host != "accounts.google.com" || len(w.Result().Cookies()) != 1 {
		g.t.Fatalf("start: %d %s", w.Code, at)
	}
	q := at.Query()
	if strings.Contains(at.String(), "example.com") || q.Get("code_challenge_method") != "S256" {
		g.t.Errorf("a stranger can see the account, or there is no challenge: %s", at)
	}
	g.challenge = q.Get("code_challenge")
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || !strings.HasPrefix(c.Name, "__Host-") {
		g.t.Errorf("cookie: %s", c)
	}
	return c, q.Get("state")
}

// finish comes back from Google, and returns where it leads and the session, if any.
func finish(s *site, c *http.Cookie, query url.Values) (string, *http.Cookie) {
	s.t.Helper()
	r := s.request("GET", "/api/session/google/callback?"+query.Encode(), nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if c != nil {
		r.AddCookie(c)
	}
	w := s.do(r)
	if w.Code != http.StatusSeeOther {
		s.t.Fatalf("callback: %d %s", w.Code, w.Body)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-shopcom" {
			return w.Header().Get("Location"), c
		}
	}
	return w.Header().Get("Location"), nil
}

func good(state string) url.Values { return url.Values{"code": {"good"}, "state": {state}} }

func TestSignInWithGoogle(t *testing.T) {
	s, g := withGoogle(t)
	if w := s.do(s.request("GET", "/api/session", nil)); w.Body.String() != `{"authenticated":false,"method":"google"}` {
		t.Error(w.Body)
	}
	to := "/share?url=https%3A%2F%2Fshop.example%2Fx%3Fa%3D1&title=A+lamp"
	c, state := g.start(s, to)
	at, session := finish(s, c, good(state))
	if at != to || session == nil {
		t.Fatalf("led to %s, session %v", at, session)
	}
	if code, b := s.call(session, "GET", "/api/session", nil); code != 200 || b["authenticated"] != true {
		t.Error(code, b)
	}
	if code, _ := s.call(session, "GET", "/api/items", nil); code != 200 {
		t.Error(code)
	}
	if log := s.log.String(); strings.Contains(log, state) || strings.Contains(log, "lamp") {
		t.Error("the log shows the query")
	}
	// The password is no way around it.
	for _, path := range []string{"/api/session", "/api/password"} {
		body := map[string]string{"password": password}
		if path == "/api/password" {
			body = map[string]string{"current": password, "next": "a new long password"}
		}
		if code, _ := s.call(session, "POST", path, body); code != http.StatusNotFound {
			t.Errorf("POST %s: %d", path, code)
		}
	}
}

func TestGoogleRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*fakeGoogle)
		query  func(state string) url.Values
		want   string
	}{
		"another account":      {change: func(g *fakeGoogle) { g.claims["email"] = "you@example.com" }, want: "/plan?google=refused"},
		"no address":           {change: func(g *fakeGoogle) { delete(g.claims, "email") }, want: "/plan?google=refused"},
		"an unproven address":  {change: func(g *fakeGoogle) { g.claims["email_verified"] = false }, want: "/plan?google=refused"},
		"a token for others":   {change: func(g *fakeGoogle) { g.claims["aud"] = "other" }, want: "/plan?google=failed"},
		"a token from others":  {change: func(g *fakeGoogle) { g.claims["iss"] = "https://evil.example" }, want: "/plan?google=failed"},
		"an old token":         {change: func(g *fakeGoogle) { g.claims["exp"] = time.Now().Add(-time.Hour).Unix() }, want: "/plan?google=failed"},
		"a token without end":  {change: func(g *fakeGoogle) { delete(g.claims, "exp") }, want: "/plan?google=failed"},
		"Google is down":       {change: func(g *fakeGoogle) { g.down = true }, want: "/plan?google=failed"},
		"another challenge":    {change: func(g *fakeGoogle) { g.challenge = "x" }, want: "/plan?google=failed"},
		"a made-up code":       {query: func(s string) url.Values { return url.Values{"code": {"bad"}, "state": {s}} }, want: "/plan?google=failed"},
		"no code":              {query: func(s string) url.Values { return url.Values{"state": {s}} }, want: "/plan?google=failed"},
		"cancelled":            {query: func(s string) url.Values { return url.Values{"error": {"access_denied"}, "state": {s}} }, want: "/plan"},
		"someone else's state": {query: func(string) url.Values { return good("x") }, want: "/?google=failed"},
		"no state":             {query: func(string) url.Values { return url.Values{"code": {"good"}} }, want: "/?google=failed"},
	} {
		t.Run(name, func(t *testing.T) {
			s, g := withGoogle(t)
			cookie, state := g.start(s, "/plan")
			if c.change != nil {
				c.change(g)
			}
			query := good(state)
			if c.query != nil {
				query = c.query(state)
			}
			if at, session := finish(s, cookie, query); at != c.want || session != nil {
				t.Errorf("led to %s, session %v", at, session)
			}
		})
	}
	s, g := withGoogle(t)
	_, state := g.start(s, "/plan")
	if at, session := finish(s, nil, good(state)); at != "/?google=failed" || session != nil || g.asked != 0 {
		t.Errorf("without the cookie: led to %s, session %v, asked Google %d times", at, session, g.asked)
	}
}

func TestGoogleLeadsOnlyToShopcom(t *testing.T) {
	s, g := withGoogle(t)
	for _, to := range []string{"", "https://evil.example/", "//evil.example", `/\evil.example`, "/\t/evil.example", "evil", "/api/items", "/" + strings.Repeat("a", 5000)} {
		c, state := g.start(s, to)
		if at, _ := finish(s, c, good(state)); at != "/" {
			t.Errorf("%.30q led to %s", to, at)
		}
	}
}

func TestGoogleIsOffWithAPassword(t *testing.T) {
	s := newSite(t, noShops(t), false)
	for _, path := range []string{"/api/session/google", "/api/session/google/callback?code=good&state=x"} {
		if w := s.do(s.request("GET", path, nil)); w.Code != http.StatusNotFound || len(w.Result().Cookies()) != 0 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}
