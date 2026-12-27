package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const aMail = "From: Shop <post@shop.example>\r\nSubject: Sent\r\nMessage-ID: <1@shop.example>\r\n\r\nSee https://shop.example/track"

func (s *site) token(cookie *http.Cookie, name string) string {
	s.t.Helper()
	code, b := s.call(cookie, "POST", "/api/tokens/"+name, nil)
	token, _ := b["token"].(string)
	if code != 201 || !strings.HasPrefix(token, "shopcom_") {
		s.t.Fatalf("%d %v", code, b)
	}
	return token
}

// sendMail hands over a mail as a mail service does, which sends no headers of a browser.
func (s *site) sendMail(token, kind, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "https://"+host+"/api/mail", strings.NewReader(body))
	r.Header.Set("Content-Type", kind)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return s.do(r)
}

func TestTokens(t *testing.T) {
	s := newSite(t, noShops(t), false)
	cookie := s.signIn()
	mail, agents := s.token(cookie, "mail"), s.token(cookie, "mcp")
	_, b := s.call(cookie, "GET", "/api/tokens", nil)
	if m := b["tokens"].(map[string]any)["mail"].(map[string]any); m["set"] != true || m["usedAt"] != nil {
		t.Error(m)
	}
	for what, token := range map[string]string{"no": "", "a made-up": "shopcom_AAAA", "the other": agents, "half a": mail[:20]} {
		if w := s.sendMail(token, "message/rfc822", aMail); w.Code != 401 || w.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%s token: %d", what, w.Code)
		}
	}
	if w := s.sendMail(mail, "message/rfc822", aMail); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	if _, b := s.call(cookie, "GET", "/api/tokens", nil); b["tokens"].(map[string]any)["mail"].(map[string]any)["usedAt"] == nil {
		t.Error("the use of the token is not shown")
	}
	// A token opens its own door and no other.
	r := s.request("GET", "/api/items", nil)
	r.Header.Set("Authorization", "Bearer "+agents)
	if w := s.do(r); w.Code != 401 {
		t.Error(w.Code)
	}
	if next := s.token(cookie, "mail"); next == mail || s.sendMail(mail, "message/rfc822", aMail).Code != 401 || s.sendMail(next, "message/rfc822", aMail).Code != 202 {
		t.Error("a new token must replace the old one")
	} else if c, _ := s.call(cookie, "DELETE", "/api/tokens/mail", nil); c != 204 || s.sendMail(next, "message/rfc822", aMail).Code != 401 {
		t.Error("the token still works", c)
	}
	for _, method := range []string{"POST", "DELETE"} {
		if c, _ := s.call(cookie, method, "/api/tokens/other", nil); c != 404 {
			t.Error(method, c)
		}
	}
	if log := s.log.String(); strings.Contains(log, mail) || strings.Contains(log, agents) || strings.Contains(log, "shop.example") {
		t.Error("the log has a token or a mail in it")
	}
}

func TestMail(t *testing.T) {
	s := newSite(t, noShops(t), false)
	cookie := s.signIn()
	token := s.token(cookie, "mail")
	if w := s.sendMail(token, "application/json", "{}"); w.Code != 415 {
		t.Error(w.Code)
	}
	if w := s.sendMail(token, "message/rfc822", "nonsense"); w.Code != 400 {
		t.Error(w.Code)
	}
	if w := s.sendMail(token, "message/rfc822", aMail+strings.Repeat("x", maxMail)); w.Code != 413 {
		t.Error(w.Code)
	}
	for range 2 {
		if w := s.sendMail(token, "message/rfc822", aMail); w.Code != 202 {
			t.Error(w.Code, w.Body)
		}
	}
	_, b := s.call(cookie, "GET", "/api/parcels", nil)
	mails := b["mails"].([]any)
	if len(mails) != 1 || mails[0].(map[string]any)["state"] != "waiting" || len(b["parcels"].([]any)) != 0 {
		t.Fatal(b)
	}
	if c, b := s.call(cookie, "GET", "/api/mails/1", nil); c != 200 || b["links"].([]any)[0] != "https://shop.example/track" {
		t.Error(c, b)
	}
	if c, _ := s.call(cookie, "POST", "/api/mails/1/retry", nil); c != 204 {
		t.Error(c)
	}
	if c, _ := s.call(cookie, "PATCH", "/api/parcels/1", map[string]string{"status": "delivered"}); c != 404 {
		t.Error(c)
	}
}

type withToken struct{ token string }

func (a withToken) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+a.token)
	return http.DefaultTransport.RoundTrip(r)
}

// TestAgent uses the MCP server with a real client.
func TestAgent(t *testing.T) {
	s := newSite(t, noShops(t), false)
	cookie := s.signIn()
	web := httptest.NewServer(s.srv)
	defer web.Close()
	connect := func(token string) (*mcp.ClientSession, error) {
		c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		return c.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: web.URL + "/mcp", HTTPClient: &http.Client{Transport: withToken{token}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	}
	if _, err := connect(s.token(cookie, "mail")); err == nil {
		t.Fatal("the token for mail opens the MCP server")
	}
	agent, err := connect(s.token(cookie, "mcp"))
	if err != nil {
		t.Fatal(err)
	}
	defer agent.Close()
	tools, err := agent.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 9 {
		t.Fatal(tools, err)
	}
	for _, tool := range tools.Tools {
		if a := tool.Annotations; a == nil || !a.ReadOnlyHint && (a.DestructiveHint == nil || *a.DestructiveHint) {
			t.Errorf("%s could destroy something", tool.Name)
		}
	}
	call := func(name string, in map[string]any) (map[string]any, string) {
		t.Helper()
		res, err := agent.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: in})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		said := res.Content[0].(*mcp.TextContent).Text
		if res.IsError {
			return nil, said
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(said), &out); err != nil {
			t.Fatal(err)
		}
		return out, ""
	}
	if _, said := call("add_item", map[string]any{"name": "Desk lamp", "project": "office"}); !strings.Contains(said, "add_project") {
		t.Error(said)
	}
	if out, _ := call("add_project", map[string]any{"name": "Office"}); out["created"] != true {
		t.Error(out)
	}
	out, said := call("add_item", map[string]any{
		"name": "Desk lamp", "shop": "The Lamp Shop", "price": "349,95", "quantity": 2, "project": "office", "buyer": "company", "priority": "later", "notes": "Warm light",
	})
	if said != "" || out["created"] != true {
		t.Fatal(out, said)
	}
	item := out["item"].(map[string]any)
	if item["best_price"] != "349.95 kr" || item["best_shop"] != "The Lamp Shop" || item["project"] != "Office" || item["buyer"] != "company" || item["quantity"] != 2.0 {
		t.Error(item)
	}
	for _, in := range []map[string]any{{}, {"name": "x", "price": "1.299"}, {"name": "x", "quantity": 0}, {"name": "x", "priority": "soon"}, {"name": "x", "colour": "red"}, {"name": "x", "project": "Garden"}} {
		if out, said := call("add_item", in); said == "" || strings.Contains(said, "went wrong") {
			t.Errorf("%v: %v %q", in, out, said)
		}
	}
	if out, said := call("update_item", map[string]any{"id": item["id"], "priority": "now", "project": ""}); said != "" || out["priority"] != "now" || out["project"] != nil || out["notes"] != "Warm light" {
		t.Error(out, said)
	}
	if out, said := call("get_item", map[string]any{"id": item["id"]}); said != "" || len(out["offers"].([]any)) != 1 {
		t.Error(out, said)
	}
	if _, said := call("get_item", map[string]any{"id": 99}); said != "The item was not found." {
		t.Error(said)
	}
	if out, said := call("list_items", nil); said != "" || len(out["items"].([]any)) != 1 {
		t.Error(out, said)
	}
	if out, said := call("get_buying_plan", nil); said != "" || len(out["orders"].([]any)) != 1 {
		t.Error(out, said)
	}
	if out, said := call("list_projects", nil); said != "" || len(out["projects"].([]any)) != 1 {
		t.Error(out, said)
	}
	if out, said := call("list_parcels", nil); said != "" || len(out["parcels"].([]any)) != 0 {
		t.Error(out, said)
	}
	if _, said := call("choose_variant", map[string]any{"id": item["id"], "variant_id": "x"}); said == "" {
		t.Error("there is nothing to choose")
	}
}

func TestProgramsNeedAccessToo(t *testing.T) {
	s := newSite(t, noShops(t), true)
	cookie := s.signIn()
	for path, name := range map[string]string{"/mcp": "mcp", "/api/mail": "mail"} {
		token := s.token(cookie, name)
		r := httptest.NewRequest("POST", "https://"+host+path, strings.NewReader(aMail))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "message/rfc822")
		if w := s.do(r); w.Code != http.StatusForbidden {
			t.Errorf("%s without proof: %d", path, w.Code)
		}
	}
}
