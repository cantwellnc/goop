// Package sinklib is the only place PHI may leave the program. Typed fields, no `any`.
package sinklib

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"goop/trusted/phi"
)

type Field struct{ k, v string }

func Str(k, v string) Field { return Field{k, v} }

// PHI concretizes against the log sink: policy decides real value vs default.
func PHI(k string, s phi.Sensitive[string]) Field { return Field{k, phi.Concretize(s, phi.SinkLog)} }

// LogDestination is where Log lines go once a service registers one. A line can carry
// cleartext PHI that a field's policy admits to SinkLog, so an implementation is trusted
// code: it must not forward the line anywhere the policy did not mean (another
// system's index, an analytics pipeline), and is installed once at startup.
type LogDestination interface {
	WriteLog(line string) error
}

var logDestination atomic.Pointer[LogDestination]

// ErrLogDestinationAlreadySet is returned when a second log destination is registered.
var ErrLogDestinationAlreadySet = errors.New("sinklib: log destination already registered")

// SetLogDestination chooses the process-wide destination of Log. The first call wins;
// later calls fail, so code that runs after startup cannot redirect log lines.
// phicheck restricts it to start-up code (cmd/ or services/), like SetClinicianUI.
func SetLogDestination(d LogDestination) error {
	if d == nil {
		return errors.New("sinklib: nil log destination")
	}
	if !logDestination.CompareAndSwap(nil, &d) {
		return ErrLogDestinationAlreadySet
	}
	return nil
}

// Log writes one line: the message and its fields, with each PHI field concretized for
// SinkLog (its policy decides between the value and the default). The line goes to the
// registered LogDestination, or to stdout when none is registered. Unlike Clinician,
// stdout is the right default here: it is the log stream and the policy has already
// decided what may appear in it. A destination's error is dropped, because nothing
// that could repeat the line may be written in its place; use TryLog to see it.
func Log(msg string, fs ...Field) { _ = TryLog(msg, fs...) }

// TryLog is Log that returns the destination's error. Writing to stdout never fails here.
func TryLog(msg string, fs ...Field) error {
	var b strings.Builder
	fmt.Fprintf(&b, "level=INFO msg=%q", msg)
	for _, f := range fs {
		fmt.Fprintf(&b, " %s=%q", f.k, f.v)
	}
	if d := logDestination.Load(); d != nil {
		return (*d).WriteLog(b.String())
	}
	fmt.Fprintln(os.Stdout, b.String())
	return nil
}

// ClinicianUI is where clinician-visible PHI goes. An implementation receives cleartext,
// so it is trusted code: it lives under trusted/ (or the service's reviewed main package)
// and is installed once, at startup, with SetClinicianUI. It must not log, store or
// forward the value except to the clinician's screen.
type ClinicianUI interface {
	Show(label, value string) error
}

var (
	clinicianUI   atomic.Pointer[ClinicianUI]
	unsetNoticeOn sync.Once
)

// ErrClinicianUIAlreadySet is returned when a second destination is registered.
var ErrClinicianUIAlreadySet = errors.New("sinklib: clinician UI already registered")

// ErrNoClinicianUI is returned by TryClinician when no destination was registered.
var ErrNoClinicianUI = errors.New("sinklib: no clinician UI registered; value dropped")

// SetClinicianUI chooses the process-wide clinician destination. The first call wins;
// later calls fail, so code that runs after startup cannot redirect cleartext.
// RESTRICTED: phicheck must report any call outside the module's main package and
// trusted packages (the entry is in docs/11-http-sinks.md). Until the checker has
// that entry, this is a review rule, not an enforced one.
func SetClinicianUI(ui ClinicianUI) error {
	if ui == nil {
		return errors.New("sinklib: nil clinician UI")
	}
	if !clinicianUI.CompareAndSwap(nil, &ui) {
		return ErrClinicianUIAlreadySet
	}
	return nil
}

// Clinician sends label and the (policy-concretized) value to the registered
// ClinicianUI. It deliberately takes no io.Writer. With no destination registered the
// value is dropped (never printed anywhere) and a fixed notice, with no value in it, goes
// to stderr once. Use TryClinician to learn about drops and delivery errors.
func Clinician(label string, s phi.Sensitive[string]) {
	if err := TryClinician(label, s); errors.Is(err, ErrNoClinicianUI) {
		unsetNoticeOn.Do(func() {
			fmt.Fprintln(os.Stderr, "sinklib: no clinician UI registered; clinician output is being dropped")
		})
	}
}

// TryClinician is Clinician that reports ErrNoClinicianUI or the destination's error.
// The error returned by the destination is passed through; destinations must not put values in it.
func TryClinician(label string, s phi.Sensitive[string]) error {
	ui := clinicianUI.Load()
	if ui == nil {
		return ErrNoClinicianUI
	}
	return (*ui).Show(label, phi.Concretize(s, phi.SinkClinicianUI))
}
