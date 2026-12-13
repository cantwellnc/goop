// Fixture: mistakes an agent could make in a Temporal workflow.
package temporalbad

import (
	"goop/trusted/phi"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/workflow"
)

func Workflow(ctx workflow.Context, name phi.Sensitive[string]) error {
	workflow.GetLogger(ctx).Info("start", "name", name)             // PHI001
	err := workflow.ExecuteActivity(ctx, "Page", name).Get(ctx, nil) // PHI001: PHI into history
	go func() {}()                                                   // SUB002
	_ = activity.GetInfo                                             // SUB004: activity is not for workflows
	return err
}
