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
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var errInvalidToken = errors.New("invalid access token")

type Config struct {
	Issuer, Audience, JWKSURL, WorkerClientID string
}

func LoadConfig() Config {
	return Config{
		Issuer: os.Getenv("OIDC_ISSUER"), Audience: os.Getenv("OIDC_AUDIENCE"),
		JWKSURL: os.Getenv("OIDC_JWKS_URL"), WorkerClientID: os.Getenv("OIDC_WORKER_CLIENT_ID"),
	}
}

type Validator struct {
	config Config
	client *http.Client

	mu          sync.Mutex
	keys        map[string]*rsa.PublicKey
	refreshedAt time.Time
	attemptedAt time.Time
	refreshErr  error
}

func NewValidator(config Config) (*Validator, error) {
	if !validURL(config.Issuer) || config.Audience == "" {
		return nil, errors.New("set OIDC_ISSUER to the issuer URL and OIDC_AUDIENCE to the API identifier")
	}
	if config.JWKSURL == "" {
		config.JWKSURL = strings.TrimRight(config.Issuer, "/") + "/.well-known/jwks.json"
	}
	if !validURL(config.JWKSURL) {
		return nil, errors.New("invalid OIDC_JWKS_URL")
	}
	return &Validator{config: config, client: oidcClient()}, nil
}

func validURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "https" || u.Scheme == "http" && ip.IsLoopback()
}

func oidcClient() *http.Client {
	return &http.Client{
		Timeout:       4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Warm primes the key cache before the service starts handling requests.
func (v *Validator) Warm(ctx context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	for range 3 {
		if err := v.refresh(ctx); err == nil || ctx.Err() != nil {
			return err
		}
	}
	return v.refreshErr
}

func (v *Validator) verify(ctx context.Context, token string) (identity, error) {
	var actor identity
	parts := strings.SplitN(token, ".", 4)
	if len(parts) != 3 || len(token) > 16<<10 {
		return actor, errInvalidToken
	}
	var header struct {
		Algorithm string   `json:"alg"`
		KeyID     string   `json:"kid"`
		Critical  []string `json:"crit"`
	}
	if err := decodeSegment(parts[0], &header); err != nil || header.Algorithm != "RS256" || header.KeyID == "" || len(header.Critical) != 0 {
		return actor, errInvalidToken
	}
	var claims struct {
		Issuer    string          `json:"iss"`
		Subject   string          `json:"sub"`
		Audience  json.RawMessage `json:"aud"`
		ExpiresAt float64         `json:"exp"`
		NotBefore *float64        `json:"nbf"`
		GrantType string          `json:"gty"`
	}
	now := float64(time.Now().Unix())
	if err := decodeSegment(parts[1], &claims); err != nil || claims.Issuer != v.config.Issuer ||
		!hasAudience(claims.Audience, v.config.Audience) || claims.ExpiresAt <= now ||
		claims.NotBefore != nil && *claims.NotBefore > now || !ValidSubject(claims.Subject) {
		return actor, errInvalidToken
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) == 0 {
		return actor, errInvalidToken
	}
	key, err := v.key(ctx, header.KeyID)
	if err != nil {
		return actor, err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return actor, errInvalidToken
	}
	worker := claims.GrantType == "client-credentials" || strings.HasSuffix(claims.Subject, "@clients")
	if worker && (v.config.WorkerClientID == "" || claims.Subject != v.config.WorkerClientID+"@clients") {
		return actor, errInvalidToken
	}
	return identity{subject: claims.Subject, bearer: token, worker: worker}, nil
}

func ValidSubject(subject string) bool {
	return subject != "" && strings.TrimSpace(subject) == subject && utf8.ValidString(subject) && utf8.RuneCountInString(subject) <= 80
}

func decodeSegment(segment string, dest any) error {
	data, err := base64.RawURLEncoding.DecodeString(segment)
	if err != nil {
		return err
	}
	if !utf8.Valid(data) {
		return errInvalidToken
	}
	return json.Unmarshal(data, dest)
}

func hasAudience(raw json.RawMessage, expected string) bool {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return single == expected
	}
	var multiple []string
	return json.Unmarshal(raw, &multiple) == nil && slices.Contains(multiple, expected)
}

func (v *Validator) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if key := v.keys[kid]; key != nil && time.Since(v.refreshedAt) < time.Hour {
		return key, nil
	}
	if time.Since(v.attemptedAt) >= 10*time.Second {
		if err := v.refresh(ctx); err != nil {
			return nil, err
		}
	}
	if key := v.keys[kid]; key != nil && time.Since(v.refreshedAt) < time.Hour {
		return key, nil
	}
	if v.refreshErr != nil {
		return nil, v.refreshErr
	}
	return nil, errInvalidToken
}

func (v *Validator) refresh(ctx context.Context) error {
	v.attemptedAt = time.Now()
	keys, err := v.fetchKeys(ctx)
	v.refreshErr = err
	if err != nil {
		return err
	}
	v.keys = keys
	v.refreshedAt = time.Now()
	return nil
}

func (v *Validator) fetchKeys(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	var document struct {
		Keys []struct {
			ID        string `json:"kid"`
			Type      string `json:"kty"`
			Use       string `json:"use"`
			Algorithm string `json:"alg"`
			Modulus   string `json:"n"`
			Exponent  string `json:"e"`
		} `json:"keys"`
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.config.JWKSURL, nil)
	if err != nil {
		return nil, err
	}
	if err := getJSON(v.client, req, &document); err != nil {
		return nil, err
	}
	keys := make(map[string]*rsa.PublicKey)
	for _, entry := range document.Keys {
		if entry.ID == "" || entry.Type != "RSA" || entry.Use != "" && entry.Use != "sig" ||
			entry.Algorithm != "" && entry.Algorithm != "RS256" {
			continue
		}
		nBytes, nErr := base64.RawURLEncoding.DecodeString(entry.Modulus)
		eBytes, eErr := base64.RawURLEncoding.DecodeString(entry.Exponent)
		n := new(big.Int).SetBytes(nBytes)
		e := new(big.Int).SetBytes(eBytes)
		if nErr != nil || eErr != nil || n.BitLen() < 2048 || n.BitLen() > 8192 ||
			n.Bit(0) == 0 || !e.IsInt64() || e.Int64() < 3 || e.Int64() > 1<<31-1 || e.Bit(0) == 0 {
			continue
		}
		if _, exists := keys[entry.ID]; exists {
			return nil, errors.New("duplicate Auth0 signing key ID")
		}
		keys[entry.ID] = &rsa.PublicKey{N: n, E: int(e.Int64())}
	}
	if len(keys) == 0 {
		return nil, errors.New("Auth0 JWKS contains no usable signing keys")
	}
	return keys, nil
}

func getJSON(client *http.Client, req *http.Request, dest any) error {
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Auth0 responded with HTTP %d", response.StatusCode)
	}
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return err
	}
	if len(data) > limit {
		return errors.New("Auth0 response exceeds size limit")
	}
	return json.Unmarshal(data, dest)
}
