// Command journeyd polls a FHIR server and serves patient appointment journeys.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cantwellnc/goop/examples/phi-journey/internal/api"
	"github.com/cantwellnc/goop/examples/phi-journey/internal/audit"
	"github.com/cantwellnc/goop/examples/phi-journey/internal/fhir"
	"github.com/cantwellnc/goop/examples/phi-journey/internal/journey"
	"github.com/cantwellnc/goop/trusted/phi"
)

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("exiting", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	interval, err := time.ParseDuration(env("POLL_INTERVAL", "10s"))
	if err != nil || interval <= 0 {
		return errors.New("POLL_INTERVAL must be a positive duration")
	}
	client, err := fhir.NewClient(env("FHIR_BASE_URL", "http://localhost:8080/fhir"),
		os.Getenv("FHIR_TOKEN"), os.Getenv("ALLOW_INSECURE_FHIR") == "true")
	if err != nil {
		return err
	}

	key := []byte(os.Getenv("PSEUDONYM_KEY"))
	if len(key) == 0 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return err
		}
		log.Warn("PSEUDONYM_KEY unset: pseudonyms will change on restart")
	}
	if err := phi.SetPseudonymKey(key); err != nil {
		return errors.New("PSEUDONYM_KEY must be at least 32 bytes")
	}

	var auditTo io.Writer = os.Stdout
	if path := os.Getenv("AUDIT_LOG"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		auditTo = f
	}
	auditor := audit.New(auditTo)

	tracker := journey.NewTracker()
	handler, err := (&api.Server{Tracker: tracker, Audit: auditor,
		StaleAfter: max(3*interval, time.Minute)}).Handler(os.Getenv("API_TOKEN"))
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              env("LISTEN_ADDR", "127.0.0.1:8081"),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- server.ListenAndServe() }()
	log.Info("listening", "addr", server.Addr, "poll_interval", interval.String())

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		poll(ctx, log, client, tracker, auditor)
		select {
		case <-ticker.C:
		case err := <-serveErr:
			return err
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return server.Shutdown(shutdown)
		}
	}
}

// poll refreshes the tracker. On any failure the previous journeys are kept.
func poll(ctx context.Context, log *slog.Logger, client *fhir.Client, tracker *journey.Tracker,
	auditor *audit.Logger) {
	snapshot, err := client.Fetch(ctx)
	outcome := "ok"
	if err != nil {
		outcome = "failed"
	}
	if auditErr := auditor.Record(audit.Event{Actor: "journeyd", Action: "fhir.poll", Outcome: outcome,
		Count: len(snapshot.Appointments)}); auditErr != nil {
		log.Error("audit unavailable; discarding poll")
		return
	}
	if err != nil {
		log.Warn("poll failed", "error", err.Error())
		return
	}
	for _, r := range tracker.Update(journey.Derive(snapshot), time.Now().UTC()) {
		last := r.History[len(r.History)-1]
		journeyToken, err := fhir.PseudonymOf("Appointment/" + r.ID)
		if err != nil {
			log.Error("pseudonym unavailable; transition not logged")
			continue
		}
		patientToken, err := phi.Pseudonym(r.Patient)
		if err != nil {
			log.Error("pseudonym unavailable; transition not logged")
			continue
		}
		log.Info("journey transition",
			"journey", journeyToken,
			"patient", patientToken,
			"from", string(last.From), "to", string(last.To), "open_actions", len(r.Actions))
	}
}
