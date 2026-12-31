package sinklib

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/cantwellnc/goop/trusted/phi"
)

type rec struct{ got []string }

func (r *rec) Show(l, v string) error { r.got = append(r.got, l+"="+v); return nil }

func reset() { clinicianUI.Store(nil) }

func secret() phi.Sensitive[string] {
	return phi.New("Jane Synthetic", "[withheld]", phi.AllowOnly(phi.SinkClinicianUI))
}

// captureStdio runs f with os.Stdout and os.Stderr redirected and returns both.
func captureStdio(t *testing.T, f func()) (out, errOut string) {
	t.Helper()
	ro, wo, _ := os.Pipe()
	re, we, _ := os.Pipe()
	so, se := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = wo, we
	f()
	os.Stdout, os.Stderr = so, se
	wo.Close()
	we.Close()
	a, _ := io.ReadAll(ro)
	b, _ := io.ReadAll(re)
	return string(a), string(b)
}

func TestClinicianNeverWritesStdoutOrStderrWithValue(t *testing.T) {
	reset()
	unsetNoticeOn = sync.Once{}
	out, errOut := captureStdio(t, func() { Clinician("name", secret()) })
	if out != "" {
		t.Errorf("stdout got %q", out)
	}
	if strings.Contains(errOut, "Jane") || strings.Contains(errOut, "withheld") {
		t.Errorf("stderr leaked: %q", errOut)
	}
	if !errors.Is(TryClinician("name", secret()), ErrNoClinicianUI) {
		t.Error("TryClinician should report the drop")
	}
}

func TestClinicianDelivers(t *testing.T) {
	reset()
	r := &rec{}
	if err := SetClinicianUI(r); err != nil {
		t.Fatal(err)
	}
	out, _ := captureStdio(t, func() { Clinician("name", secret()) })
	if out != "" || len(r.got) != 1 || r.got[0] != "name=Jane Synthetic" {
		t.Errorf("out=%q got=%q", out, r.got)
	}
	// A policy that does not admit the clinician sink hands the destination the default.
	Clinician("x", phi.New("raw", "[withheld]", phi.AllowOnly(phi.SinkLog)))
	if r.got[1] != "x=[withheld]" {
		t.Errorf("got %q", r.got)
	}
}

func TestSetClinicianUIOnce(t *testing.T) {
	reset()
	a, b := &rec{}, &rec{}
	if err := SetClinicianUI(a); err != nil {
		t.Fatal(err)
	}
	if err := SetClinicianUI(b); !errors.Is(err, ErrClinicianUIAlreadySet) {
		t.Fatalf("second registration: %v", err)
	}
	Clinician("n", secret())
	if len(a.got) != 1 || len(b.got) != 0 {
		t.Errorf("a=%v b=%v", a.got, b.got)
	}
	reset()
	if err := SetClinicianUI(nil); err == nil {
		t.Error("nil accepted")
	}
}
