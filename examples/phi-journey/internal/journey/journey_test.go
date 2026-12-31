package journey

import (
	"testing"
	"time"

	"github.com/cantwellnc/goop/examples/phi-journey/internal/fhir"
	"github.com/cantwellnc/goop/trusted/phi"
)

func ref(s string) fhir.Reference { return fhir.Reference{Reference: s} }

func pat(s string) fhir.PatientRef {
	return fhir.PatientRef{Reference: phi.New(s, "", phi.AllowOnly(phi.SinkAPIResponse))}
}

func appt(id, status, patient string, basedOn ...string) fhir.Appointment {
	a := fhir.Appointment{ID: id, Status: status, Participant: []fhir.Participant{{Actor: pat("Patient/" + patient)}}}
	for _, o := range basedOn {
		a.BasedOn = append(a.BasedOn, ref("ServiceRequest/"+o))
	}
	return a
}

func encounter(id, status, patient, appointment string) fhir.Encounter {
	return fhir.Encounter{ID: id, Status: status, Subject: pat("Patient/" + patient),
		Appointment: []fhir.Reference{ref("Appointment/" + appointment)}}
}

func order(id, code, patient, enc string) fhir.ServiceRequest {
	return fhir.ServiceRequest{ID: id, Status: "active", Subject: pat("Patient/" + patient), Encounter: ref("Encounter/" + enc),
		Category: []fhir.CodeableConcept{{Coding: []fhir.Coding{{Code: code}}}}}
}

func report(id, status, patient, ord string) fhir.DiagnosticReport {
	return fhir.DiagnosticReport{ID: id, Status: status, Subject: pat("Patient/" + patient),
		BasedOn: []fhir.Reference{ref("ServiceRequest/" + ord)}}
}

const (
	lab     = "108252007"
	surgery = "387713003"
	consult = "11429006"
)

// visit is a finished first appointment with the given orders.
func visit(orders ...fhir.ServiceRequest) fhir.Snapshot {
	return fhir.Snapshot{
		Appointments:    []fhir.Appointment{appt("a1", "fulfilled", "p1")},
		Encounters:      []fhir.Encounter{encounter("e1", "finished", "p1", "a1")},
		ServiceRequests: orders,
	}
}

func TestStages(t *testing.T) {
	one := func(a fhir.Appointment) fhir.Snapshot { return fhir.Snapshot{Appointments: []fhir.Appointment{a}} }
	with := func(s fhir.Snapshot, f func(*fhir.Snapshot)) fhir.Snapshot { f(&s); return s }
	followUp := func(status string) fhir.Snapshot {
		return with(visit(order("o1", consult, "p1", "e1")), func(s *fhir.Snapshot) {
			s.Appointments = append(s.Appointments, appt("a2", status, "p1", "o1"))
		})
	}

	tests := []struct {
		name string
		in   fhir.Snapshot
		want Stage
	}{
		{"proposed", one(appt("a1", "proposed", "p1")), Requested},
		{"booked", one(appt("a1", "booked", "p1")), Scheduled},
		{"arrived", one(appt("a1", "arrived", "p1")), CheckedIn},
		{"cancelled", one(appt("a1", "cancelled", "p1")), Cancelled},
		{"no show", one(appt("a1", "noshow", "p1")), NoShow},
		{"in progress", with(one(appt("a1", "arrived", "p1")), func(s *fhir.Snapshot) {
			s.Encounters = []fhir.Encounter{encounter("e1", "in-progress", "p1", "a1")}
		}), InProgress},
		{"visit with no orders", visit(), Completed},
		{"lab pending", visit(order("o1", lab, "p1", "e1")), AwaitingResults},
		{"preliminary result", with(visit(order("o1", lab, "p1", "e1")), func(s *fhir.Snapshot) {
			s.DiagnosticReports = []fhir.DiagnosticReport{report("r1", "preliminary", "p1", "o1")}
		}), AwaitingResults},
		{"final result", with(visit(order("o1", lab, "p1", "e1")), func(s *fhir.Snapshot) {
			s.DiagnosticReports = []fhir.DiagnosticReport{report("r1", "final", "p1", "o1")}
		}), Completed},
		{"another patient's result", with(visit(order("o1", lab, "p1", "e1")), func(s *fhir.Snapshot) {
			s.DiagnosticReports = []fhir.DiagnosticReport{report("r1", "final", "p2", "o1")}
		}), AwaitingResults},
		{"follow-up not booked", visit(order("o1", consult, "p1", "e1"), order("o2", lab, "p1", "e1")), FollowUpNeeded},
		{"follow-up booked", followUp("booked"), FollowUpScheduled},
		{"follow-up cancelled", followUp("cancelled"), FollowUpNeeded},
		{"follow-up attended", followUp("fulfilled"), Completed},
		{"procedure not booked", visit(order("o1", surgery, "p1", "e1")), FollowUpNeeded},
		{"procedure done", with(visit(order("o1", surgery, "p1", "e1")), func(s *fhir.Snapshot) {
			s.Procedures = []fhir.Procedure{{ID: "x1", Status: "completed", Subject: pat("Patient/p1"),
				BasedOn: []fhir.Reference{ref("ServiceRequest/o1")}}}
		}), Completed},
		{"unclassified order", visit(order("o1", "0000", "p1", "e1")), FollowUpNeeded},
		{"follow-up seen, status stale", with(followUp("booked"), func(s *fhir.Snapshot) {
			s.Encounters = append(s.Encounters, encounter("e2", "finished", "p1", "a2"))
		}), Completed},
		{"follow-up orders more work", with(followUp("fulfilled"), func(s *fhir.Snapshot) {
			s.Encounters = append(s.Encounters, encounter("e2", "finished", "p1", "a2"))
			s.ServiceRequests = append(s.ServiceRequests, order("o9", surgery, "p1", "e2"))
		}), FollowUpNeeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Derive(tt.in)
			if len(got) != 1 {
				t.Fatalf("got %d journeys, want 1", len(got))
			}
			if got[0].Stage != tt.want {
				t.Errorf("stage = %s, want %s (actions %v)", got[0].Stage, tt.want, got[0].Actions)
			}
		})
	}
}

func TestOtherPatientsAppointmentIsNotAFollowUp(t *testing.T) {
	s := visit(order("o1", consult, "p1", "e1"))
	s.Appointments = append(s.Appointments, appt("a2", "booked", "p2", "o1"))
	got := Derive(s)
	if len(got) != 2 || got[0].Stage != FollowUpNeeded || len(got[0].Appointments) != 1 || got[1].Stage != Scheduled {
		t.Fatalf("patients were mixed: %d journeys", len(got))
	}
}

func TestTrackerRecordsTransitions(t *testing.T) {
	tr, now := NewTracker(), time.Now()
	derive := func(status, patient string) []Journey {
		return Derive(fhir.Snapshot{Appointments: []fhir.Appointment{appt("a1", status, patient)}})
	}
	tr.Update(derive("booked", "p1"), now)
	if changed := tr.Update(derive("booked", "p1"), now); len(changed) != 0 {
		t.Fatal("unchanged journey reported")
	}
	tr.Update(derive("arrived", "p1"), now)
	r, _ := tr.Get("a1")
	if len(r.History) != 2 || r.History[1].From != Scheduled || r.History[1].To != CheckedIn {
		t.Fatalf("history = %+v", r.History)
	}
	tr.Update(derive("booked", "p2"), now)
	if r, _ := tr.Get("a1"); len(r.History) != 1 {
		t.Fatal("history carried across patients")
	}
}
