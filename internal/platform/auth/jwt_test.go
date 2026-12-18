package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestWorkerIsOptionalAndRequiresBothCredentialsWhenEnabled(t *testing.T) {
	config := Config{Issuer: "https://tenant.example/", Audience: "https://booking.example/api"}
	worker, err := NewWorker(config, "")
	if worker != nil || err != nil {
		t.Fatalf("worker without credentials = %v, %v", worker, err)
	}
	if _, err := NewWorker(config, "secret"); err == nil {
		t.Fatal("worker accepted a secret without client ID")
	}
	config.WorkerClientID = "worker"
	if _, err := NewWorker(config, ""); err == nil {
		t.Fatal("worker accepted a client ID without a secret")
	}
}

func TestSignedAccessTokensAndWorkerAccess(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	config := Config{Issuer: "https://tenant.example/", Audience: "https://booking.example/api", WorkerClientID: "worker"}
	validator, err := NewValidator(config)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]any{"keys": []map[string]string{{
		"kid": "test-key", "kty": "RSA", "alg": "RS256",
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}}}
	keyDocument, err := json.Marshal(keys)
	if err != nil {
		t.Fatal(err)
	}
	var fetches int
	validator.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		fetches++
		if r.URL.String() != config.Issuer+".well-known/jwks.json" {
			t.Errorf("unexpected JWKS endpoint %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(keyDocument)))}, nil
	})
	now := time.Now()
	signed := func(overrides map[string]any, algorithm string) string {
		t.Helper()
		claims := map[string]any{
			"iss": config.Issuer, "aud": []string{config.Audience, "https://tenant.example/userinfo"},
			"sub": "auth0|booking-user", "exp": now.Add(time.Hour).Unix(),
		}
		for name, value := range overrides {
			claims[name] = value
		}
		encode := func(value any) string {
			data, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			return base64.RawURLEncoding.EncodeToString(data)
		}
		unsigned := encode(map[string]string{"kid": "test-key", "alg": algorithm}) + "." + encode(claims)
		digest := sha256.Sum256([]byte(unsigned))
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)
	}
	token := signed(nil, "RS256")
	worker := signed(map[string]any{"sub": "worker@clients", "gty": "client-credentials"}, "RS256")
	for _, tc := range []struct {
		name, method, path, token, owner string
		internal                         bool
		status                           int
	}{
		{"valid bearer", "GET", "/api/v1/hotels", token, "auth0|booking-user", false, 204},
		{"single audience", "GET", "/api/v1/me", signed(map[string]any{"aud": config.Audience}, "RS256"), "auth0|booking-user", false, 204},
		{"missing token", "GET", "/api/v1/hotels", "", "", false, 401},
		{"malformed token", "GET", "/api/v1/me", "abc", "", false, 401},
		{"invalid signature", "GET", "/api/v1/me", token[:strings.LastIndexByte(token, '.')] + ".AA", "", false, 401},
		{"expired", "GET", "/api/v1/me", signed(map[string]any{"exp": now.Add(-time.Hour).Unix()}, "RS256"), "", false, 401},
		{"missing expiry", "GET", "/api/v1/me", signed(map[string]any{"exp": nil}, "RS256"), "", false, 401},
		{"future start", "GET", "/api/v1/me", signed(map[string]any{"nbf": now.Add(time.Hour).Unix()}, "RS256"), "", false, 401},
		{"wrong issuer", "GET", "/api/v1/me", signed(map[string]any{"iss": "https://other.example/"}, "RS256"), "", false, 401},
		{"wrong audience", "GET", "/api/v1/me", signed(map[string]any{"aud": "https://other.example/"}, "RS256"), "", false, 401},
		{"wrong algorithm", "GET", "/api/v1/me", signed(nil, "none"), "", false, 401},
		{"internal protected", "GET", "/internal/v1/hotels", "", "", true, 401},
		{"worker cancellation", "PUT", "/internal/v1/reservations/id/cancellation", worker, "queued-user", true, 204},
		{"worker cannot read users", "GET", "/internal/v1/reservations", worker, "", true, 403},
		{"worker cannot use public API", "GET", "/api/v1/me", worker, "", false, 403},
		{"different worker", "PUT", "/internal/v1/payments/id/cancellation", signed(map[string]any{"sub": "other@clients"}, "RS256"), "", true, 401},
		{"health remains public", "GET", "/manage/health", "", "", true, 204},
		{"callback exception", "GET", "/api/v1/callback", "", "", false, 204},
		{"authorize exception", "GET", "/api/v1/authorize", "", "", false, 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			req.Header.Set("X-User-Name", "forged-user")
			response := httptest.NewRecorder()
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if owner := Owner(r.Context(), "queued-user"); owner != tc.owner {
					t.Errorf("owner = %q, want %q", owner, tc.owner)
				}
				if bearer := Bearer(r.Context()); bearer != tc.token {
					t.Error("verified bearer changed")
				}
				w.WriteHeader(http.StatusNoContent)
			})
			validator.Protect(handler, tc.internal).ServeHTTP(response, req)
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d", response.Code, tc.status)
			}
		})
	}
	if fetches != 1 {
		t.Fatalf("fetched JWKS %d times, want 1", fetches)
	}
}
