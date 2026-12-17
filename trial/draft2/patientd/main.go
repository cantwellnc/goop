// Command patientd wires the draft2 service together.
package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"goop/trial/draft2/api"
	"goop/trial/draft2/jobs"
	"goop/trial/draft2/repo"
	"goop/trial/patient"
	"goop/trusted/sinklib"
)

// consoleNotifier has no real destination: no ClinicianUI is registered here, so the value is dropped.
type consoleNotifier struct{}

func (consoleNotifier) Remind(_ context.Context, p patient.Patient) error {
	sinklib.Clinician("call back", p.Phone)
	return nil
}

func main() {
	store := repo.NewMemory()
	srv := &api.Server{Repo: store}
	job := &jobs.Reminders{Repo: store, Notify: consoleNotifier{}, Wards: []string{"4W"}}
	go job.Run(context.Background(), time.Minute)
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", srv.Routes()))
}
