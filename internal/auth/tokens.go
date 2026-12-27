package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Marcowich0/Shopcom/internal/store"
)

// Programs cannot sign in with a password, so each kind has a token of its own, which
// opens one door only.
const (
	// TokenMCP lets agents use the MCP server.
	TokenMCP = "mcp"
	// TokenMail lets a mail service hand over mails. It can do nothing else.
	TokenMail = "mail"

	tokenPrefix = "shopcom_" // so that it is recognised where it should not be
)

// TokenNames lists the tokens there can be.
var TokenNames = []string{TokenMail, TokenMCP}

// ErrNoToken means that a request has no token, or a wrong one, or that there is no token
// with that name.
var ErrNoToken = errors.New("no such token")

// Token says whether there is a token, and when it was used.
type Token struct{ CreatedAt, UsedAt time.Time }

// Tokens returns the tokens that exist, by name.
func (a *Auth) Tokens(ctx context.Context) (map[string]Token, error) {
	out := map[string]Token{}
	err := a.o.Store.View(ctx, func(tx *store.Tx) error {
		all, err := tx.Tokens()
		for _, k := range all {
			out[k.Name] = Token{CreatedAt: k.CreatedAt, UsedAt: k.UsedAt}
		}
		return err
	})
	return out, err
}

// NewToken makes a token and returns it. It cannot be read later. The one before it stops
// working.
func (a *Auth) NewToken(ctx context.Context, name string) (string, error) {
	if !slices.Contains(TokenNames, name) {
		return "", ErrNoToken
	}
	token := tokenPrefix + rand.Text() + rand.Text() // 260 random bits
	return token, a.o.Store.Update(ctx, func(tx *store.Tx) error {
		return tx.SetToken(store.Token{Name: name, Hash: hashToken(token), CreatedAt: a.o.Now()})
	})
}

// DeleteToken makes a token useless at once.
func (a *Auth) DeleteToken(ctx context.Context, name string) error {
	err := a.o.Store.Update(ctx, func(tx *store.Tx) error { return tx.DeleteToken(name) })
	if errors.Is(err, store.ErrNotFound) {
		return ErrNoToken
	}
	return err
}

// CheckToken returns nil if r carries the token with that name, and ErrNoToken if not.
func (a *Auth) CheckToken(r *http.Request, name string) error {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if token = strings.TrimSpace(token); !strings.EqualFold(scheme, "Bearer") || token == "" {
		return ErrNoToken
	}
	var k store.Token
	err := a.o.Store.View(r.Context(), func(tx *store.Tx) (err error) {
		k, err = tx.Token(name)
		return err
	})
	if errors.Is(err, store.ErrNotFound) || err == nil && subtle.ConstantTimeCompare([]byte(k.Hash), []byte(hashToken(token))) != 1 {
		return ErrNoToken
	}
	if now := a.o.Now(); err == nil && now.Sub(k.UsedAt) > seenEvery {
		err = a.o.Store.Update(r.Context(), func(tx *store.Tx) error { return tx.UseToken(name, now) })
	}
	return err
}
