// Package accesstest plays Cloudflare Access in tests: it has a key and signs proofs.
package accesstest

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// Team and Audience are what New's Cloudflare signs for.
const (
	Team     = "example.cloudflareaccess.com"
	Audience = "aud-of-shopcom"
)

// Cloudflare is an http.RoundTripper that answers with the public keys.
type Cloudflare struct {
	Keys    map[string]*rsa.PrivateKey
	Down    atomic.Bool
	Fetches atomic.Int32
}

// New returns a Cloudflare with one key, "k1".
func New(t testing.TB) *Cloudflare {
	return &Cloudflare{Keys: map[string]*rsa.PrivateKey{"k1": NewKey(t)}}
}

// NewKey makes a signing key.
func NewKey(t testing.TB) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func (c *Cloudflare) RoundTrip(r *http.Request) (*http.Response, error) {
	c.Fetches.Add(1)
	if c.Down.Load() {
		return nil, errors.New("connection refused")
	}
	if r.URL.String() != "https://"+Team+"/cdn-cgi/access/certs" {
		return nil, errors.New("unexpected address " + r.URL.String())
	}
	keys := []map[string]string{}
	for kid, k := range c.Keys {
		keys = append(keys, map[string]string{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": kid,
			"n": base64.RawURLEncoding.EncodeToString(k.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(k.E)).Bytes()),
		})
	}
	b, err := json.Marshal(map[string]any{"keys": keys, "public_cert": map[string]string{}})
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(b)), Request: r}, err
}

// Claims returns the contents of a valid proof, to change as needed.
func Claims(now time.Time) map[string]any {
	return map[string]any{
		"iss": "https://" + Team, "aud": []string{Audience}, "sub": "someone", "type": "app",
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
}

// Sign makes a proof with the given header and claims.
func Sign(t testing.TB, key *rsa.PrivateKey, head, claims map[string]any) string {
	t.Helper()
	part := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	signed := part(head) + "." + part(claims)
	digest := sha256.Sum256([]byte(signed))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature)
}

// Proof makes a proof signed with key "k1".
func (c *Cloudflare) Proof(t testing.TB, claims map[string]any) string {
	t.Helper()
	return Sign(t, c.Keys["k1"], map[string]any{"alg": "RS256", "kid": "k1", "typ": "JWT"}, claims)
}
