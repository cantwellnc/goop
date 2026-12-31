package grant

import (
	"slices"
	"testing"

	"github.com/cantwellnc/goop/trusted/phi"
)

func TestTable(t *testing.T) {
	for g := range table {
		if !g.Valid() || g.String() == "invalid" {
			t.Errorf("grant %d: not valid", g)
		}
		for _, s := range g.Sinks() {
			if s == phi.SinkLog || s == phi.SinkAnalytics {
				t.Errorf("grant %s admits %s: no reviewed grant may", g, s)
			}
		}
		pol := g.Policy()
		for _, s := range []phi.Sink{phi.SinkLog, phi.SinkAnalytics, phi.SinkClinicianUI, phi.SinkDatabase, phi.SinkAPIResponse} {
			if pol(s) != slices.Contains(g.Sinks(), s) {
				t.Errorf("grant %s: Policy and Sinks disagree on %s", g, s)
			}
		}
	}
}

func TestInvalidAdmitsNothing(t *testing.T) {
	for _, g := range []Grant{0, Served + 1, 255} {
		if g.Valid() || g.Sinks() != nil || g.Policy()(phi.SinkClinicianUI) {
			t.Errorf("grant %d should be invalid and admit nothing", g)
		}
	}
}

func TestSinksIsACopy(t *testing.T) {
	s := Stored.Sinks()
	s[0] = phi.SinkLog
	if Stored.Policy()(phi.SinkLog) {
		t.Error("editing the result of Sinks widened the grant")
	}
}
