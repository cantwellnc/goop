// Command patientd wires the draft service together.
package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/cantwellnc/goop/trial/draft/api"
	"github.com/cantwellnc/goop/trial/draft/jobs"
	"github.com/cantwellnc/goop/trial/draft/repo"
	"github.com/cantwellnc/goop/trial/patient"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

type consoleNotifier struct{}

func (consoleNotifier) Remind(_ context.Context, p patient.Patient) error {
	sinklib.Clinician("call back", p.Phone)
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
