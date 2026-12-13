// Package sinklib is the only place PHI may leave the program. Typed fields, no `any`.
package sinklib

import (
	"fmt"
	"os"
	"strings"

	"goop/trusted/phi"
)

type Field struct{ k, v string }

func Str(k, v string) Field { return Field{k, v} }

// PHI concretizes against the log sink: policy decides real value vs default.
func PHI(k string, s phi.Sensitive[string]) Field { return Field{k, phi.Concretize(s, phi.SinkLog)} }

func Log(msg string, fs ...Field) {
	var b strings.Builder
	fmt.Fprintf(&b, "level=INFO msg=%q", msg)
	for _, f := range fs {
		fmt.Fprintf(&b, " %s=%q", f.k, f.v)
	}
	fmt.Fprintln(os.Stdout, b.String())
}

// Clinician writes to the clinician UI sink. It deliberately takes no io.Writer:
// the destination is owned by trusted code, so callers cannot redirect cleartext.
func Clinician(label string, s phi.Sensitive[string]) {
	fmt.Fprintf(os.Stdout, "%s: %s\n", label, phi.Concretize(s, phi.SinkClinicianUI))
}
