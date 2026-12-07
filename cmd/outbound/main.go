// Command outbound runs the Outbound Connector: the SlackService Nexus service and the activities
// its operations start, each making one Slack Web API call.
//
// It reads the bot token from SLACK_BOT_TOKEN and checks it with auth.test, connects to Temporal,
// waits for the payload codec to work if one is set, then starts the worker. If anything fails, it
// reports every problem before exiting, so one run shows them all rather than only the first.
//
// It connects with the standard Temporal client configuration: the TEMPORAL_* environment
// variables and the profile file the temporal CLI uses. The namespace defaults to connectors.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/slack-go/slack"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/report"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/settings"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/startup"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/temporalclient"
	"github.com/temporalio/nexus-connector-slack/slackconnector"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	env := settings.OS()
	s, activities, auth, opts, c := checkAll(env, client.Dial, func(ctx context.Context, token string) (*slackconnector.Activities, *slack.AuthTestResponse, error) {
		return slackconnector.Connect(ctx, token)
	})
	if err := s.Problems(); err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	log.Print(startupReport(env, auth, opts))
	if err := s.Ready(ctx); err != nil {
		if errors.Is(err, startup.ErrStopped) {
			log.Print("Stopped while starting")
			return
		}
		log.Fatal(err)
	}

	w := worker.New(c, slackconnector.TaskQueue, worker.Options{})
	slackconnector.Register(w, activities)

	log.Printf("Starting worker on namespace %q, task queue %q", opts.Namespace, slackconnector.TaskQueue)
	if err := w.Run(worker.InterruptCh()); err != nil {
		log.Fatalf("Worker exited with error: %v", err)
	}
}

// checkAll checks the Outbound Connector's configuration in env (slackconnector.Settings), the
// token with auth.test, and the connection to Temporal, collecting every problem in s rather than
// stopping at the first. It is separated from main so its environment and its dial and connect
// dependencies can be injected in tests.
//
// The Slack check is skipped only when the token is invalid; the Temporal check runs regardless.
func checkAll(
	env settings.Env,
	dial func(client.Options) (client.Client, error),
	connect func(context.Context, string) (*slackconnector.Activities, *slack.AuthTestResponse, error),
) (s *startup.Startup, a *slackconnector.Activities, auth *slack.AuthTestResponse, opts client.Options, c client.Client) {
	s = startup.New("Outbound Connector", env)
	s.Dial = dial
	vals, err := slackconnector.Settings.Load(env)
	s.Config(err)
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		a, auth, err = connect(ctx, slackconnector.BotToken.From(vals))
		cancel()
		s.Add("Failed to connect to Slack", err)
	}
	opts, c = s.Temporal()
	return s, a, auth, opts, c
}

// startupReport is the configuration and what the Outbound Connector will do with it, for the log
// when it starts. env is what it was read from; auth is auth.test's answer for the token; temporal
// is the client options it connects to Temporal with. The token is shown only as set.
func startupReport(env settings.Env, auth *slack.AuthTestResponse, temporal client.Options) string {
	sections := []report.Section{
		{Title: "Slack", Settings: []report.Setting{
			{Name: slackconnector.BotToken.Name, Value: "(set)"},
			{Name: "team", Value: fmt.Sprintf("%s (%s)", auth.Team, auth.TeamID)},
			{Name: "bot user", Value: fmt.Sprintf("%s (%s)", auth.User, auth.UserID)},
		}},
		temporalclient.Section(env, temporal),
	}
	behavior := []string{
		"Serve the SlackService Nexus service: each operation runs as a standalone activity that makes one Slack Web API call as the bot user.",
		fmt.Sprintf("Take Nexus requests on the task queue %q: point the Nexus endpoint at it.", slackconnector.TaskQueue),
		fmt.Sprintf("Give each Slack call one attempt of up to %s: nothing is retried.", slackconnector.AttemptTimeout),
		fmt.Sprintf("Send streams to the team %s unless the caller sets recipientTeamId.", auth.TeamID),
	}
	return report.Format("Outbound Connector", sections, behavior)
}
