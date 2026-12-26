package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// AccessHeader carries Cloudflare's proof that a visitor has signed in there.
	AccessHeader = "Cf-Access-Jwt-Assertion"
	// AddressHeader carries the visitor's address. It can be believed next to a valid proof.
	AddressHeader = "Cf-Connecting-Ip"

	maxProof = 16 << 10
	leeway   = time.Minute // for clocks that differ

	// Cloudflare changes its keys every few weeks and publishes the new one before
	// using it.
	keysFor = 6 * time.Hour
	// keysAtMost is how long old keys are used if the new ones cannot be fetched.
	keysAtMost = 7 * 24 * time.Hour
	// keysRetry limits how often made-up key names can make the server fetch.
	keysRetry   = 30 * time.Second
	maxKeysBody = 1 << 20
)

// ErrProof means that a request has no valid proof from Cloudflare Access.
var ErrProof = errors.New("no valid proof from Cloudflare Access")

// ErrNoKeys means that proofs cannot be checked, because Cloudflare's keys could not
// be fetched.
var ErrNoKeys = errors.New("the keys of Cloudflare Access are not available")

// Access checks the proof that Cloudflare Access adds to each request it lets through.
// Anything that is not clearly right is refused.
type Access struct {
	issuer   string
	audience string
	client   *http.Client
	log      *slog.Logger
	now      func() time.Time

	mu       sync.Mutex
	keys     map[string]*rsa.PublicKey
	fetched  time.Time     // when keys were last fetched
	tried    time.Time     // when that was last tried
	fetching chan struct{} // closed when the running fetch is over, else nil
}

// NewAccess returns an Access for a team, such as "example.cloudflareaccess.com", and
// the audience tag of the application. transport fetches the keys; nil is the usual one.
func NewAccess(teamDomain, audience string, log *slog.Logger, transport http.RoundTripper) *Access {
	return &Access{
		issuer:   "https://" + teamDomain,
		audience: audience,
		log:      log,
		now:      time.Now,
		client: &http.Client{
			Transport:     transport,
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Prepare fetches the keys, so that the first visitor does not wait. It is not needed
// for anything else, and a failure is only logged.
func (a *Access) Prepare(ctx context.Context) {
	if _, err := a.key(ctx, ""); errors.Is(err, ErrNoKeys) {
		a.log.Warn("Cloudflare Access cannot be reached; nobody can use Shopcom until it can")
	}
}

// Check returns nil if r carries a valid proof. The error is ErrProof, or ErrNoKeys if
// nothing can be checked now.
func (a *Access) Check(r *http.Request) error {
	proofs := r.Header.Values(AccessHeader)
	if len(proofs) != 1 || len(proofs[0]) > maxProof {
		return ErrProof
	}
	parts := strings.Split(proofs[0], ".")
	if len(parts) != 3 {
		return ErrProof
	}
	var head struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	// The algorithm is fixed. What the proof says about it is only compared.
	if decodePart(parts[0], &head) != nil || head.Alg != "RS256" || head.Kid == "" {
		return ErrProof
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return ErrProof
	}
	key, err := a.key(r.Context(), head.Kid)
	if err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return ErrProof
	}

	var claims struct {
		Issuer   string   `json:"iss"`
		Audience audience `json:"aud"`
		Expires  *float64 `json:"exp"`
		Starts   *float64 `json:"nbf"`
		Issued   *float64 `json:"iat"`
	}
	if decodePart(parts[1], &claims) != nil || claims.Issuer != a.issuer || !slices.Contains(claims.Audience, a.audience) {
		return ErrProof
	}
	now := float64(a.now().Unix())
	early, late := now-leeway.Seconds(), now+leeway.Seconds()
	if claims.Expires == nil || *claims.Expires <= early ||
		claims.Starts != nil && *claims.Starts > late || claims.Issued != nil && *claims.Issued > late {
		return ErrProof
	}
	return nil
}

// audience is one text or a list of them.
type audience []string

func (a *audience) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*a = audience{one}
		return nil
	}
	return json.Unmarshal(b, (*[]string)(a))
}

func decodePart(s string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// key returns the key named kid. It fetches the keys if they are old or kid is new.
func (a *Access) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	for {
		a.mu.Lock()
		now := a.now()
		k := a.keys[kid]
		age := now.Sub(a.fetched)
		if age > keysAtMost {
			k = nil
		}
		fresh := k != nil && age <= keysFor
		mayFetch := now.Sub(a.tried) > keysRetry
		if a.fetching == nil && !fresh && mayFetch {
			a.tried = now
			a.fetching = make(chan struct{})
			go a.fetch(a.fetching)
		}
		wait := a.fetching
		known := len(a.keys) > 0 && age <= keysAtMost
		a.mu.Unlock()

		switch {
		case k != nil:
			return k, nil // possibly while newer ones are on their way
		case wait != nil:
			select {
			case <-wait:
			case <-ctx.Done():
				return nil, ErrNoKeys
			}
		case known:
			return nil, ErrProof
		default:
			return nil, ErrNoKeys
		}
	}
}

func (a *Access) fetch(done chan struct{}) {
	keys, err := a.fetchKeys()
	a.mu.Lock()
	defer a.mu.Unlock()
	if err == nil {
		a.keys, a.fetched = keys, a.now()
	} else {
		a.log.Warn("the keys of Cloudflare Access could not be fetched", "error", err)
	}
	a.fetching = nil
	close(done)
}

func (a *Access) fetchKeys() (map[string]*rsa.PublicKey, error) {
	res, err := a.client.Get(a.issuer + "/cdn-cgi/access/certs")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	var body struct {
		Keys []struct {
			Kty, Alg, Kid, N, E string
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxKeysBody)).Decode(&body); err != nil {
		return nil, err
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range body.Keys {
		n, errN := base64.RawURLEncoding.DecodeString(k.N)
		e, errE := base64.RawURLEncoding.DecodeString(k.E)
		if k.Kty != "RSA" || k.Kid == "" || k.Alg != "" && k.Alg != "RS256" || errN != nil || errE != nil || len(e) > 4 {
			continue
		}
		key := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if key.N.BitLen() < 2048 || key.E < 3 || key.E%2 == 0 {
			continue
		}
		keys[k.Kid] = key
	}
	if len(keys) == 0 {
		return nil, errors.New("no usable keys")
	}
	return keys, nil
}
