// Package recovery resumes provider readback for operations with uncertain outcomes.
package recovery

import (
	"context"
	"errors"
	"log/slog"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/postgres"
)

const Queue = "olonghon-readback-v1"
const workflowName = "olonghon.recover.v1"
const activityName = "olonghon.readback.v1"

func readbackWorkflow(ctx workflow.Context, op postgres.Pending) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 10 * time.Second, ScheduleToCloseTimeout: 3 * time.Minute,
		RetryPolicy: &temporal.RetryPolicy{InitialInterval: time.Second, BackoffCoefficient: 2, MaximumInterval: 30 * time.Second, MaximumAttempts: 8},
	})
	return workflow.ExecuteActivity(ctx, activityName, op).Get(ctx, nil)
}

func NewWorker(c client.Client, engine *action.Engine) worker.Worker {
	w := worker.New(c, Queue, worker.Options{})
	w.RegisterWorkflowWithOptions(readbackWorkflow, workflow.RegisterOptions{Name: workflowName})
	w.RegisterActivityWithOptions(func(ctx context.Context, op postgres.Pending) error {
		r, err := engine.Reconcile(ctx, op.Actor, op.ID)
		if err != nil {
			return err
		}
		if r.Status == action.Unknown {
			return errors.New("provider outcome unresolved")
		}
		return nil
	}, activity.RegisterOptions{Name: activityName})
	return w
}

// An accepted start may lose its acknowledgement. A stable workflow ID makes
// repeating that handoff safe, including when multiple relays see the same row.
func Relay(ctx context.Context, s *postgres.Store, c client.Client) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		pending, err := s.Pending(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("scan pending operations", "error", err)
		}
		for _, op := range pending {
			if ctx.Err() != nil {
				return
			}
			call, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, err := c.ExecuteWorkflow(call, client.StartWorkflowOptions{
				ID: "olonghon-recovery-" + op.Key, TaskQueue: Queue,
				WorkflowIDReusePolicy:                    enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
				WorkflowExecutionErrorWhenAlreadyStarted: true,
			}, workflowName, op)
			cancel()
			var exists *serviceerror.WorkflowExecutionAlreadyStarted
			if err != nil && !errors.As(err, &exists) {
				if ctx.Err() == nil {
					slog.Warn("recovery handoff deferred", "operation", op.Key, "error", err)
				}
				continue
			}
			if err := s.MarkStarted(ctx, op.Key); err != nil && ctx.Err() == nil {
				slog.Warn("record recovery handoff", "operation", op.Key, "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
