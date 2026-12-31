// Package journey derives where each patient is on an appointment journey from
// a snapshot of FHIR resources.
package journey

import (
	"slices"
	"strings"

	"github.com/cantwellnc/goop/examples/phi-journey/internal/fhir"
	"github.com/cantwellnc/goop/trusted/phi"
)

// Stage is where a journey currently stands.
type Stage string

// Journey stages.
const (
	Requested         Stage = "requested"
	Scheduled         Stage = "scheduled"
	CheckedIn         Stage = "checked_in"
	InProgress        Stage = "in_progress"
	AwaitingResults   Stage = "awaiting_results"
	FollowUpNeeded    Stage = "follow_up_needed"
	FollowUpScheduled Stage = "follow_up_scheduled"
	Completed         Stage = "completed"
	Cancelled         Stage = "cancelled"
	NoShow            Stage = "no_show"
)

// ActionKind is something still outstanding on a journey.
type ActionKind string

// Outstanding actions.
const (
	AwaitResult         ActionKind = "await_result"
	ScheduleAppointment ActionKind = "schedule_appointment"
	ScheduleProcedure   ActionKind = "schedule_procedure"
	AttendAppointment   ActionKind = "attend_appointment"
	Reschedule          ActionKind = "reschedule"
	ReviewOrder         ActionKind = "review_order"
)

// Action is one outstanding item. Ref names the order or appointment it is
// about.
type Action struct {
	Kind ActionKind `json:"kind"`
	Ref  string     `json:"ref"`
}

// Journey starts at one appointment and includes every follow-up appointment
// ordered out of it.
type Journey struct {
	ID           string // ID of the originating Appointment
	Patient      phi.Sensitive[string]
	Stage        Stage
	Appointments []string
	Actions      []Action
}

type orderKind int

const (
	other orderKind = iota
	diagnostic
	procedure
	consultation
)

// SNOMED CT ServiceRequest category codes.
func kindOf(sr fhir.ServiceRequest) orderKind {
	for _, c := range sr.Category {
		for _, cd := range c.Coding {
			switch cd.Code {
			case "108252007", "363679005": // laboratory, imaging
				return diagnostic
			case "387713003": // surgical procedure
				return procedure
			case "11429006": // consultation
				return consultation
			}
		}
	}
	return other
}

type index struct {
	encounters map[string][]fhir.Encounter        // by appointment ID
	orders     map[string][]fhir.ServiceRequest   // by encounter ID
	booked     map[string][]fhir.Appointment      // by order ID
	reports    map[string][]fhir.DiagnosticReport // by order ID
	procedures map[string][]fhir.Procedure        // by order ID
}

// refID returns the ID in a relative reference of the given type.
func refID(r fhir.Reference, resourceType string) (string, bool) {
	id, ok := strings.CutPrefix(r.Reference, resourceType+"/")
	return id, ok && id != ""
}

// patientOf returns the appointment's patient. Ingestion leaves Actor zero for
// participants that are not patients.
func patientOf(a fhir.Appointment) phi.Sensitive[string] {
	for _, p := range a.Participant {
		if !isZero(p.Actor.Reference) {
			return p.Actor.Reference
		}
	}
	return phi.Sensitive[string]{}
}

// isZero reports whether there is no patient reference.
func isZero(p phi.Sensitive[string]) bool { return phi.Equal(p, phi.Sensitive[string]{}) }

func buildIndex(s fhir.Snapshot) index {
	ix := index{
		encounters: map[string][]fhir.Encounter{},
		orders:     map[string][]fhir.ServiceRequest{},
		booked:     map[string][]fhir.Appointment{},
		reports:    map[string][]fhir.DiagnosticReport{},
		procedures: map[string][]fhir.Procedure{},
	}
	for _, e := range s.Encounters {
		for _, r := range e.Appointment {
			if id, ok := refID(r, "Appointment"); ok {
				ix.encounters[id] = append(ix.encounters[id], e)
			}
		}
	}
	for _, o := range s.ServiceRequests {
		if o.Status == "draft" || o.Status == "revoked" || o.Status == "entered-in-error" {
			continue
		}
		if id, ok := refID(o.Encounter, "Encounter"); ok {
			ix.orders[id] = append(ix.orders[id], o)
		}
	}
	for _, a := range s.Appointments {
		for _, r := range a.BasedOn {
			if id, ok := refID(r, "ServiceRequest"); ok {
				ix.booked[id] = append(ix.booked[id], a)
			}
		}
	}
	for _, d := range s.DiagnosticReports {
		for _, r := range d.BasedOn {
			if id, ok := refID(r, "ServiceRequest"); ok {
				ix.reports[id] = append(ix.reports[id], d)
			}
		}
	}
	for _, p := range s.Procedures {
		for _, r := range p.BasedOn {
			if id, ok := refID(r, "ServiceRequest"); ok {
				ix.procedures[id] = append(ix.procedures[id], p)
			}
		}
	}
	return ix
}

// Derive builds journeys from a snapshot, sorted by ID. Resources are linked
// only when they belong to the same patient, so a bad reference cannot attach
// one patient's orders or results to another's journey.
func Derive(s fhir.Snapshot) []Journey {
	ix := buildIndex(s)

	// An appointment booked against a known order of the same patient belongs
	// to that order's journey; every other appointment starts its own.
	orderPatient := map[string]phi.Sensitive[string]{}
	for _, list := range ix.orders {
		for _, o := range list {
			orderPatient[o.ID] = o.Subject.Reference
		}
	}
	isFollowUp := func(a fhir.Appointment) bool {
		for _, r := range a.BasedOn {
			if id, ok := refID(r, "ServiceRequest"); ok {
				if p, known := orderPatient[id]; known && phi.Equal(p, patientOf(a)) {
					return true
				}
			}
		}
		return false
	}

	var out []Journey
	for _, a := range s.Appointments {
		if a.Status == "entered-in-error" || isZero(patientOf(a)) || isFollowUp(a) {
			continue
		}
		out = append(out, ix.walk(a))
	}
	slices.SortFunc(out, func(a, b Journey) int { return strings.Compare(a.ID, b.ID) })
	return out
}

type flags struct {
	inProgress, checkedIn, visitDone, booked, requested bool
	needsFollowUp, awaiting, followUpBooked, noShow     bool
}

func (ix index) walk(root fhir.Appointment) Journey {
	patient := patientOf(root)
	j := Journey{ID: root.ID, Patient: patient, Actions: []Action{}}
	var f flags

	queue := []fhir.Appointment{root}
	seenAppt, seenOrder := map[string]bool{root.ID: true}, map[string]bool{}
	for len(queue) > 0 {
		a := queue[0]
		queue = queue[1:]
		j.Appointments = append(j.Appointments, a.ID)

		var encounterLive, encounterDone bool
		for _, e := range ix.encounters[a.ID] {
			if !phi.Equal(e.Subject.Reference, patient) || e.Status == "entered-in-error" || e.Status == "cancelled" {
				continue
			}
			encounterLive = encounterLive || e.Status == "in-progress"
			encounterDone = encounterDone || e.Status == "finished"

			for _, o := range ix.orders[e.ID] {
				if seenOrder[o.ID] || !phi.Equal(o.Subject.Reference, patient) {
					continue
				}
				seenOrder[o.ID] = true
				for _, next := range ix.booked[o.ID] {
					if next.Status != "entered-in-error" && phi.Equal(patientOf(next), patient) && !seenAppt[next.ID] {
						seenAppt[next.ID] = true
						queue = append(queue, next)
					}
				}
				ix.order(o, patient, &j, &f)
			}
		}

		switch {
		case a.Status == "cancelled" || a.Status == "noshow":
			// A lost follow-up is covered by its order, which reopens.
			if a.ID == root.ID {
				f.noShow = a.Status == "noshow"
				j.Actions = append(j.Actions, Action{Reschedule, "Appointment/" + a.ID})
				j.Stage = Cancelled
				if f.noShow {
					j.Stage = NoShow
				}
				return j
			}
		case encounterDone || a.Status == "fulfilled":
			f.visitDone = true
		case encounterLive:
			f.inProgress = true
		case a.Status == "arrived" || a.Status == "checked-in":
			f.checkedIn = true
		case a.Status == "booked":
			f.booked = true
		default: // proposed, pending, waitlist
			f.requested = true
		}
		if a.ID != root.ID && (a.Status == "booked" || a.Status == "proposed" || a.Status == "pending") && !encounterDone && !encounterLive {
			j.Actions = append(j.Actions, Action{AttendAppointment, "Appointment/" + a.ID})
		}
	}

	j.Stage = stage(f)
	return j
}

// finished reports whether the patient's encounter for an appointment is over,
// even if the appointment status has not caught up.
func (ix index) finished(a fhir.Appointment, patient phi.Sensitive[string]) bool {
	return slices.ContainsFunc(ix.encounters[a.ID], func(e fhir.Encounter) bool {
		return e.Status == "finished" && phi.Equal(e.Subject.Reference, patient)
	})
}

// order records what is still outstanding for one order.
func (ix index) order(o fhir.ServiceRequest, patient phi.Sensitive[string], j *Journey, f *flags) {
	ref := "ServiceRequest/" + o.ID
	var active bool // a live appointment is booked against the order
	var attended bool
	for _, a := range ix.booked[o.ID] {
		if !phi.Equal(patientOf(a), patient) {
			continue
		}
		switch a.Status {
		case "cancelled", "noshow", "entered-in-error":
		case "fulfilled":
			attended = true
		default:
			if ix.finished(a, patient) {
				attended = true
			} else {
				active = true
			}
		}
	}
	done := o.Status == "completed"

	switch kindOf(o) {
	case diagnostic:
		for _, d := range ix.reports[o.ID] {
			final := d.Status == "final" || d.Status == "amended" || d.Status == "corrected" || d.Status == "appended"
			done = done || (final && phi.Equal(d.Subject.Reference, patient))
		}
		if !done {
			f.awaiting = true
			j.Actions = append(j.Actions, Action{AwaitResult, ref})
		}
	case procedure:
		for _, p := range ix.procedures[o.ID] {
			done = done || (p.Status == "completed" && phi.Equal(p.Subject.Reference, patient))
		}
		switch {
		case done:
		case active || attended:
			f.followUpBooked = true
		default:
			f.needsFollowUp = true
			j.Actions = append(j.Actions, Action{ScheduleProcedure, ref})
		}
	case consultation:
		switch {
		case done || attended:
		case active:
			f.followUpBooked = true
		default:
			f.needsFollowUp = true
			j.Actions = append(j.Actions, Action{ScheduleAppointment, ref})
		}
	default:
		// An order we cannot classify must not let the journey look complete.
		if !done {
			f.needsFollowUp = true
			j.Actions = append(j.Actions, Action{ReviewOrder, ref})
		}
	}
}

// stage picks the most pressing state: what is happening now, then what needs
// someone to act, then what is merely pending.
func stage(f flags) Stage {
	switch {
	case f.inProgress:
		return InProgress
	case f.checkedIn:
		return CheckedIn
	case f.needsFollowUp:
		return FollowUpNeeded
	case f.awaiting:
		return AwaitingResults
	case f.followUpBooked || (f.visitDone && (f.booked || f.requested)):
		return FollowUpScheduled
	case f.booked:
		return Scheduled
	case f.requested:
		return Requested
	default:
		return Completed
	}
}
