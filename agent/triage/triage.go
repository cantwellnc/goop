// Package triage is UNTRUSTED agent-written code: a Temporal workflow.
//
// It never holds PHI. It passes a patient reference, and activities resolve it,
// so names never enter Temporal history.
package triage

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// Activity names, implemented in goop/activities/triage.
const (
	FetchPotassium = "FetchPotassium"
	Escalate       = "Escalate"
	LogNormal      = "LogNormal"
	LogUnavailable = "LogUnavailable"
)

type Outcome string

const (
	Done      Outcome = "done"
	Escalated Outcome = "escalated"
)

const criticalPotassium = 6.0

func Workflow(ctx workflow.Context, patientRef string) (Outcome, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{InitialInterval: time.Second, MaximumAttempts: 3},
	})

	var potassium float64
	if err := workflow.ExecuteActivity(ctx, FetchPotassium, patientRef).Get(ctx, &potassium); err != nil {
		return Escalated, workflow.ExecuteActivity(ctx, LogUnavailable, patientRef).Get(ctx, nil)
	}
	if potassium >= criticalPotassium {
		return Escalated, workflow.ExecuteActivity(ctx, Escalate, patientRef).Get(ctx, nil)
	}
	return Done, workflow.ExecuteActivity(ctx, LogNormal, patientRef).Get(ctx, nil)
}
