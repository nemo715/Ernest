package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// Auth is the API-key registry for SaaS-style deployments: keys map to
// tenant user ids. Zero-value is not usable; build via NewAuth.
type Auth struct {
	keys map[string]string // key -> user id
}

// NewAuth builds an auth registry from key->user pairs (both must be
// non-empty; later duplicates overwrite earlier ones).
func NewAuth(pairs map[string]string) *Auth {
	m := make(map[string]string, len(pairs))
	for k, u := range pairs {
		if k == "" || u == "" {
			continue
		}
		m[k] = u
	}
	return &Auth{keys: m}
}

// Identify resolves a presented key to its tenant user.
func (a *Auth) Identify(key string) (string, bool) {
	if a == nil || key == "" {
		return "", false
	}
	u, ok := a.keys[key]
	return u, ok
}

// Len reports how many keys are registered.
func (a *Auth) Len() int { return len(a.keys) }

type ctxKey int

const userIDKey ctxKey = 1

// UserIDFrom returns the authenticated tenant on this request, if the
// server runs with auth enabled.
func UserIDFrom(ctx context.Context) (string, bool) {
	u, ok := ctx.Value(userIDKey).(string)
	return u, ok && u != ""
}

// ServeHTTP guards s.mux: with auth configured, every path except
// /healthz requires a key via "Authorization: Bearer <key>",
// "X-API-Key: <key>" or ?api_key=. The resolved tenant is injected
// into the request context.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		s.mux.ServeHTTP(w, r)
		return
	}
	if r.URL.Path == "/healthz" {
		s.mux.ServeHTTP(w, r)
		return
	}
	key := ""
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		key = strings.TrimPrefix(h, "Bearer ")
	}
	if strings.TrimSpace(key) == "" {
		key = r.Header.Get("X-API-Key")
	}
	if strings.TrimSpace(key) == "" {
		key = r.URL.Query().Get("api_key")
	}
	user, ok := s.auth.Identify(strings.TrimSpace(key))
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":"unauthorized: missing or invalid API key"}`)
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), userIDKey, user))
	s.mux.ServeHTTP(w, r)
}
