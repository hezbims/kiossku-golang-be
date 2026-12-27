package security

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"
)

const (
	defaultJWKSCacheTTL             = 10 * time.Minute
	defaultJWKSMinRefresh           = 30 * time.Second
	defaultJWKSRequestTimeout       = 5 * time.Second
	maxJWKSResponseBytes      int64 = 1 << 20
	minRSAModulusBits               = 2048
)

type verificationKey struct {
	key crypto.PublicKey
	alg string
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type jwksResponse struct {
	Keys []jwk `json:"keys"`
}

type jwksCache struct {
	url        string
	client     *http.Client
	now        func() time.Time
	ttl        time.Duration
	minRefresh time.Duration

	mu          sync.RWMutex
	keys        map[string]verificationKey
	fetchedAt   time.Time
	lastAttempt time.Time

	refreshMu sync.Mutex
}

func newJWKSCache(url string, client *http.Client, now func() time.Time, ttl, minRefresh time.Duration) *jwksCache {
	if client == nil {
		client = &http.Client{Timeout: defaultJWKSRequestTimeout}
	}
	if now == nil {
		now = time.Now
	}
	if ttl <= 0 {
		ttl = defaultJWKSCacheTTL
	}
	if minRefresh <= 0 {
		minRefresh = defaultJWKSMinRefresh
	}
	return &jwksCache{
		url:        url,
		client:     client,
		now:        now,
		ttl:        ttl,
		minRefresh: minRefresh,
		keys:       make(map[string]verificationKey),
	}
}

// getKey returns the verification key for kid, refreshing the JWKS when the
// cache is stale or the key is unknown. A stale cached key is still returned if
// a refresh fails; an unknown key with a failing refresh yields
// ErrVerifierUnavailable.
func (c *jwksCache) getKey(ctx context.Context, kid string) (verificationKey, error) {
	now := c.now()

	c.mu.RLock()
	key, found := c.keys[kid]
	fetchedAt := c.fetchedAt
	lastAttempt := c.lastAttempt
	c.mu.RUnlock()

	stale := fetchedAt.IsZero() || now.Sub(fetchedAt) >= c.ttl
	if found && !stale {
		return key, nil
	}

	if !lastAttempt.IsZero() && now.Sub(lastAttempt) < c.minRefresh {
		if found {
			return key, nil
		}
		if !fetchedAt.IsZero() {
			return verificationKey{}, fmt.Errorf("%w: unknown key id %q", ErrInvalidToken, kid)
		}
		return verificationKey{}, fmt.Errorf("%w: jwks refresh cooldown", ErrVerifierUnavailable)
	}

	if err := c.refresh(ctx); err != nil {
		c.mu.RLock()
		key, found = c.keys[kid]
		c.mu.RUnlock()
		if found {
			return key, nil
		}
		return verificationKey{}, fmt.Errorf("%w: fetch jwks: %v", ErrVerifierUnavailable, err)
	}

	c.mu.RLock()
	key, found = c.keys[kid]
	fetchedAt = c.fetchedAt
	c.mu.RUnlock()
	if !found {
		if fetchedAt.IsZero() {
			return verificationKey{}, fmt.Errorf("%w: jwks not loaded", ErrVerifierUnavailable)
		}
		return verificationKey{}, fmt.Errorf("%w: unknown key id %q", ErrInvalidToken, kid)
	}
	return key, nil
}

func (c *jwksCache) refresh(ctx context.Context) error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	now := c.now()
	c.mu.RLock()
	lastAttempt := c.lastAttempt
	c.mu.RUnlock()
	if !lastAttempt.IsZero() && now.Sub(lastAttempt) < c.minRefresh {
		return nil
	}

	c.mu.Lock()
	c.lastAttempt = now
	c.mu.Unlock()

	keys, err := c.fetch(ctx)
	if err != nil {
		return err
	}

	c.mu.Lock()
	c.keys = keys
	c.fetchedAt = c.now()
	c.mu.Unlock()
	return nil
}

func (c *jwksCache) fetch(ctx context.Context) (map[string]verificationKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return nil, fmt.Errorf("create jwks request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request jwks: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxJWKSResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read jwks response: %w", err)
	}
	if int64(len(raw)) > maxJWKSResponseBytes {
		return nil, errors.New("jwks response too large")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("jwks endpoint returned status %d", resp.StatusCode)
	}

	var parsed jwksResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode jwks response: %w", err)
	}

	keys := make(map[string]verificationKey, len(parsed.Keys))
	for _, entry := range parsed.Keys {
		key, ok, err := parseJWK(entry)
		if err != nil {
			return nil, err
		}
		if ok {
			keys[entry.Kid] = key
		}
	}
	if len(keys) == 0 {
		return nil, errors.New("jwks response contains no usable keys")
	}
	return keys, nil
}

// parseJWK converts a JWK into a supported public key. Unsupported or
// non-signing keys are skipped (ok=false) so future JWKS additions do not break
// verification.
func parseJWK(entry jwk) (verificationKey, bool, error) {
	if entry.Kid == "" {
		return verificationKey{}, false, nil
	}
	if entry.Use != "" && entry.Use != "sig" {
		return verificationKey{}, false, nil
	}

	switch entry.Kty {
	case "EC":
		if entry.Crv != "P-256" || (entry.Alg != "" && entry.Alg != "ES256") {
			return verificationKey{}, false, nil
		}
		xBytes, err := base64.RawURLEncoding.DecodeString(entry.X)
		if err != nil {
			return verificationKey{}, false, fmt.Errorf("decode jwk EC x for %q: %w", entry.Kid, err)
		}
		yBytes, err := base64.RawURLEncoding.DecodeString(entry.Y)
		if err != nil {
			return verificationKey{}, false, fmt.Errorf("decode jwk EC y for %q: %w", entry.Kid, err)
		}
		x := new(big.Int).SetBytes(xBytes)
		y := new(big.Int).SetBytes(yBytes)
		curve := elliptic.P256()
		if !curve.IsOnCurve(x, y) {
			return verificationKey{}, false, fmt.Errorf("jwk EC key %q is not on P-256", entry.Kid)
		}
		return verificationKey{
			key: &ecdsa.PublicKey{Curve: curve, X: x, Y: y},
			alg: entry.Alg,
		}, true, nil

	case "RSA":
		if entry.Alg != "" && entry.Alg != "RS256" {
			return verificationKey{}, false, nil
		}
		nBytes, err := base64.RawURLEncoding.DecodeString(entry.N)
		if err != nil {
			return verificationKey{}, false, fmt.Errorf("decode jwk RSA n for %q: %w", entry.Kid, err)
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(entry.E)
		if err != nil {
			return verificationKey{}, false, fmt.Errorf("decode jwk RSA e for %q: %w", entry.Kid, err)
		}
		n := new(big.Int).SetBytes(nBytes)
		if n.BitLen() < minRSAModulusBits {
			return verificationKey{}, false, fmt.Errorf("jwk RSA key %q is too small", entry.Kid)
		}
		eBig := new(big.Int).SetBytes(eBytes)
		if !eBig.IsInt64() || eBig.Int64() < 3 {
			return verificationKey{}, false, fmt.Errorf("jwk RSA key %q has invalid exponent", entry.Kid)
		}
		return verificationKey{
			key: &rsa.PublicKey{N: n, E: int(eBig.Int64())},
			alg: entry.Alg,
		}, true, nil

	default:
		return verificationKey{}, false, nil
	}
}
