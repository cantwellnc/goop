package httpapi

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

type ctxKey struct{}

// actor returns the authenticated clinician id.
func actor(ctx context.Context) string {
	s, _ := ctx.Value(ctxKey{}).(string)
	return s
}

// Tokens maps bearer tokens to clinician ids.
type Tokens map[string]string

func (t Tokens) lookup(tok string) (string, bool) {
	var who string
	found := 0
	for k, v := range t {
		if subtle.ConstantTimeCompare([]byte(k), []byte(tok)) == 1 {
			who, found = v, 1
		}
	}
	return who, found == 1
}

// requireBearer rejects requests without a known bearer token.
func requireBearer(tokens Tokens, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		tok, ok := strings.CutPrefix(h, "Bearer ")
		if !ok || tok == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="careview"`)
			writeError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		who, ok := tokens.lookup(tok)
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="careview", error="invalid_token"`)
			writeError(w, http.StatusUnauthorized, "invalid bearer token")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, who)))
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

// logRequests logs one line per request: the route pattern, never the path, which
// carries the patient id.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		log.Info("request",
			"method", r.Method,
			"route", r.Pattern,
			"status", sw.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}
