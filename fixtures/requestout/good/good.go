// Package good logs requests the way PHI010 allows: the matched route and the method
// come from the server's route table, not the client. It reports nothing.
package good

import (
	"fmt"
	"log"
	"log/slog"
	"net/http"
)

func Auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			slog.Info("denied", "route", r.Pattern, "method", r.Method, "query_bytes", len(r.URL.RawQuery))
			// http.Error answers the client that sent the path value.
			http.Error(w, "no journey "+r.PathValue("id"), http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// A digest printed in hex, and the type of a body read failure.
func etag(sum []byte, err error) error {
	slog.Info("stored", "etag", fmt.Sprintf("%x", sum))
	log.Printf("etag %x", sum)
	return fmt.Errorf("read body: %T", err)
}
