// Command careview serves the clinician chart and notes API.
//
// Environment:
//
//	CAREVIEW_ADDR           listen address (default :8080)
//	CAREVIEW_DB             SQLite DSN (default file:careview.db)
//	CAREVIEW_PSEUDONYM_KEY  hex HMAC key for audit pseudonyms, at least 32 bytes
//	CAREVIEW_TOKENS         comma-separated token=clinician pairs
//	CAREVIEW_SEED           "1" to insert synthetic patients
package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	"example.com/careview/internal/audit"
	"example.com/careview/internal/httpapi"
	"example.com/careview/internal/store"
	"github.com/cantwellnc/goop/trusted/phi"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("careview stopped", "err", err)
		os.Exit(1)
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func parseTokens(s string) (httpapi.Tokens, error) {
	t := httpapi.Tokens{}
	for _, pair := range strings.Split(s, ",") {
		tok, who, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok || tok == "" || who == "" {
			return nil, errors.New("CAREVIEW_TOKENS: want token=clinician pairs")
		}
		t[tok] = who
	}
	return t, nil
}

func run(log *slog.Logger) error {
	key, err := hex.DecodeString(os.Getenv("CAREVIEW_PSEUDONYM_KEY"))
	if err != nil {
		return errors.New("CAREVIEW_PSEUDONYM_KEY is not hex")
	}
	if err := phi.SetPseudonymKey(key); err != nil {
		return err
	}
	tokens, err := parseTokens(os.Getenv("CAREVIEW_TOKENS"))
	if err != nil {
		return err
	}

	db, err := sql.Open("sqlite", env("CAREVIEW_DB", "file:careview.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := store.Migrate(ctx, db); err != nil {
		return err
	}
	if os.Getenv("CAREVIEW_SEED") == "1" {
		if err := store.Seed(ctx, db); err != nil {
			return err
		}
	}

	srv := &httpapi.Server{
		Repo:   store.NewSQLRepo(db),
		Audit:  audit.NewTrail(os.Stdout),
		Log:    log,
		Tokens: tokens,
	}
	hs := &http.Server{
		Addr:              env("CAREVIEW_ADDR", ":8080"),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	log.Info("listening", "addr", hs.Addr)
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
