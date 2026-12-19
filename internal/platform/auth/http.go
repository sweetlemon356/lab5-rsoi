package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
)

type identity struct {
	subject string
	bearer  string
	worker  bool
}

type identityKey struct{}
type outgoingTokenKey struct{}

func Subject(ctx context.Context) string {
	actor, _ := ctx.Value(identityKey{}).(identity)
	return actor.subject
}

// Owner returns the verified user. A cleanup worker uses the owner in its queued task.
func Owner(ctx context.Context, taskOwner string) string {
	actor, _ := ctx.Value(identityKey{}).(identity)
	if actor.worker {
		return taskOwner
	}
	return actor.subject
}

func WithBearer(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, outgoingTokenKey{}, token)
}

func Bearer(ctx context.Context) string {
	if token, ok := ctx.Value(outgoingTokenKey{}).(string); ok {
		return token
	}
	actor, _ := ctx.Value(identityKey{}).(identity)
	return actor.bearer
}

// WithSubject supplies an already verified identity to a handler or test fixture.
func WithSubject(ctx context.Context, subject string) context.Context {
	return context.WithValue(ctx, identityKey{}, identity{subject: subject})
}

func (v *Validator) Protect(next http.Handler, internal bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		publicAPI := (path == "/api" || strings.HasPrefix(path, "/api/")) &&
			path != "/api/v1/authorize" && path != "/api/v1/callback"
		internalAPI := internal && (path == "/internal" || strings.HasPrefix(path, "/internal/"))
		if !publicAPI && !internalAPI {
			next.ServeHTTP(w, r)
			return
		}
		values := r.Header.Values("Authorization")
		if len(values) != 1 {
			unauthorized(w)
			return
		}
		fields := strings.Fields(values[0])
		if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
			unauthorized(w)
			return
		}
		actor, err := v.verify(r.Context(), fields[1])
		if err != nil {
			if errors.Is(err, errInvalidToken) {
				unauthorized(w)
			} else {
				slog.WarnContext(r.Context(), "OIDC signing keys unavailable", "error", err)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_ = json.NewEncoder(w).Encode(map[string]string{"message": "access token verification temporarily unavailable"})
			}
			return
		}
		if actor.worker && (!internalAPI || !cleanupRoute(r.Method, path)) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "insufficient permissions"})
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, actor)))
	})
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": "invalid or missing access token"})
}

func cleanupRoute(method, path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/internal/v1/"), "/")
	if len(parts) == 3 && method == http.MethodPut {
		return (parts[0] == "payments" || parts[0] == "reservations") && parts[2] == "cancellation"
	}
	return len(parts) == 4 && method == http.MethodDelete && parts[0] == "loyalty" && parts[2] == "reservations"
}
