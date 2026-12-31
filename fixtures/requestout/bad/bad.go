// Package bad is application code (not ingestion) that puts request input into errors
// and logs. Mutant 46 of the phi-journey trial (auth middleware logging r.URL) is the
// first case. Every line marked `want PHI010` must be reported.
package bad

import (
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/url"
)

func Auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			log.Printf("denied %s", r.URL)                            // want PHI010
			slog.Info("denied", "query", r.URL.RawQuery)              // want PHI010
			slog.Warn("denied", "uri", r.RequestURI)                  // want PHI010
			log.Print("denied ", r.Header)                            // want PHI010
			fmt.Println("patient", r.URL.Query().Get("patient"))      // want PHI010
			slog.Info("denied", slog.String("id", r.PathValue("id"))) // want PHI010
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func lookup(r *http.Request, q url.Values) error {
	if r.FormValue("mrn") == "" {
		return fmt.Errorf("no patient %s", r.FormValue("mrn")) // want PHI010
	}
	if len(q) == 0 {
		return fmt.Errorf("bad query %v", q) // want PHI010
	}
	return errors.New("bad referer " + r.Referer()) // want PHI010
}

func upstream(u *url.URL) { log.Printf("fetching %s", u) } // want PHI010

// PHI010 judges each argument by its own syntax and type; it does not follow a
// request value into a local variable. This leak is not reported (docs/18-adoption.md).
func laundered(r *http.Request) {
	raw := r.URL.String()
	log.Printf("denied %s", raw)
}

// cmd/seed in the phi-journey example: an upstream error body echoed into an error.
func seed(res *http.Response) error {
	msg, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
	if len(msg) > 1024 {
		log.Println("long body", msg) // want PHI010
	}
	return fmt.Errorf("status %d: %s", res.StatusCode, msg) // want PHI010
}
