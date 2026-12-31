// Package grant is the table of reviewed, named policies that ingestion adapters
// seal PHI under. A service picks a Grant by name; it never writes a phi.Policy.
//
// Why: phi.Policy is a plain func type, so an API that takes one lets any caller
// pass func(phi.Sink) bool { return true } and widen a value when it is read back
// from the database (audit finding W1). With Grant the caller chooses among the
// lines below, all of them reviewed, and none admits the log or analytics sinks.
//
// The sinks of each grant are defined in trusted/phi/grants.go, so that a `phi`
// struct tag for phi.DecodeJSON names the same grants. A new grant is an entry there
// and a constant here, with a CODEOWNERS review.
package grant

import (
	"slices"

	"github.com/cantwellnc/goop/trusted/phi"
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

// table maps each Grant to its entry in phi's reviewed grant table (trusted/phi/
// grants.go), which also backs DecodeJSON's phi tags, so the two cannot drift.
var table = func() map[Grant]struct {
	name  string
	sinks []phi.Sink
} {
	t := map[Grant]struct {
		name  string
		sinks []phi.Sink
	}{}
	for g, name := range map[Grant]string{ClinicianOnly: "clinician-only", Stored: "stored", Served: "served"} {
		sinks, ok := phi.GrantSinks(name)
		if !ok {
			panic("grant: a constant here is missing from trusted/phi/grants.go")
		}
		t[g] = struct {
			name  string
			sinks []phi.Sink
		}{name, sinks}
	}
	return t
}()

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
