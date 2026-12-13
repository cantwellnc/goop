package triage

import (
	"errors"
	"testing"

	workflow "goop/agent/triage"
	"goop/ingest/fake"

	"go.temporal.io/sdk/testsuite"
)

// memStore holds raw rows and wraps PHI on read, as an ingestion adapter would.
type memStore map[string]row

type row struct {
	name      string
	potassium float64
}

func (m memStore) Patient(ref string) (Patient, error) {
	r, ok := m[ref]
	if !ok {
		return Patient{}, errors.New("unknown patient ref")
	}
	return Patient{Name: fake.Name(r.name), Ward: "4W", Potassium: r.potassium}, nil
}

func TestTriageWorkflow(t *testing.T) {
	a := &Activities{Store: memStore{
		"p-high": {"Jane Doe", 6.4},
		"p-ok":   {"John Roe", 4.1},
	}}
	for ref, want := range map[string]workflow.Outcome{
		"p-high":    workflow.Escalated,
		"p-ok":      workflow.Done,
		"p-unknown": workflow.Escalated, // lab fetch fails after retries
	} {
		t.Run(ref, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.RegisterActivity(a)
			env.ExecuteWorkflow(workflow.Workflow, ref)
			if err := env.GetWorkflowError(); err != nil {
				t.Fatal(err)
			}
			var got workflow.Outcome
			if err := env.GetWorkflowResult(&got); err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Fatalf("got %s, want %s", got, want)
			}
		})
	}
}
