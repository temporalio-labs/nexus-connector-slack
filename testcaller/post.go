package testcaller

import (
	"context"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

// Post runs PostWorkflow on c, with a worker for it in this process, and returns the message's ts.
func Post(ctx context.Context, c client.Client, channel, text string) (string, error) {
	w := worker.New(c, TaskQueue, worker.Options{})
	w.RegisterWorkflow(PostWorkflow)
	if err := w.Start(); err != nil {
		return "", err
	}
	defer w.Stop()
	run, err := c.ExecuteWorkflow(ctx, client.StartWorkflowOptions{TaskQueue: TaskQueue}, PostWorkflow, channel, text)
	if err != nil {
		return "", err
	}
	var ts string
	err = run.Get(ctx, &ts)
	return ts, err
}
