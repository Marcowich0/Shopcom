package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Marcowich0/Shopcom/internal/auth/accesstest"
)

func newAccess(cf *accesstest.Cloudflare) (*Access, *time.Time) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	a := NewAccess(accesstest.Team, accesstest.Audience, slog.New(slog.DiscardHandler), cf)
	a.now = func() time.Time { return now }
	return a, &now
}

func with(proof string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	if proof != "" {
		r.Header.Set(AccessHeader, proof)
	}
	return r
}

func TestAccessProofs(t *testing.T) {
	cf := accesstest.New(t)
	a, now := newAccess(cf)
	good := map[string]any{"alg": "RS256", "kid": "k1"}
	claims := func(changes ...any) map[string]any {
		c := accesstest.Claims(*now)
		for i := 0; i < len(changes); i += 2 {
			if changes[i+1] == nil {
				delete(c, changes[i].(string))
			} else {
				c[changes[i].(string)] = changes[i+1]
			}
		}
		return c
	}
	sign := func(head, claims map[string]any) string { return accesstest.Sign(t, cf.Keys["k1"], head, claims) }
	valid := sign(good, claims())
	parts := strings.Split(valid, ".")

	// The classic trick: an HMAC with the public key as its secret.
	mac := hmac.New(sha256.New, cf.Keys["k1"].N.Bytes())
	confused := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","kid":"k1"}`)) + "." + parts[1]
	mac.Write([]byte(confused))
	confused += "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	for name, c := range map[string]struct {
		proof string
		ok    bool
	}{
		"valid":                  {valid, true},
		"one audience as text":   {sign(good, claims("aud", accesstest.Audience)), true},
		"one of two audiences":   {sign(good, claims("aud", []string{"other", accesstest.Audience})), true},
		"just expired, in step":  {sign(good, claims("exp", now.Add(-30*time.Second).Unix())), true},
		"missing":                {"", false},
		"nonsense":               {"a.b.c", false},
		"too long":               {strings.Repeat("a", maxProof+1), false},
		"expired":                {sign(good, claims("exp", now.Add(-2*time.Minute).Unix())), false},
		"no expiry":              {sign(good, claims("exp", nil)), false},
		"not valid yet":          {sign(good, claims("nbf", now.Add(5*time.Minute).Unix())), false},
		"made in the future":     {sign(good, claims("iat", now.Add(5*time.Minute).Unix())), false},
		"another application":    {sign(good, claims("aud", []string{"other"})), false},
		"no audience":            {sign(good, claims("aud", nil)), false},
		"another team":           {sign(good, claims("iss", "https://evil.cloudflareaccess.com")), false},
		"another key, same name": {accesstest.Sign(t, accesstest.NewKey(t), good, claims()), false},
		"unknown key":            {sign(map[string]any{"alg": "RS256", "kid": "k9"}, claims()), false},
		"no key name":            {sign(map[string]any{"alg": "RS256"}, claims()), false},
		"algorithm none":         {base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","kid":"k1"}`)) + "." + parts[1] + ".", false},
		"algorithm HS256":        {confused, false},
		"algorithm RS512":        {sign(map[string]any{"alg": "RS512", "kid": "k1"}, claims()), false},
		"changed contents":       {parts[0] + "." + strings.Split(sign(good, claims("sub", "x")), ".")[1] + "." + parts[2], false},
		"no signature":           {parts[0] + "." + parts[1] + ".", false},
	} {
		t.Run(name, func(t *testing.T) {
			err := a.Check(with(c.proof))
			if c.ok && err != nil || !c.ok && !errors.Is(err, ErrProof) {
				t.Errorf("ok should be %v, got %v", c.ok, err)
			}
		})
	}

	r := with(valid)
	r.Header.Add(AccessHeader, valid)
	if err := a.Check(r); !errors.Is(err, ErrProof) {
		t.Errorf("two proofs: %v", err)
	}
}

func TestAccessKeysAreKeptAndRefreshed(t *testing.T) {
	cf := accesstest.New(t)
	a, now := newAccess(cf)
	check := func() error { return a.Check(with(cf.Proof(t, accesstest.Claims(*now)))) }

	for range 5 {
		if err := check(); err != nil {
			t.Fatal(err)
		}
	}
	if n := cf.Fetches.Load(); n != 1 {
		t.Errorf("%d fetches for one key", n)
	}

	// Made-up key names make it fetch at most once per keysRetry.
	unknown := accesstest.Sign(t, cf.Keys["k1"], map[string]any{"alg": "RS256", "kid": "new"}, accesstest.Claims(*now))
	*now = now.Add(time.Minute)
	for range 5 {
		if err := a.Check(with(unknown)); !errors.Is(err, ErrProof) {
			t.Fatal(err)
		}
	}
	if n := cf.Fetches.Load(); n != 2 {
		t.Errorf("%d fetches after unknown keys", n)
	}

	// A new key works as soon as Cloudflare publishes it.
	cf.Keys["new"] = cf.Keys["k1"]
	*now = now.Add(time.Minute)
	if err := a.Check(with(unknown)); err != nil {
		t.Errorf("a new key: %v", err)
	}

	// An outage does not lock Marc out, but old keys do not work forever.
	cf.Down.Store(true)
	*now = now.Add(24 * time.Hour)
	if err := check(); err != nil {
		t.Errorf("during an outage: %v", err)
	}
	*now = now.Add(keysAtMost)
	if err := check(); !errors.Is(err, ErrNoKeys) {
		t.Errorf("after a week without keys: %v", err)
	}
	cf.Down.Store(false)
	*now = now.Add(time.Minute)
	if err := check(); err != nil {
		t.Errorf("after the outage: %v", err)
	}
}

func TestAccessFailsClosedWithoutKeys(t *testing.T) {
	cf := accesstest.New(t)
	cf.Down.Store(true)
	a, now := newAccess(cf)
	if err := a.Check(with(cf.Proof(t, accesstest.Claims(*now)))); !errors.Is(err, ErrNoKeys) {
		t.Errorf("got %v", err)
	}
}
