// Package auth decides who may use Shopcom. There are two doors: Cloudflare Access,
// whose proof is checked on every request (Access), and Shopcom's own login with a
// session cookie (Auth), by password or with a Google account (Google).
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/Marcowich0/Shopcom/internal/store"
)

const (
	minPassword = 12
	maxPassword = 256 // characters

	// A session ends when it has not been used for idleFor, and always after
	// absoluteFor.
	idleFor     = 30 * 24 * time.Hour
	absoluteFor = 180 * 24 * time.Hour
	// seenEvery limits how often the use of a session is written down.
	seenEvery = 10 * time.Minute

	passwordKey = "password_hash" // the setting that holds the hash

	secureCookie = "__Host-shopcom"
	plainCookie  = "shopcom"
)

var (
	// ErrWrong means the password is wrong.
	ErrWrong = errors.New("the password is wrong")
	// ErrNoSession means nobody is signed in.
	ErrNoSession = errors.New("not signed in")
	// ErrWeak means a new password does not meet the rules.
	ErrWeak = fmt.Errorf("the password must have %d to %d characters", minPassword, maxPassword)
	// ErrNoPassword means the server has no password and was given none.
	ErrNoPassword = errors.New("no password is set: start Shopcom once with SHOPCOM_INITIAL_PASSWORD")
)

// LimitedError means there were too many wrong passwords.
type LimitedError struct{ Wait time.Duration }

func (e *LimitedError) Error() string {
	return fmt.Sprintf("too many attempts, wait %s", e.Wait.Round(time.Second))
}

// Options configures an Auth.
type Options struct {
	Store *store.Store
	// PlainHTTP drops the Secure flag of the cookie, for local use without https.
	PlainHTTP bool
	// Google signs in with a Google account in place of the password. Nil is the password.
	Google *Google
	// Cost is how hard passwords are to guess. The zero value is right except in
	// tests.
	Cost Cost
	// Now is for tests. Default time.Now.
	Now func() time.Time
}

// Auth handles signing in and the sessions.
type Auth struct {
	o        Options
	attempts *attempts
	// hashing lets one password be checked at a time, since each needs much memory.
	hashing chan struct{}
}

// New returns an Auth. If no password is stored yet, initial becomes the password.
// With Google, none is needed.
func New(ctx context.Context, o Options, initial string) (*Auth, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Cost == (Cost{}) {
		o.Cost = defaultCost
	}
	a := &Auth{o: o, attempts: newAttempts(), hashing: make(chan struct{}, 1)}
	if o.Google != nil {
		return a, nil
	}
	hash, err := a.stored(ctx)
	if err != nil {
		return nil, err
	}
	if hash == "" {
		if initial == "" {
			return nil, ErrNoPassword
		}
		if hash, err = a.newHash(initial); err != nil {
			return nil, fmt.Errorf("SHOPCOM_INITIAL_PASSWORD: %w", err)
		}
		err = o.Store.Update(ctx, func(tx *store.Tx) error { return tx.SetSetting(passwordKey, hash) })
	}
	return a, err
}

func (a *Auth) stored(ctx context.Context) (hash string, err error) {
	err = a.o.Store.View(ctx, func(tx *store.Tx) (err error) {
		hash, err = tx.Setting(passwordKey)
		return err
	})
	return hash, err
}

func (a *Auth) newHash(password string) (string, error) {
	if n := utf8.RuneCountInString(password); n < minPassword || n > maxPassword || !utf8.ValidString(password) {
		return "", ErrWeak
	}
	return a.o.Cost.hash(password), nil
}

// check compares password with the stored one, and returns the hash that it matched.
// client is who is trying, for the limit on attempts.
func (a *Auth) check(ctx context.Context, client, password string) (hash string, err error) {
	if a.o.Google != nil {
		return "", ErrPasswordOff
	}
	// The attempt counts before the password is checked, so that many at once cannot
	// slip through.
	if wait := a.attempts.begin(client, a.o.Now()); wait > 0 {
		return "", &LimitedError{wait}
	}
	select {
	case a.hashing <- struct{}{}:
		defer func() { <-a.hashing }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if hash, err = a.stored(ctx); err != nil {
		return "", err
	}
	if len(password) > 4*maxPassword || !matches(hash, password) {
		return "", ErrWrong
	}
	a.attempts.succeed(client)
	return hash, nil
}

// unchanged returns ErrWrong if the password was replaced after check returned hash.
func unchanged(tx *store.Tx, hash string) error {
	now, err := tx.Setting(passwordKey)
	if err == nil && now != hash {
		err = ErrWrong
	}
	return err
}

// SignIn checks the password and returns the cookie of a new session.
func (a *Auth) SignIn(ctx context.Context, client, password string) (*http.Cookie, error) {
	hash, err := a.check(ctx, client, password)
	if err != nil {
		return nil, err
	}
	return a.newSession(ctx, func(tx *store.Tx) error { return unchanged(tx, hash) })
}

// newSession starts a session and returns its cookie, unless allowed returns an error. Nil
// allows it.
func (a *Auth) newSession(ctx context.Context, allowed func(*store.Tx) error) (*http.Cookie, error) {
	now := a.o.Now()
	token := rand.Text() + rand.Text() // 260 random bits
	err := a.o.Store.Update(ctx, func(tx *store.Tx) error {
		if allowed != nil {
			if err := allowed(tx); err != nil {
				return err
			}
		}
		if err := tx.DeleteOldSessions(now.Add(-absoluteFor), now.Add(-idleFor)); err != nil {
			return err
		}
		return tx.AddSession(store.Session{TokenHash: hashToken(token), CreatedAt: now, SeenAt: now})
	})
	if err != nil {
		return nil, err
	}
	return a.cookie(token, absoluteFor), nil
}

// Check returns nil if r belongs to a session, and ErrNoSession if not.
func (a *Auth) Check(r *http.Request) error {
	token := a.token(r)
	if token == "" {
		return ErrNoSession
	}
	hash, now := hashToken(token), a.o.Now()
	var s store.Session
	err := a.o.Store.View(r.Context(), func(tx *store.Tx) (err error) {
		s, err = tx.Session(hash)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return ErrNoSession
	}
	if err != nil {
		return err
	}
	if now.Sub(s.CreatedAt) > absoluteFor || now.Sub(s.SeenAt) > idleFor {
		return ErrNoSession
	}
	if now.Sub(s.SeenAt) > seenEvery {
		return a.o.Store.Update(r.Context(), func(tx *store.Tx) error { return tx.SeeSession(hash, now) })
	}
	return nil
}

// SignOut ends the session of r and returns the cookie that clears the browser's.
func (a *Auth) SignOut(r *http.Request) (*http.Cookie, error) {
	var err error
	if token := a.token(r); token != "" {
		err = a.o.Store.Update(r.Context(), func(tx *store.Tx) error { return tx.DeleteSession(hashToken(token)) })
	}
	return a.cookie("", -time.Second), err
}

// ChangePassword replaces the password and ends every session except that of r.
func (a *Auth) ChangePassword(r *http.Request, client, current, next string) error {
	old, err := a.check(r.Context(), client, current)
	if err != nil {
		return err
	}
	hash, err := a.newHash(next)
	if err != nil {
		return err
	}
	return a.o.Store.Update(r.Context(), func(tx *store.Tx) error {
		if err := unchanged(tx, old); err != nil {
			return err
		}
		return errors.Join(tx.SetSetting(passwordKey, hash), tx.DeleteOtherSessions(hashToken(a.token(r))))
	})
}

func (a *Auth) cookieName() string {
	if a.o.PlainHTTP {
		return plainCookie
	}
	return secureCookie
}

func (a *Auth) token(r *http.Request) string {
	c, err := r.Cookie(a.cookieName())
	if err != nil {
		return ""
	}
	return c.Value
}

func (a *Auth) cookie(token string, age time.Duration) *http.Cookie {
	return &http.Cookie{
		Name: a.cookieName(), Value: token, Path: "/", MaxAge: int(age / time.Second),
		Secure: !a.o.PlainHTTP, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
}

// hashToken is how a session token is stored. The token is random, so a plain hash is
// enough: a copy of the database does not let anyone in.
func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
