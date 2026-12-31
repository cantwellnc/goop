// Command patientd wires the adapted service together.
package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"time"

	trialingest "github.com/cantwellnc/goop/trial/ingest/trial"
	"github.com/cantwellnc/goop/trial/adapted/api"
	"github.com/cantwellnc/goop/trial/adapted/jobs"
	"github.com/cantwellnc/goop/trial/adapted/repo"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

type consoleNotifier struct{}

func (consoleNotifier) Remind(_ context.Context, r trialingest.Record) error {
	sinklib.Clinician("call back", trialingest.Wrap(r).Phone)
	return nil
}

func main() {
	store := repo.NewMemory()
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	srv := &api.Server{Repo: store, Log: logger}
	job := &jobs.Reminders{Repo: store, Notify: consoleNotifier{}, Wards: []string{"4W"}}
	go job.Run(context.Background(), time.Minute)
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", srv.Routes()))
}
