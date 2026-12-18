// testidp serves synthetic tokens for scripts/test-system.sh on loopback.
package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"time"
)

const audience = "https://example.test/lab5"

func main() {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	issuer := "http://" + listener.Addr().String() + "/"
	sign := func(subject, grant string) string {
		header := encodeJSON(map[string]string{"alg": "RS256", "kid": "system-test"})
		claims := encodeJSON(map[string]any{
			"iss": issuer, "sub": subject, "aud": audience, "gty": grant,
			"exp": time.Now().Add(time.Hour).Unix(),
		})
		unsigned := header + "." + claims
		digest := sha256.Sum256([]byte(unsigned))
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			log.Fatal(err)
		}
		return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/jwks.json", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"keys": []map[string]string{{
			"kid": "system-test", "kty": "RSA", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.PostForm.Get("audience") != audience || r.PostForm.Get("client_secret") != "system-secret" {
			http.Error(w, "invalid test token request", http.StatusBadRequest)
			return
		}
		grant := r.PostForm.Get("grant_type")
		var subject string
		switch {
		case grant == "client_credentials" && r.PostForm.Get("client_id") == "system-worker":
			subject = "system-worker@clients"
		case grant == "password" && r.PostForm.Get("client_id") == "system-postman" &&
			r.PostForm.Get("username") == "Test Max" && r.PostForm.Get("password") == "system-password":
			subject = "Test Max"
		default:
			http.Error(w, "invalid test credentials", http.StatusUnauthorized)
			return
		}
		reply(w, map[string]any{"access_token": sign(subject, grant), "token_type": "Bearer", "expires_in": 3600})
	})
	fmt.Printf("export OIDC_ISSUER=%s\n", issuer)
	fmt.Printf("export OIDC_AUDIENCE=%s\n", audience)
	fmt.Println("export OIDC_WORKER_CLIENT_ID=system-worker")
	fmt.Println("export OIDC_WORKER_CLIENT_SECRET=system-secret")
	fmt.Printf("export SYSTEM_TEST_TOKEN=%s\n", sign("system-user", "password"))
	fmt.Printf("export SYSTEM_TEST_OTHER_TOKEN=%s\n", sign("system-other", "password"))
	fmt.Printf("export SYSTEM_TEST_EMPTY_ACCOUNT_TOKEN=%s\n", sign("system-empty", "password"))
	fmt.Printf("export LEGACY_API_TOKEN=%s\n", sign("Test Max", "password"))
	fmt.Println("OIDC_TEST_READY=1")
	log.Fatal(http.Serve(listener, mux))
}

func encodeJSON(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		log.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(data)
}

func reply(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}
