package auth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Worker struct {
	client   *http.Client
	endpoint string
	form     string

	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

func NewWorker(config Config, secret string) (*Worker, error) {
	if config.WorkerClientID == "" && secret == "" {
		return nil, nil
	}
	if config.WorkerClientID == "" || secret == "" {
		return nil, errors.New("set OIDC_WORKER_CLIENT_ID and OIDC_WORKER_CLIENT_SECRET for Gateway retries")
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {config.WorkerClientID},
		"client_secret": {secret},
		"audience":      {config.Audience},
	}
	return &Worker{
		client: oidcClient(), endpoint: strings.TrimRight(config.Issuer, "/") + "/oauth/token", form: form.Encode(),
	}, nil
}

func (w *Worker) Token(ctx context.Context) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if time.Until(w.expiresAt) > 15*time.Second {
		return w.token, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.endpoint, strings.NewReader(w.form))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var response struct {
		Token     string `json:"access_token"`
		TokenType string `json:"token_type"`
		ExpiresIn int    `json:"expires_in"`
	}
	if err := getJSON(w.client, req, &response); err != nil {
		return "", err
	}
	if response.Token == "" || !strings.EqualFold(response.TokenType, "Bearer") || response.ExpiresIn <= 0 {
		return "", errors.New("invalid Auth0 worker token response")
	}
	w.token = response.Token
	w.expiresAt = time.Now().Add(time.Duration(response.ExpiresIn) * time.Second)
	return w.token, nil
}
