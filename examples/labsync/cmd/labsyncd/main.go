// Command labsyncd syncs lab results from a FHIR server into a SQLite database and
// alerts on abnormal results. Its only HTTP endpoint is /healthz.
//
// Environment:
//
//	LABSYNC_FHIR_BASE      FHIR base URL (required)
//	LABSYNC_DB             SQLite file (default labsync.db)
//	LABSYNC_PSEUDONYM_KEY  hex, at least 32 bytes (required): keys the patient tokens in logs and alerts
//	LABSYNC_ADDR           health listener (default :8080)
//	LABSYNC_INTERVAL       poll interval (default 1m)
package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "modernc.org/sqlite" // pure Go: phicheck rejects cgo

	"example.com/labsync/internal/fhirlabs"
	"example.com/labsync/internal/notify"
	"example.com/labsync/internal/store"
	"example.com/labsync/internal/worker"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

func main() {
	if err := run(); err != nil {
		sinklib.Log("labsyncd exiting", sinklib.Str("error", err.Error()))
		os.Exit(1)
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func run() error {
	key, err := hex.DecodeString(os.Getenv("LABSYNC_PSEUDONYM_KEY"))
	if err != nil {
		return errors.New("LABSYNC_PSEUDONYM_KEY is not hex")
	}
	if err := phi.SetPseudonymKey(key); err != nil {
		return err
	}
	base := os.Getenv("LABSYNC_FHIR_BASE")
	if base == "" {
		return errors.New("LABSYNC_FHIR_BASE is required")
	}
	interval, err := time.ParseDuration(env("LABSYNC_INTERVAL", "1m"))
	if err != nil {
		return errors.New("LABSYNC_INTERVAL is not a duration")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	raw, err := sql.Open("sqlite", env("LABSYNC_DB", "labsync.db"))
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, raw)
	if err != nil {
		return err
	}
	defer st.Close()

	w := &worker.Worker{
		FHIR: &fhirlabs.Client{
			Base:   base,
			HTTP:   &http.Client{Timeout: 30 * time.Second},
			Ranges: fhirlabs.DefaultRanges,
		},
		Store:    st,
		Notifier: notify.LogNotifier{},
		Interval: interval,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(http.StatusOK)
		_, _ = rw.Write([]byte("ok\n"))
	})
	srv := &http.Server{Addr: env("LABSYNC_ADDR", ":8080"), Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			sinklib.Log("health listener failed", sinklib.Str("error", err.Error()))
			stop()
		}
	}()
	sinklib.Log("labsyncd started", sinklib.Str("interval", interval.String()))
	err = w.Run(ctx)
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shut)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
