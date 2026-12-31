package sinklib

import (
	"errors"
	"strings"
	"testing"

	"github.com/cantwellnc/goop/trusted/phi"
)

type logRec struct {
	lines []string
	err   error
}

func (r *logRec) WriteLog(l string) error { r.lines = append(r.lines, l); return r.err }

func resetLog() { logDestination.Store(nil) }

func TestLogDefaultIsStdout(t *testing.T) {
	resetLog()
	out, _ := captureStdio(t, func() { Log("hello", Str("id", "7")) })
	if out != "level=INFO msg=\"hello\" id=\"7\"\n" {
		t.Errorf("stdout %q", out)
	}
}

// With a destination registered nothing, line or value, reaches stdout or stderr.
func TestLogUsesRegisteredDestination(t *testing.T) {
	resetLog()
	defer resetLog()
	r := &logRec{}
	if err := SetLogDestination(r); err != nil {
		t.Fatal(err)
	}
	admitted := phi.New("Jane Synthetic", "[withheld]", phi.AllowOnly(phi.SinkLog))
	denied := phi.New("Jane Synthetic", "[withheld]", phi.AllowOnly(phi.SinkClinicianUI))
	out, errOut := captureStdio(t, func() {
		Log("a", Str("id", "7"), PHI("name", admitted))
		Log("b", PHI("name", denied))
	})
	if out != "" || errOut != "" {
		t.Errorf("stdout %q stderr %q", out, errOut)
	}
	if len(r.lines) != 2 || r.lines[0] != `level=INFO msg="a" id="7" name="Jane Synthetic"` || r.lines[1] != `level=INFO msg="b" name="[withheld]"` {
		t.Errorf("destination got %q", r.lines)
	}
}

func TestLogDestinationOnceAndNotNil(t *testing.T) {
	resetLog()
	defer resetLog()
	a, b := &logRec{}, &logRec{}
	if err := SetLogDestination(a); err != nil {
		t.Fatal(err)
	}
	if err := SetLogDestination(b); !errors.Is(err, ErrLogDestinationAlreadySet) {
		t.Fatalf("second registration: %v", err)
	}
	Log("x")
	if len(a.lines) != 1 || len(b.lines) != 0 {
		t.Errorf("a=%v b=%v", a.lines, b.lines)
	}
	resetLog()
	if SetLogDestination(nil) == nil {
		t.Error("nil accepted")
	}
}

// A failing destination is reported by TryLog and silent in Log: the line is not
// printed anywhere else as a fallback.
func TestLogDestinationErrorDoesNotFallBackToStdout(t *testing.T) {
	resetLog()
	defer resetLog()
	boom := errors.New("boom")
	if err := SetLogDestination(&logRec{err: boom}); err != nil {
		t.Fatal(err)
	}
	var tryErr error
	out, errOut := captureStdio(t, func() {
		Log("x", Str("k", "v"))
		tryErr = TryLog("y")
	})
	if out != "" || errOut != "" || !errors.Is(tryErr, boom) {
		t.Errorf("stdout %q stderr %q err %v", out, errOut, tryErr)
	}
	if strings.Contains(out+errOut, "msg=") {
		t.Error("line leaked")
	}
}
