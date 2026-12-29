package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	googleAsk    = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokens = "https://oauth2.googleapis.com/token"
	// googleBack is where Google sends the browser. The address must be registered there.
	googleBack = "/api/session/google/callback"

	// googleFor is how long someone may take at Google.
	googleFor = 10 * time.Minute
	// googleAtOnce limits how many answers are checked with Google at the same time.
	googleAtOnce = 4
	maxTokens    = 64 << 10
	// maxTo keeps the cookie below the 4 KB that browsers accept.
	maxTo = 2500
)

var (
	// ErrGoogleOff means that the password is used, and not Google.
	ErrGoogleOff = errors.New("signing in with Google is not set up")
	// ErrPasswordOff means that Google is used, and not the password.
	ErrPasswordOff = errors.New("signing in with a password is switched off")
	// ErrCancelled means that the visitor turned back at Google.
	ErrCancelled = errors.New("signing in with Google was cancelled")
	// ErrStranger means that the Google account is not the one that may sign in.
	ErrStranger = errors.New("this Google account may not sign in")
)

// Google signs one person in with their Google account.
type Google struct {
	id, secret, email string
	client            *http.Client
	busy              chan struct{}
}

// NewGoogle returns a Google for an OAuth client, which lets only the account with the
// address email in. transport asks for the tokens; nil is the usual one.
func NewGoogle(id, secret, email string, transport http.RoundTripper) *Google {
	return &Google{
		id: id, secret: secret, email: email,
		busy: make(chan struct{}, googleAtOnce),
		client: &http.Client{
			Transport:     transport,
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// WithGoogle reports whether Google is used in place of the password.
func (a *Auth) WithGoogle() bool { return a.o.Google != nil }

// StartGoogle returns the address at Google where the visitor signs in, and a cookie that
// ties the answer to this browser. to is where in Shopcom they were going.
func (a *Auth) StartGoogle(r *http.Request, to string) (address string, cookie *http.Cookie, err error) {
	g := a.o.Google
	if g == nil {
		return "", nil, ErrGoogleOff
	}
	state, verifier := rand.Text(), rand.Text()+rand.Text()
	challenge := sha256.Sum256([]byte(verifier))
	address = googleAsk + "?" + url.Values{
		"client_id":             {g.id},
		"redirect_uri":          {a.googleBack(r)},
		"response_type":         {"code"},
		"scope":                 {"openid email"},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
		"prompt":                {"select_account"},
	}.Encode()
	value := state + "." + verifier + "." + base64.RawURLEncoding.EncodeToString([]byte(ownPath(to)))
	return address, a.googleCookie(value, googleFor), nil
}

// FinishGoogle handles the answer that the browser brings back from Google. It returns the
// cookies to set, and where to go, also when there is an error.
func (a *Auth) FinishGoogle(r *http.Request) (cookies []*http.Cookie, to string, err error) {
	g := a.o.Google
	if g == nil {
		return nil, "/", ErrGoogleOff
	}
	cookies, to = []*http.Cookie{a.googleCookie("", -time.Second)}, "/"
	kept, err := r.Cookie(a.googleCookieName())
	if err != nil {
		return cookies, to, errors.New("the browser has no cookie of a sign-in that was started")
	}
	parts := strings.Split(kept.Value, ".")
	query := r.URL.Query()
	if len(parts) != 3 || parts[0] == "" || subtle.ConstantTimeCompare([]byte(parts[0]), []byte(query.Get("state"))) != 1 {
		return cookies, to, errors.New("the answer belongs to another sign-in")
	}
	if b, err := base64.RawURLEncoding.DecodeString(parts[2]); err == nil {
		to = ownPath(string(b))
	}
	switch reason := query.Get("error"); {
	case reason == "access_denied":
		return cookies, to, ErrCancelled
	case reason != "":
		return cookies, to, fmt.Errorf("Google answered with the error %.100q", reason)
	case query.Get("code") == "":
		return cookies, to, errors.New("the answer has no code")
	}
	if err := g.check(r.Context(), query.Get("code"), parts[1], a.googleBack(r), a.o.Now()); err != nil {
		return cookies, to, err
	}
	session, err := a.newSession(r.Context(), nil)
	if err != nil {
		return cookies, to, err
	}
	return append(cookies, session), to, nil
}

// check trades the code for an ID token, and returns nil if it is of the right person.
func (g *Google) check(ctx context.Context, code, verifier, back string, now time.Time) error {
	select {
	case g.busy <- struct{}{}:
		defer func() { <-g.busy }()
	case <-ctx.Done():
		return ctx.Err()
	}
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"client_id": {g.id}, "client_secret": {g.secret}, "redirect_uri": {back},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleTokens, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := g.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var body struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, maxTokens)).Decode(&body)
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Google refused the code: status %d, %.100q", res.StatusCode, body.Error)
	}
	if err != nil {
		return fmt.Errorf("Google's answer cannot be read: %w", err)
	}

	// The token came straight from Google over https, so its signature proves nothing more.
	// See "ID token validation" in OpenID Connect Core, 3.1.3.7.
	var claims struct {
		Issuer   string   `json:"iss"`
		Audience audience `json:"aud"`
		Expires  float64  `json:"exp"`
		Email    string   `json:"email"`
		Verified bool     `json:"email_verified"`
	}
	parts := strings.Split(body.IDToken, ".")
	if len(parts) != 3 || decodePart(parts[1], &claims) != nil {
		return errors.New("Google's answer has no readable ID token")
	}
	if claims.Issuer != "https://accounts.google.com" && claims.Issuer != "accounts.google.com" ||
		!slices.Contains(claims.Audience, g.id) || claims.Expires <= float64(now.Add(-leeway).Unix()) {
		return errors.New("the ID token is not for Shopcom, or too old")
	}
	if !claims.Verified || claims.Email == "" || !strings.EqualFold(claims.Email, g.email) {
		return ErrStranger
	}
	return nil
}

// googleBack is the full address that Google sends the browser back to. A visitor can make
// up the host, but Google only accepts an address that is registered with it.
func (a *Auth) googleBack(r *http.Request) string {
	scheme := "https"
	if a.o.PlainHTTP {
		scheme = "http"
	}
	return scheme + "://" + r.Host + googleBack
}

func (a *Auth) googleCookieName() string { return a.cookieName() + "-google" }

// googleCookie is SameSite=Lax, like the session, since the browser comes back from
// another website.
func (a *Auth) googleCookie(value string, age time.Duration) *http.Cookie {
	c := a.cookie(value, age)
	c.Name = a.googleCookieName()
	return c
}

// ownPath returns to if it is an address within Shopcom that is not too long, and else the
// front page.
func ownPath(to string) string {
	u, err := url.Parse(to)
	if err != nil || len(to) > maxTo || u.Scheme != "" || u.Host != "" || u.User != nil ||
		!strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.Contains(to, `\`) ||
		strings.HasPrefix(u.Path, "/api/") {
		return "/"
	}
	return to
}
