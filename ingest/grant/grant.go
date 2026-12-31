// Package grant is the table of reviewed, named policies that ingestion adapters
// seal PHI under. A service picks a Grant by name; it never writes a phi.Policy.
//
// Why: phi.Policy is a plain func type, so an API that takes one lets any caller
// pass func(phi.Sink) bool { return true } and widen a value when it is read back
// from the database (audit finding W1). With Grant the caller chooses among the
// lines below, all of them reviewed, and none admits the log or analytics sinks.
//
// A grant that must admit another sink is a new line here, with its reason, and a
// CODEOWNERS review. Do not widen an existing grant: values already stored under
// it were written on the understanding of its current meaning.
package grant

import (
	"slices"

	"goop/trusted/phi"
)

// Grant names a reviewed policy. The zero Grant is invalid and admits nothing.
// Converting an arbitrary number (grant.Grant(7)) gives either a reviewed grant
// or an invalid one; it cannot give a new policy.
type Grant uint8

const (
	_ Grant = iota
	// ClinicianOnly: shown to the care team on screen, nowhere else. The default
	// for data that a service only displays.
	ClinicianOnly
	// Stored: shown to clinicians and written to the service's own database, so
	// a record can be kept and read back.
	Stored
	// Served: Stored, plus HTTP API responses (sinklib.WriteJSON, WriteHTML) to
	// the service's authenticated callers. Choose it only for an endpoint whose
	// callers are entitled to the record.
	Served
)

var table = map[Grant]struct {
	name  string
	sinks []phi.Sink
}{
	ClinicianOnly: {"clinician-only", []phi.Sink{phi.SinkClinicianUI}},
	Stored:        {"stored", []phi.Sink{phi.SinkClinicianUI, phi.SinkDatabase}},
	Served:        {"served", []phi.Sink{phi.SinkClinicianUI, phi.SinkDatabase, phi.SinkAPIResponse}},
}

// Valid reports whether g is one of the reviewed grants.
func (g Grant) Valid() bool { _, ok := table[g]; return ok }

func (g Grant) String() string {
	if e, ok := table[g]; ok {
		return e.name
	}
	return "invalid"
}

// Sinks returns a copy of the sinks g admits; nil for an invalid grant.
func (g Grant) Sinks() []phi.Sink { return slices.Clone(table[g].sinks) }

// Policy returns the phi.Policy for g, for the phi.New call in an ingestion
// adapter. An invalid grant gets a policy that admits nothing, so a mistake fails
// closed. Outside ingest/ a Policy is of no use: phi.New is PHI005 there.
func (g Grant) Policy() phi.Policy { return phi.AllowOnly(g.Sinks()...) }
