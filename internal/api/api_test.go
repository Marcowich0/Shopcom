package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Marcowich0/Shopcom/internal/app"
	"github.com/Marcowich0/Shopcom/internal/auth"
	"github.com/Marcowich0/Shopcom/internal/auth/accesstest"
	"github.com/Marcowich0/Shopcom/internal/currency"
	"github.com/Marcowich0/Shopcom/internal/fetch"
	"github.com/Marcowich0/Shopcom/internal/fetch/fetchtest"
	"github.com/Marcowich0/Shopcom/internal/shop"
	"github.com/Marcowich0/Shopcom/internal/shop/generic"
	"github.com/Marcowich0/Shopcom/internal/store"
)

const (
	password = "correct horse battery"
	host     = "shopcom.example"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// site is a complete server with the real reader for unknown shops behind it.
type site struct {
	t   *testing.T
	srv *Server
	cf  *accesstest.Cloudflare // nil without Access
	log *syncBuffer
}

func newSite(t *testing.T, client *fetch.Client, access bool) *site {
	t.Helper()
	s := &site{t: t, log: &syncBuffer{}}
	log := slog.New(slog.NewJSONHandler(s.log, nil))
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	door, err := auth.New(t.Context(), auth.Options{Store: db, Cost: auth.Cost{Memory: 64, Passes: 1, Threads: 1}}, password)
	if err != nil {
		t.Fatal(err)
	}
	a := app.New(app.Options{Store: db, Log: log, Version: "test", Internet: app.Internet{
		Shops: shop.NewRegistry(generic.New(client)),
		Get:   client.Get,
		Rates: func(context.Context) (currency.Rates, error) { return currency.Rates{}, shop.ErrNotFound },
		Keys:  map[string]string{"farnell": "farnell"},
	}})
	if err := a.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		a.Close()
		db.Close()
	})
	o := Options{App: a, Auth: door, Log: log, Revision: "abc123", Web: fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html><title>Shopcom</title>" + strings.Repeat(" ", 2000))},
		"sw.js":                {Data: []byte("// worker")},
		"manifest.webmanifest": {Data: []byte("{}")},
		"assets/app-1a2b.js":   {Data: []byte(strings.Repeat("export {};", 500))},
	}}
	if access {
		s.cf = accesstest.New(t)
		o.Access = auth.NewAccess(accesstest.Team, accesstest.Audience, log, s.cf)
	}
	if s.srv, err = New(o); err != nil {
		t.Fatal(err)
	}
	return s
}

// noShops is a client for tests that must not fetch anything.
func noShops(t *testing.T) *fetch.Client { return fetchtest.New(t, nil) }

// request makes a request as the web app sends it. body may be nil.
func (s *site) request(method, path string, body any) *http.Request {
	s.t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		r = strings.NewReader(b)
	default:
		j, err := json.Marshal(b)
		if err != nil {
			s.t.Fatal(err)
		}
		r = bytes.NewReader(j)
	}
	req := httptest.NewRequest(method, "https://"+host+path, r)
	if r != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("X-Shopcom", "1")
		req.Header.Set("Origin", "https://"+host)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	if s.cf != nil {
		req.Header.Set(auth.AccessHeader, s.cf.Proof(s.t, accesstest.Claims(time.Now())))
	}
	return req
}

func (s *site) do(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.srv.ServeHTTP(w, r)
	return w
}

func (s *site) signIn() *http.Cookie {
	s.t.Helper()
	w := s.do(s.request("POST", "/api/session", map[string]string{"password": password}))
	if w.Code != http.StatusOK || len(w.Result().Cookies()) != 1 {
		s.t.Fatalf("sign in: %d %s", w.Code, w.Body)
	}
	return w.Result().Cookies()[0]
}

// call sends a request with a session and returns the status and the decoded answer.
func (s *site) call(cookie *http.Cookie, method, path string, body any) (int, map[string]any) {
	s.t.Helper()
	r := s.request(method, path, body)
	r.AddCookie(cookie)
	w := s.do(r)
	var out map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			s.t.Fatalf("%s %s: %v in %s", method, path, err, w.Body)
		}
	}
	return w.Code, out
}

func errorCode(t *testing.T, b []byte) string {
	t.Helper()
	var e struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(b, &e); err != nil || e.Error.Message == "" {
		t.Fatalf("not an error answer: %s (%v)", b, err)
	}
	return e.Error.Code
}

var placeholder = regexp.MustCompile(`\{\w+\}`)

// TestEveryRouteIsProtected walks the real routes, so a new one is covered by itself.
func TestEveryRouteIsProtected(t *testing.T) {
	s := newSite(t, noShops(t), true)
	cookie := s.signIn()
	bare, open := map[string]bool{"GET /health": true}, map[string]bool{"GET /health": true, "GET /session": true, "POST /session": true,
		"GET /session/google": true, "GET /session/google/callback": true,
		"GET /shared/{token}": true, "GET /shared/{token}/images/{line}": true}
	stranger := accesstest.New(t)
	now := time.Now()
	claims := func(key string, v any) map[string]any {
		c := accesstest.Claims(now)
		c[key] = v
		return c
	}
	routes := s.srv.routes()
	if len(routes) < 40 {
		t.Fatalf("only %d routes", len(routes))
	}
	for _, r := range routes {
		name := r.method + " " + r.path
		path := "/api" + placeholder.ReplaceAllString(r.path, "1")
		send := func(change func(*http.Request)) int {
			t.Helper()
			req := s.request(r.method, path, map[string]any{})
			req.AddCookie(cookie)
			change(req)
			w := s.do(req)
			if w.Code >= 400 {
				errorCode(t, w.Body.Bytes())
			}
			return w.Code
		}
		for what, proof := range map[string]string{
			"no":            "",
			"a broken":      "x.y.z",
			"a forged":      stranger.Proof(t, accesstest.Claims(now)),
			"an expired":    s.cf.Proof(t, claims("exp", now.Add(-time.Hour).Unix())),
			"another app's": s.cf.Proof(t, claims("aud", []string{"other"})),
			"another team":  s.cf.Proof(t, claims("iss", "https://other.cloudflareaccess.com")),
		} {
			got := send(func(req *http.Request) {
				req.Header.Del(auth.AccessHeader)
				if proof != "" {
					req.Header.Set(auth.AccessHeader, proof)
				}
			})
			if (got == http.StatusForbidden) == bare[name] {
				t.Errorf("%s with %s proof: %d", name, what, got)
			}
		}
		if r.token != "" { // a program, which TestTokens is about: a session is not enough
			if got := send(func(*http.Request) {}); got != http.StatusUnauthorized {
				t.Errorf("%s without a token: %d", name, got)
			}
			continue
		}
		if got := send(func(req *http.Request) { req.Header.Del("Cookie") }); (got == http.StatusUnauthorized) == open[name] && name != "POST /session" {
			t.Errorf("%s without a session: %d", name, got)
		}
		if got := send(func(req *http.Request) {
			req.Header.Set("Cookie", "__Host-shopcom=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
		}); (got == http.StatusUnauthorized) == open[name] && name != "POST /session" {
			t.Errorf("%s with a made-up session: %d", name, got)
		}
		if r.method == http.MethodGet {
			continue
		}
		for what, change := range map[string]func(http.Header){
			"without the header":        func(h http.Header) { h.Del("X-Shopcom") },
			"without an origin":         func(h http.Header) { h.Del("Origin"); h.Del("Sec-Fetch-Site") },
			"from another site":         func(h http.Header) { h.Set("Sec-Fetch-Site", "cross-site") },
			"from a sister site":        func(h http.Header) { h.Set("Sec-Fetch-Site", "same-site") },
			"from another origin":       func(h http.Header) { h.Set("Origin", "https://evil.example"); h.Del("Sec-Fetch-Site") },
			"from a hidden origin":      func(h http.Header) { h.Set("Origin", "null"); h.Del("Sec-Fetch-Site") },
			"with headers that quarrel": func(h http.Header) { h.Set("Origin", "https://evil.example") },
		} {
			if got := send(func(req *http.Request) { change(req.Header) }); got != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, what, got)
			}
		}
	}
	// The app itself is behind Access too, and so are addresses that do not exist.
	for _, path := range []string{"/", "/plan", "/sw.js", "/assets/app-1a2b.js", "/api/nothing"} {
		r := s.request("GET", path, nil)
		r.Header.Del(auth.AccessHeader)
		if w := s.do(r); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "<title>") {
			t.Errorf("%s without proof: %d", path, w.Code)
		}
	}
}

func TestWithoutKeysNobodyGetsIn(t *testing.T) {
	s := newSite(t, noShops(t), true)
	s.cf.Down.Store(true)
	if w := s.do(s.request("GET", "/api/session", nil)); w.Code != http.StatusServiceUnavailable {
		t.Errorf("status %d", w.Code)
	}
	r := s.request("GET", "/api/health", nil)
	r.Header.Del(auth.AccessHeader)
	if w := s.do(r); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"ok":true,"revision":"abc123"}` {
		t.Errorf("health: %d %s", w.Code, w.Body)
	}
}

func TestSessions(t *testing.T) {
	s := newSite(t, noShops(t), false)
	if w := s.do(s.request("GET", "/api/session", nil)); w.Body.String() != `{"authenticated":false,"method":"password"}` {
		t.Error(w.Body)
	}
	if w := s.do(s.request("POST", "/api/session", map[string]string{"password": "wrong"})); w.Code != 401 || errorCode(t, w.Body.Bytes()) != "unauthorized" {
		t.Error(w.Code, w.Body)
	}
	here, there := s.signIn(), s.signIn()
	if c, b := s.call(here, "GET", "/api/session", nil); c != 200 || b["authenticated"] != true {
		t.Error(c, b)
	}
	if c, b := s.call(here, "POST", "/api/password", map[string]string{"current": password, "next": "short"}); c != 400 {
		t.Error(c, b)
	}
	if c, b := s.call(here, "POST", "/api/password", map[string]string{"current": "wrong", "next": "a new long password"}); c != 401 {
		t.Error(c, b)
	}
	if c, b := s.call(here, "POST", "/api/password", map[string]string{"current": password, "next": "a new long password"}); c != 204 {
		t.Error(c, b)
	}
	if c, _ := s.call(there, "GET", "/api/items", nil); c != 401 {
		t.Errorf("the other device: %d", c)
	}
	if c, _ := s.call(here, "DELETE", "/api/session", nil); c != 204 {
		t.Error(c)
	}
	if c, _ := s.call(here, "GET", "/api/items", nil); c != 401 {
		t.Errorf("after signing out: %d", c)
	}

	limited := false
	for range 10 {
		w := s.do(s.request("POST", "/api/session", map[string]string{"password": "secret-guess"}))
		if w.Code == http.StatusTooManyRequests {
			limited = w.Header().Get("Retry-After") != "" && errorCode(t, w.Body.Bytes()) == "rate_limited"
		}
	}
	if !limited {
		t.Error("guessing is not limited")
	}
	if log := s.log.String(); strings.Contains(log, "secret-guess") || strings.Contains(log, password) || strings.Contains(log, here.Value) {
		t.Error("the log has a secret in it")
	}
}

// TestStrangersDoNotLockOthersOut is about running behind a proxy without Access.
func TestStrangersDoNotLockOthersOut(t *testing.T) {
	s := newSite(t, noShops(t), false)
	from := func(address, password string) int {
		r := s.request("POST", "/api/session", map[string]string{"password": password})
		r.Header.Set("X-Real-Ip", address)
		return s.do(r).Code
	}
	guess := func() {
		for range 10 {
			from("198.51.100.7", "a wrong password")
		}
	}
	s.srv.ClientIPHeader = "X-Real-Ip"
	guess()
	if c := from("198.51.100.7", password); c != 429 {
		t.Errorf("the stranger: %d", c)
	}
	if c := from("203.0.113.9", password); c != 200 {
		t.Errorf("Marc: %d", c)
	}
	// Without the setting, the header proves nothing.
	s.srv.ClientIPHeader = ""
	guess()
	if c := from("203.0.113.10", password); c != 429 {
		t.Errorf("a header that nobody vouches for was believed: %d", c)
	}
}

// TestLinksToTheHomeNetwork uses the real client with its real network guard.
func TestLinksToTheHomeNetwork(t *testing.T) {
	inside := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("a request got through") }))
	defer inside.Close()
	s := newSite(t, fetch.New(fetch.Options{MinInterval: time.Millisecond}), false)
	cookie := s.signIn()
	_, item := s.call(cookie, "POST", "/api/items", map[string]any{"name": "Thing"})
	for _, link := range []string{
		inside.URL, "http://127.0.0.1/", "http://10.0.0.1/admin", "http://192.168.1.1/", "http://172.16.0.1/", "http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.100/", "http://0.0.0.0/", "http://[::1]/", "http://[::ffff:127.0.0.1]/", "http://[fd00::1]/", "http://localhost/",
		"file:///etc/passwd", "gopher://127.0.0.1/", "http://192.0.2.1:22/", "http://user@192.0.2.1/",
	} {
		for path, id := range map[string]any{"/api/items": nil, "/api/items/1/offers": item["id"]} {
			c, b := s.call(cookie, "POST", path, map[string]string{"url": link})
			if c != http.StatusBadRequest {
				t.Errorf("%s %s (%v): %d %v", path, link, id, c, b)
			}
		}
	}
	if strings.Contains(s.log.String(), "meta-data") && strings.Contains(s.log.String(), "?") {
		t.Error("the log has a query in it")
	}
}

func TestRedirectToTheHomeNetwork(t *testing.T) {
	s := newSite(t, fetchtest.New(t, fetchtest.Shops{
		"shop.example": http.RedirectHandler("http://192.168.1.1/admin?token=abc", http.StatusFound),
	}), false)
	c, b := s.call(s.signIn(), "POST", "/api/items", map[string]string{"url": "https://shop.example/x?session=secret"})
	if c != http.StatusBadRequest {
		t.Error(c, b)
	}
	if log := s.log.String(); strings.Contains(log, "secret") || strings.Contains(log, "token") {
		t.Errorf("the log has a query in it: %s", log)
	}
}

const page = `<html><head><title>Lamp</title><script type="application/ld+json">{"@context":"https://schema.org","@type":"Product","name":"Desk Lamp",
"brand":"Lumi","gtin13":"5901234123457","offers":{"@type":"Offer","price":"199.00","priceCurrency":"DKK","availability":"https://schema.org/InStock"}}</script></head></html>`

func TestWholeStory(t *testing.T) {
	s := newSite(t, fetchtest.New(t, fetchtest.Shops{"www.lamps.example": fetchtest.Page(page)}), true)
	cookie := s.signIn()
	must := func(status int, method, path string, body any) map[string]any {
		t.Helper()
		c, b := s.call(cookie, method, path, body)
		if c != status {
			t.Fatalf("%s %s: %d %v", method, path, c, b)
		}
		return b
	}
	link := map[string]string{"url": "https://www.lamps.example/desk?utm_source=x"}
	item := must(201, "POST", "/api/items", link)
	if item["name"] != "Desk Lamp" || item["status"] != "ready" || item["imageUrl"] != nil || item["ean"] != "5901234123457" {
		t.Errorf("item: %v", item)
	}
	for _, list := range []string{"offers", "variants", "history", "searchedShops"} {
		if _, ok := item[list].([]any); !ok {
			t.Errorf("%s is %v", list, item[list])
		}
	}
	must(200, "POST", "/api/items", link)
	must(200, "PATCH", "/api/items/1", map[string]any{"quantity": 3, "brand": nil, "notes": "x"})
	must(202, "POST", "/api/items/1/refresh", nil)
	must(202, "POST", "/api/items/1/search", nil)
	must(202, "POST", "/api/refresh", nil)
	must(200, "PATCH", "/api/offers/1", map[string]any{"priceDkk": 15000, "shippingDkk": 0, "stock": "in_stock"})
	must(200, "PATCH", "/api/shops/web:lamps.example", map[string]any{"shippingFeeDkk": 3900, "freeShippingFromDkk": 100000})
	must(201, "POST", "/api/projects", map[string]any{"name": "Desk"})
	must(200, "POST", "/api/projects", map[string]any{"name": " desk "})
	labelled := must(200, "PATCH", "/api/items/1", map[string]any{"buyer": "company", "projectId": 1})
	if labelled["buyer"] != "company" || labelled["project"].(map[string]any)["name"] != "Desk" {
		t.Errorf("labels: %v, %v", labelled["buyer"], labelled["project"])
	}
	copied := must(201, "POST", "/api/items/1/copy", nil)
	if copied["buyer"] != "personal" || copied["project"] != nil {
		t.Errorf("copy: %v", copied)
	}
	must(204, "DELETE", "/api/items/2", nil)
	plan := must(200, "GET", "/api/plan", nil)
	// The first group is always the personal one.
	order := plan["groups"].([]any)[1].(map[string]any)["orders"].([]any)[0].(map[string]any)
	if order["totalDkk"] != 48900.0 || order["shippingSource"] != "rule" || order["freeShippingRemainingDkk"] != 55000.0 {
		t.Errorf("order: %v", order)
	}
	buy := func(unit int) map[string]any {
		line := map[string]any{"itemId": 1, "offerId": 1, "quantity": 3, "unitDkk": unit}
		return map[string]any{"shopId": order["shopId"], "buyer": "company", "group": "compare", "shippingDkk": 3900, "lines": []any{line}}
	}
	must(409, "POST", "/api/purchases", buy(14000)) // not the price on the list
	must(409, "POST", "/api/shares", buy(14000))
	shared := must(201, "POST", "/api/shares", buy(15000))["share"].(map[string]any)
	if list := must(200, "GET", "/api/shares", nil)["shares"].([]any); len(list) != 1 || shared["totalDkk"] != 48900.0 {
		t.Errorf("shares: %v, %v", shared, list)
	}
	token := strings.TrimPrefix(shared["path"].(string), "/o/")
	// A stranger has the link, but no session.
	w := s.do(s.request("GET", "/api/shared/"+token, nil))
	var seen map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &seen); err != nil || w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("a shared order: %d %s", w.Code, w.Body)
	}
	// Whoever adds a field here makes it public.
	if got := slices.Sorted(maps.Keys(seen)); !slices.Equal(got, []string{"expiresAt", "itemsDkk", "lines", "sharedAt", "shippingDkk", "shippingEstimate", "shopName", "totalDkk"}) {
		t.Errorf("a shared order shows %v", got)
	}
	if got := slices.Sorted(maps.Keys(seen["lines"].([]any)[0].(map[string]any))); !slices.Equal(got, []string{"estimate", "imageUrl", "name", "quantity", "totalDkk", "unitDkk", "url", "variant"}) {
		t.Errorf("a shared line shows %v", got)
	}
	for _, path := range []string{"/api/shared/" + token + "/images/0", "/api/shared/" + token + "/images/x", "/api/shared/" + strings.ToLower(token)} {
		if w := s.do(s.request("GET", path, nil)); w.Code != 404 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	s.do(s.request("GET", "/o/"+token, nil))
	if strings.Contains(s.log.String(), token) {
		t.Error("the log has the token of a shared order in it")
	}
	must(204, "DELETE", "/api/shares/1", nil)
	must(404, "GET", "/api/shared/"+token, nil)
	bought := must(201, "POST", "/api/purchases", buy(15000))
	if bought["purchase"].(map[string]any)["totalDkk"] != 48900.0 {
		t.Errorf("bought: %v", bought)
	}
	if ps := must(200, "GET", "/api/purchases", nil)["purchases"].([]any); len(ps) != 1 {
		t.Errorf("purchases: %v", ps)
	}
	if left := must(200, "GET", "/api/items", nil)["items"].([]any); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
	changed := must(200, "PATCH", "/api/purchases/1", map[string]any{"buyer": "personal", "lines": []any{map[string]any{"itemId": 1, "projectId": nil}}})["purchase"].(map[string]any)
	if changed["buyer"] != "personal" || changed["lines"].([]any)[0].(map[string]any)["project"] != nil {
		t.Errorf("corrected: %v", changed)
	}
	overview := must(200, "GET", "/api/projects", nil)
	if overview["none"].(map[string]any)["spent"].(map[string]any)["personalDkk"] != 45000.0 || overview["shipping"].(map[string]any)["personalDkk"] != 3900.0 {
		t.Errorf("overview: %v", overview)
	}
	must(200, "PATCH", "/api/projects/1", map[string]any{"name": "Office"})
	must(204, "DELETE", "/api/projects/1", nil)
	must(404, "DELETE", "/api/projects/1", nil)
	must(204, "DELETE", "/api/purchases/1", nil)
	must(404, "DELETE", "/api/purchases/1", nil)
	must(204, "PUT", "/api/keys/farnell", map[string]string{"value": "abcdefgh12345678"})
	settings := must(200, "GET", "/api/settings", nil)
	if b, _ := json.Marshal(settings); strings.Contains(string(b), "abcdefgh") {
		t.Error("the key was sent back")
	}
	must(204, "DELETE", "/api/keys/farnell", nil)
	must(404, "PUT", "/api/keys/other", map[string]string{"value": "abcdefgh12345678"})
	must(200, "DELETE", "/api/offers/1", nil)
	must(204, "DELETE", "/api/items/1", nil)
	must(404, "GET", "/api/items/1", nil)
	must(404, "GET", "/api/items/abc", nil)
	must(404, "GET", "/api/images/1", nil)
	must(404, "GET", "/api/nothing", nil)
	if strings.Contains(s.log.String(), "abcdefgh") || strings.Contains(s.log.String(), "utm_source") {
		t.Error("the log has a key or a query in it")
	}
}

func TestStrictBodies(t *testing.T) {
	s := newSite(t, noShops(t), false)
	cookie := s.signIn()
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"nothing":          {"", 400},
		"not JSON":         {"{", 400},
		"an unknown field": {`{"name":"x","isAdmin":true}`, 400},
		"a wrong type":     {`{"name":5}`, 400},
		"a fraction":       {`{"name":"x","quantity":1.5}`, 400},
		"two values":       {`{"name":"x"}{"name":"y"}`, 400},
		"a list":           {`[]`, 400},
		"too much":         {`{"name":"` + strings.Repeat("x", maxBody) + `"}`, 413},
		"no name, no link": {`{}`, 400},
	} {
		if got, b := s.call(cookie, "POST", "/api/items", c.body); got != c.want {
			t.Errorf("%s: %d %v", name, got, b)
		}
	}
	r := s.request("POST", "/api/items", `{"name":"x"}`)
	r.AddCookie(cookie)
	r.Header.Set("Content-Type", "text/plain")
	if w := s.do(r); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("as text: %d", w.Code)
	}
	if got, _ := s.call(cookie, "PATCH", "/api/shops/x", `{"shippingFeeDkk":1}`); got != 400 {
		t.Errorf("half a shipping rule: %d", got)
	}
}

func TestWebApp(t *testing.T) {
	s := newSite(t, noShops(t), false)
	get := func(path string, header ...string) *httptest.ResponseRecorder {
		r := s.request("GET", path, nil)
		for i := 0; i < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		return s.do(r)
	}
	for path, want := range map[string][3]string{ // status, type, caching
		"/":                     {"200", "text/html; charset=utf-8", "no-cache"},
		"/plan":                 {"200", "text/html; charset=utf-8", "no-cache"},
		"/items/12":             {"200", "text/html; charset=utf-8", "no-cache"},
		"/sw.js":                {"200", "text/javascript; charset=utf-8", "no-cache"},
		"/manifest.webmanifest": {"200", "application/manifest+json", "no-cache"},
		"/assets/app-1a2b.js":   {"200", "text/javascript; charset=utf-8", "public, max-age=31536000, immutable"},
		"/assets/old-9f.js":     {"404", "application/json; charset=utf-8", "no-store"},
		"/favicon.ico":          {"404", "application/json; charset=utf-8", "no-store"},
	} {
		w := get(path)
		if got := [3]string{http.StatusText(w.Code), w.Header().Get("Content-Type"), w.Header().Get("Cache-Control")}; got[1] != want[1] || got[2] != want[2] || (w.Code == 200) != (want[0] == "200") {
			t.Errorf("%s: %d %v", path, w.Code, got)
		}
		h := w.Header()
		if !strings.Contains(h.Get("Content-Security-Policy"), "script-src 'self';") || strings.Contains(h.Get("Content-Security-Policy"), "unsafe") ||
			!strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("Referrer-Policy") == "" || h.Get("Permissions-Policy") == "" {
			t.Errorf("%s: headers %v", path, h)
		}
	}
	w := get("/", "Accept-Encoding", "br, gzip")
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("not compressed")
	}
	z, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(z); err != nil || !strings.HasPrefix(string(b), "<!doctype html>") {
		t.Errorf("%.20s, %v", b, err)
	}
	if w := get("/", "Accept-Encoding", "gzip;q=0"); w.Header().Get("Content-Encoding") != "" {
		t.Error("compressed against the browser's wish")
	}
	if w := get("/", "If-None-Match", get("/").Header().Get("ETag")); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Errorf("unchanged: %d", w.Code)
	}
	r := s.request("POST", "/", nil)
	if w := s.do(r); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /: %d", w.Code)
	}
	r = httptest.NewRequest("GET", "http://localhost/", nil)
	if w := s.do(r); w.Header().Get("Strict-Transport-Security") != "" {
		t.Error("HSTS without https")
	}
	r.Header.Set("X-Forwarded-Proto", "https")
	if w := s.do(r); w.Header().Get("Strict-Transport-Security") == "" {
		t.Error("no HSTS with https")
	}
}

func TestCrashIsAnError(t *testing.T) {
	s := newSite(t, noShops(t), false)
	h := s.srv.outermost(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("oh no") }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 500 || errorCode(t, w.Body.Bytes()) != "internal" || strings.Contains(w.Body.String(), "oh no") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
