package main

import (
	"fmt"
	"os"

	"github.com/cantwellnc/goop/fixtures/good"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// stdoutUI is for this demo only: a terminal is the "clinician screen" here. A service
// must never register stdout, which is its log stream.
type stdoutUI struct{}

func (stdoutUI) Show(label, value string) error {
	_, err := fmt.Fprintf(os.Stdout, "%s: %s\n", label, value)
	return err
}

func main() {
	if err := sinklib.SetClinicianUI(stdoutUI{}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	good.Run()
}
