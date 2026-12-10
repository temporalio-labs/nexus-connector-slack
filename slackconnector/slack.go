// Package slackconnector is the Slack connector: the SlackService Nexus service, whose operations
// each start one standalone activity that makes one Slack Web API call with the bot token. There
// is no handler workflow: an operation completes when its activity does.
package slackconnector

import (
	"context"
	"time"

	"github.com/nexus-rpc/sdk-go/nexus"
	"github.com/slack-go/slack"
	"github.com/temporalio/nexus-connector-slack/clients/go/slackapi"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/temporalnexus"
	"go.temporal.io/sdk/worker"
)

// TaskQueue is the Outbound Connector's task queue. The Nexus endpoint targets it.
const TaskQueue = "nexus-connector-slack"

// AttemptTimeout bounds the one attempt each activity gets, as in the agent harness.
const AttemptTimeout = 30 * time.Second

// Activities are the standalone activities the operations start, one per Slack call. They share
// one slack-go client.
type Activities struct {
	client *slack.Client
	teamID string // the bot's team, from auth.test: startStream's default recipientTeamId
}

// Connect makes a slack-go client for token and checks the token with auth.test, which also gives
// the bot's team ID. opts are slack-go's options; tests use slack.OptionAPIURL to reach a fake
// Slack.
func Connect(ctx context.Context, token string, opts ...slack.Option) (*Activities, *slack.AuthTestResponse, error) {
	c := slack.New(token, opts...)
	auth, err := c.AuthTestContext(ctx)
	if err != nil {
		return nil, nil, slackError("auth.test", err)
	}
	return &Activities{client: c, teamID: auth.TeamID}, auth, nil
}

// activityOptions are the options for the activity behind the Nexus request requestID. The ID
// comes from the request ID, so a retried start of the same operation reaches the same activity.
// One attempt of up to 30 seconds, as the agent harness runs its Slack calls.
func activityOptions(requestID string) client.StartActivityOptions {
	return client.StartActivityOptions{
		ID:                  "slack-" + requestID,
		StartToCloseTimeout: AttemptTimeout,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 1},
	}
}

// operation is a Nexus operation that starts activity with the operation's input.
func operation[I, O any](ref nexus.OperationReference[I, O], activity func(context.Context, I) (O, error)) nexus.Operation[I, O] {
	return temporalnexus.MustNewTemporalOperation(temporalnexus.TemporalOperationOptions[I, O]{
		Name: ref.Name(),
		Start: func(ctx context.Context, nc temporalnexus.NexusClient, in I, opts temporalnexus.StartTemporalOperationOptions) (temporalnexus.TemporalOperationResult[O], error) {
			return temporalnexus.StartActivity(ctx, nc, activityOptions(opts.RequestID), activity, in)
		},
	})
}

// Register registers the SlackService Nexus service and the activities its operations start on w.
func Register(w worker.Registry, a *Activities) {
	s := slackapi.SlackService
	svc := nexus.NewService(s.ServiceName)
	svc.MustRegister(
		operation(s.StartStream, a.StartStream),
		operation(s.AppendStream, a.AppendStream),
		operation(s.StopStream, a.StopStream),
		operation(s.PostMessage, a.PostMessage),
		operation(s.UpdateMessage, a.UpdateMessage),
		operation(s.DeleteMessage, a.DeleteMessage),
		operation(s.SetThreadStatus, a.SetThreadStatus),
		operation(s.OpenView, a.OpenView),
	)
	w.RegisterNexusService(svc)
	w.RegisterActivity(a)
}
