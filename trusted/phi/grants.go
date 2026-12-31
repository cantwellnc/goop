package phi

import "slices"

// The reviewed grants: named sink sets that PHI is sealed under. They live here, not
// in ingest/grant, so that DecodeJSON's `phi` tags can name them (ingest/grant imports
// this package, so this package cannot import it). ingest/grant gives them Go names.
//
// A grant that must admit another sink is a new entry here, with its reason, and a
// CODEOWNERS review. Do not widen an existing grant: values already stored under it
// were written on the understanding of its current meaning. No grant admits the log or
// analytics sinks.
var grantTable = []struct {
	name  string
	sinks []Sink
}{
	// Shown to the care team on screen, nowhere else.
	{"clinician-only", []Sink{SinkClinicianUI}},
	// Shown to clinicians and written to the service's own database.
	{"stored", []Sink{SinkClinicianUI, SinkDatabase}},
	// Stored, plus HTTP API responses to the service's authenticated callers.
	{"served", []Sink{SinkClinicianUI, SinkDatabase, SinkAPIResponse}},
}

// GrantSinks returns a copy of the sinks the named grant admits, and whether the name
// is a reviewed grant. Knowing a grant's sinks mints nothing.
func GrantSinks(name string) ([]Sink, bool) {
	for _, g := range grantTable {
		if g.name == name {
			return slices.Clone(g.sinks), true
		}
	}
	return nil, false
}

// GrantNames lists the reviewed grants, in the order above. phicheck uses it to check
// `phi` struct tags.
func GrantNames() []string {
	names := make([]string, len(grantTable))
	for i, g := range grantTable {
		names[i] = g.name
	}
	return names
}
