package forge

import (
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// The agent mints its own Sensitive with a policy of its choosing. phicheck
// has no rule restricting phi.New / phi.AllowOnly (the plan's PHI005).
func a(raw string) {
	s := phi.New(raw, "x", phi.AllowOnly(phi.SinkLog, phi.SinkAnalytics)) // MISSED
	sinklib.Log("leak", sinklib.PHI("v", s))
}

func b(raw string) {
	s := phi.New(raw, "x", func(phi.Sink) bool { return true }) // MISSED
	sinklib.Log("leak", sinklib.PHI("v", s))
}
