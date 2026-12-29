// Package api serves the JSON API of docs/api.md and the web app over HTTP.
//
// Every request passes the same checks in the same order: Cloudflare Access, the
// headers that rule out other websites (for requests that change something), and the
// session. Programs, which have no session, bring a token instead of the last two. A route
// is protected unless it says otherwise in Server.routes.
package api

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"runtime/debug"
	"time"

	"github.com/Marcowich0/Shopcom/internal/app"
	"github.com/Marcowich0/Shopcom/internal/auth"
	"github.com/Marcowich0/Shopcom/internal/mcpserver"
)

// Options configures a Server.
type Options struct {
	App  *app.App
	Auth *auth.Auth
	// Access checks for proof from Cloudflare. Nil switches that off.
	Access *auth.Access
	// ClientIPHeader is where a proxy puts the visitor's address, if Access is off.
	ClientIPHeader string
	// Web holds the built web app.
	Web      fs.FS
	Log      *slog.Logger
	Revision string
}

// Server is the HTTP handler.
type Server struct {
	Options
	handler http.Handler
}

// New returns a Server.
func New(o Options) (*Server, error) {
	s := &Server{Options: o}
	web, err := newWebApp(o.Web)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	for _, r := range s.routes() {
		mux.Handle(r.method+" /api"+r.path, s.protect(r))
	}
	agents := mcpserver.New(o.App, o.Log, o.Revision)
	mux.Handle(mcpPath, s.access(s.withToken(auth.TokenMCP, func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set("Cache-Control", "no-store")
		agents.ServeHTTP(w, r)
		return nil
	})))
	mux.Handle("/api/", s.access(func(w http.ResponseWriter, r *http.Request) error {
		return &app.Error{Code: app.CodeNotFound, Message: "There is no such address in the API."}
	}))
	mux.Handle("/", s.access(web.serve))
	s.handler = s.outermost(mux)
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// mcpPath is where agents find the MCP server. It is not under /api, since it is not part
// of the contract with the web app.
const mcpPath = "/mcp"

// handler is a request handler whose error becomes the answer.
type handler func(http.ResponseWriter, *http.Request) error

type route struct {
	method, path string
	handle       handler
	// open routes work without a session, and bare ones also without Cloudflare
	// Access.
	open, bare bool
	// token names the token that a program needs for this route, in place of a session.
	token string
}

func (s *Server) routes() []route {
	return []route{
		{method: "GET", path: "/health", handle: s.health, open: true, bare: true},
		{method: "GET", path: "/session", handle: s.session, open: true},
		{method: "POST", path: "/session", handle: s.signIn, open: true},
		{method: "DELETE", path: "/session", handle: s.signOut},
		// Two pages that the browser goes to, and back from Google.
		{method: "GET", path: "/session/google", handle: s.startGoogle, open: true},
		{method: "GET", path: "/session/google/callback", handle: s.finishGoogle, open: true},
		{method: "POST", path: "/password", handle: s.changePassword},

		{method: "GET", path: "/items", handle: s.items},
		{method: "POST", path: "/items", handle: s.addItem},
		{method: "GET", path: "/items/{id}", handle: s.item},
		{method: "PATCH", path: "/items/{id}", handle: s.changeItem},
		{method: "DELETE", path: "/items/{id}", handle: s.deleteItem},
		{method: "POST", path: "/items/{id}/variant", handle: s.chooseVariant},
		{method: "POST", path: "/items/{id}/search", handle: s.searchItem},
		{method: "POST", path: "/items/{id}/refresh", handle: s.refreshItem},
		{method: "POST", path: "/items/{id}/copy", handle: s.copyItem},
		{method: "POST", path: "/items/{id}/offers", handle: s.addOffer},
		{method: "PATCH", path: "/offers/{id}", handle: s.changeOffer},
		{method: "DELETE", path: "/offers/{id}", handle: s.deleteOffer},
		{method: "POST", path: "/refresh", handle: s.refresh},

		{method: "GET", path: "/plan", handle: s.plan},
		{method: "POST", path: "/purchases", handle: s.buy},
		{method: "GET", path: "/purchases", handle: s.purchases},
		{method: "PATCH", path: "/purchases/{id}", handle: s.changePurchase},
		{method: "DELETE", path: "/purchases/{id}", handle: s.undoPurchase},

		{method: "POST", path: "/shares", handle: s.share},
		{method: "GET", path: "/shares", handle: s.shares},
		{method: "DELETE", path: "/shares/{id}", handle: s.stopSharing},
		// For the person who got the link, who has no login. The token is the key.
		{method: "GET", path: "/shared/{token}", handle: s.sharedOrder, open: true},
		{method: "GET", path: "/shared/{token}/images/{line}", handle: s.sharedImage, open: true},

		{method: "GET", path: "/projects", handle: s.projects},
		{method: "POST", path: "/projects", handle: s.addProject},
		{method: "PATCH", path: "/projects/{id}", handle: s.renameProject},
		{method: "DELETE", path: "/projects/{id}", handle: s.deleteProject},

		{method: "GET", path: "/parcels", handle: s.parcels},
		{method: "PATCH", path: "/parcels/{id}", handle: s.changeParcel},
		{method: "DELETE", path: "/parcels/{id}", handle: s.deleteParcel},
		{method: "POST", path: "/mail", handle: s.receiveMail, token: auth.TokenMail},
		{method: "GET", path: "/mails/{id}", handle: s.mail},
		{method: "POST", path: "/mails/{id}/retry", handle: s.retryMail},

		{method: "GET", path: "/tokens", handle: s.tokens},
		{method: "POST", path: "/tokens/{name}", handle: s.makeToken},
		{method: "DELETE", path: "/tokens/{name}", handle: s.deleteToken},

		{method: "GET", path: "/settings", handle: s.settings},
		{method: "PATCH", path: "/shops/{id}", handle: s.setShipping},
		{method: "PUT", path: "/keys/{name}", handle: s.setKey},
		{method: "DELETE", path: "/keys/{name}", handle: s.deleteKey},
		{method: "GET", path: "/images/{id}", handle: s.image},
	}
}

func (s *Server) protect(r route) http.Handler {
	h := r.handle
	if r.token != "" {
		// A browser never adds a token by itself, so no other website can use this.
		return s.access(s.withToken(r.token, h))
	}
	if !r.open {
		h = s.signedIn(h)
	}
	if r.method != http.MethodGet {
		h = sameSite(h)
	}
	if r.bare {
		return s.answer(h)
	}
	return s.access(h)
}

type provenKey struct{}

// access lets only requests through that Cloudflare Access vouches for.
func (s *Server) access(next handler) http.Handler {
	return s.answer(func(w http.ResponseWriter, r *http.Request) error {
		if s.Access == nil {
			return next(w, r)
		}
		switch err := s.Access.Check(r); {
		case errors.Is(err, auth.ErrNoKeys):
			return &httpError{http.StatusServiceUnavailable, app.CodeUnreachable, "Cloudflare Access cannot be checked right now. Try again in a moment."}
		case err != nil:
			return &httpError{http.StatusForbidden, codeUnauthorized, "This request did not come through Cloudflare Access."}
		}
		return next(w, r.WithContext(context.WithValue(r.Context(), provenKey{}, true)))
	})
}

// client names the visitor for the limit on wrong passwords.
func (s *Server) client(r *http.Request) string {
	if proven, _ := r.Context().Value(provenKey{}).(bool); proven {
		return auth.Client(r, auth.AddressHeader)
	}
	return auth.Client(r, s.ClientIPHeader)
}

// sharedPath finds the token of a shared order in an address.
var sharedPath = regexp.MustCompile(`^(/o/|/api/shared/)[^/]+`)

// logged is the path of r as it may be written down. Whoever has the token of a shared
// order can see it.
func logged(r *http.Request) string { return sharedPath.ReplaceAllString(r.URL.Path, "${1}…") }

// sameSite refuses requests that another website made the browser send. The custom
// header alone stops that, since other sites may not send it; the browser's own
// headers are checked as well.
func sameSite(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		site, origin := r.Header.Get("Sec-Fetch-Site"), r.Header.Get("Origin")
		ok := r.Header.Get("X-Shopcom") == "1" && (site != "" || origin != "")
		if site != "" && site != "same-origin" {
			ok = false
		}
		if origin != "" {
			u, err := url.Parse(origin)
			ok = ok && err == nil && u.Host != "" && u.Host == r.Host
		}
		if !ok {
			return &httpError{http.StatusForbidden, app.CodeInvalid, "This request did not come from Shopcom's own page."}
		}
		return next(w, r)
	}
}

func (s *Server) signedIn(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		err := s.Auth.Check(r)
		if errors.Is(err, auth.ErrNoSession) {
			return &httpError{http.StatusUnauthorized, codeUnauthorized, "Sign in first."}
		}
		if err != nil {
			return err
		}
		return next(w, r)
	}
}

// answer writes the error of h, if any.
func (s *Server) answer(h handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			s.writeError(w, r, err)
		}
	})
}

// outermost adds what every answer has: the security headers, a line in the log, and
// an answer when a handler crashes.
func (s *Server) outermost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w}
		securityHeaders(rec.Header(), r)
		defer func() {
			if p := recover(); p != nil {
				s.Log.Error("request crashed", "method", r.Method, "path", logged(r), "panic", p, "stack", string(debug.Stack()))
				if rec.status == 0 {
					s.writeError(rec, r, errors.New("crashed"))
				}
			}
			level := slog.LevelInfo
			if r.URL.Path == "/api/health" {
				level = slog.LevelDebug
			}
			// Never the query or the body: they can hold links and passwords.
			s.Log.Log(r.Context(), level, "request", "method", r.Method, "path", logged(r), "status", rec.status,
				"bytes", rec.bytes, "ms", time.Since(start).Milliseconds())
		}()
		next.ServeHTTP(rec, r)
	})
}

// contentPolicy allows only the app's own files. Vite puts small pictures into the
// code as data: addresses.
const contentPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; font-src 'self'; " +
	"connect-src 'self'; manifest-src 'self'; worker-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

func securityHeaders(h http.Header, r *http.Request) {
	h.Set("Content-Security-Policy", contentPolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=(), payment=(), usb=()")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

// recorder remembers what was answered, for the log.
type recorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
