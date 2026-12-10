package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slack-go/slack"
	"github.com/stretchr/testify/require"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/settings"
	"github.com/temporalio/nexus-connector-slack/slackconnector"
	"go.temporal.io/sdk/client"
)

// headings are the problem headings in startup's error: the lines not indented under one.
func headings(err error) []string {
	var out []string
	for _, line := range strings.Split(err.Error(), "\n")[1:] {
		if !strings.HasPrefix(line, " ") {
			out = append(out, line)
		}
	}
	return out
}

// TestCheckAll_ReportsEveryProblem verifies that checkAll collects every problem rather than
// stopping at the first: an invalid token, or a token Slack refuses, together with a Temporal
// connection failure, are all reported in one run rather than the second being hidden by the first.
func TestCheckAll_ReportsEveryProblem(t *testing.T) {
	fakeDial := func(client.Options) (client.Client, error) {
		return nil, errors.New("connection refused")
	}

	for name, tc := range map[string]struct{ token, wantHeading, want string }{
		"missing": {"", "Invalid Outbound Connector configuration:",
			"SLACK_BOT_TOKEN must be set to the Slack app's bot token (xoxb-...)"},
		"not a bot": {"xoxp-user-s3cret", "Invalid Outbound Connector configuration:",
			"SLACK_BOT_TOKEN must be the Slack app's bot token, which starts with xoxb-"},
		"refused by Slack": {"xoxb-s3cret", "Failed to connect to Slack:", "auth.test: invalid_auth"},
	} {
		t.Run(name, func(t *testing.T) {
			env := settings.Map{"TEMPORAL_CONFIG_FILE": filepath.Join(t.TempDir(), "none.toml")}
			if tc.token != "" {
				env["SLACK_BOT_TOKEN"] = tc.token
			}
			connect := func(_ context.Context, token string) (*slackconnector.Activities, *slack.AuthTestResponse, error) {
				require.True(t, strings.HasPrefix(token, "xoxb-"), "connect called with an invalid token")
				return nil, nil, errors.New("auth.test: invalid_auth")
			}
			s, _, _, _, _ := checkAll(env, fakeDial, connect)
			err := s.Problems()
			require.Error(t, err)
			require.True(t, strings.HasPrefix(err.Error(), "The Outbound Connector can't start:\n"), err.Error())
			require.Contains(t, err.Error(), tc.wantHeading+"\n  - "+tc.want, "the token's problem must appear")
			require.Equal(t, []string{tc.wantHeading, "Failed to connect to Temporal:"}, headings(err),
				"want exactly two problems: the token's and the Temporal connection failure")
			require.NotContains(t, err.Error(), "s3cret", "the token's value is never shown")
		})
	}
}

// The startup report shows the token only as set, the team and bot user auth.test returned, the
// Temporal section, and what the Outbound Connector will do.
func TestStartupReport(t *testing.T) {
	env := settings.Map{"SLACK_BOT_TOKEN": "xoxb-s3cret", "TEMPORAL_CONFIG_FILE": filepath.Join(t.TempDir(), "none.toml")}
	auth := &slack.AuthTestResponse{Team: "Acme", TeamID: "T1", User: "helper", UserID: "U1"}
	got := startupReport(env, auth, client.Options{Namespace: "connectors"})
	require.NotContains(t, got, "s3cret")
	for _, want := range []string{
		"Outbound Connector configuration (values marked \"default\" come from variables that aren't set):",
		"  Slack\n",
		"SLACK_BOT_TOKEN  (set)",
		"team             Acme (T1)",
		"bot user         helper (U1)",
		"  Temporal\n",
		"namespace        connectors (default)",
		"address          localhost:7233 (default)",
		"payload codec    ",
		"What the Outbound Connector will do:",
		`Take Nexus requests on the task queue "nexus-connector-slack"`,
		"one attempt of up to 30s: nothing is retried.",
		"Send streams to the team T1 unless the caller sets recipientTeamId.",
	} {
		require.Contains(t, got, want)
	}
}

// An invalid LOG_LEVEL or LOG_FORMAT is reported with the other configuration problems.
func TestCheckAll_ReportsInvalidLogging(t *testing.T) {
	env := settings.Map{
		"TEMPORAL_CONFIG_FILE": filepath.Join(t.TempDir(), "none.toml"),
		"SLACK_BOT_TOKEN":      "xoxb-s3cret",
		"LOG_LEVEL":            "verbose",
		"LOG_FORMAT":           "yaml",
	}
	dial := func(client.Options) (client.Client, error) { return nil, errors.New("connection refused") }
	connect := func(context.Context, string) (*slackconnector.Activities, *slack.AuthTestResponse, error) {
		require.Fail(t, "connected with an invalid configuration")
		return nil, nil, nil
	}
	s, _, _, _, _ := checkAll(env, dial, connect)
	require.ErrorContains(t, s.Problems(), "Invalid Outbound Connector configuration:\n"+
		`  - LOG_LEVEL must be debug, info, warn or error, not "verbose"`+"\n"+
		`  - LOG_FORMAT must be text or json, not "yaml"`)
}

// The startup report shows LOG_LEVEL and LOG_FORMAT.
func TestStartupReport_Logging(t *testing.T) {
	env := settings.Map{"LOG_LEVEL": "warn", "LOG_FORMAT": "json", "TEMPORAL_CONFIG_FILE": filepath.Join(t.TempDir(), "none.toml")}
	got := startupReport(env, &slack.AuthTestResponse{}, client.Options{Namespace: "connectors"})
	require.Contains(t, got, "  Logging\n")
	require.Contains(t, got, "LOG_LEVEL        warn\n")
	require.Contains(t, got, "LOG_FORMAT       json")
	got = startupReport(settings.Map{}, &slack.AuthTestResponse{}, client.Options{Namespace: "connectors"})
	require.Contains(t, got, "LOG_LEVEL        info (default)")
}
