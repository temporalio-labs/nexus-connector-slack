package main

// This file is what the setup page knows about this repo's connector: its programs and the checks
// particular to it. The variables themselves come from slackconnector.Settings. The rest of the
// page is the configui package in nexus-connector-shared.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/slack-go/slack"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/configui"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/settings"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/temporalclient"
	"github.com/temporalio/nexus-connector-slack/slackconnector"
	"go.temporal.io/sdk/temporal"
)

const pageTitle = "Slack connector setup"

var programs = []configui.Program{{
	Settings:                slackconnector.Settings,
	ClientOptions:           temporalclient.Options,
	TaskQueue:               func(settings.Env) string { return slackconnector.TaskQueue },
	EndpointName:            "slack-endpoint",
	EndpointDescriptionFile: "./endpoint-description.md",
	Check:                   checkSlack,
}}

// slackOptions are the slack-go options the Slack check uses; tests send it to fakeslack.
var slackOptions []slack.Option

// slackTimeout bounds the Slack check's auth.test call.
var slackTimeout = 10 * time.Second

// operationScopes are the bot token scopes each operation needs, as docs/setup.md and README.md
// list them: any one of an operation's scopes will do. An operation with none needs no scope
// (openView needs a fresh trigger_id instead).
var operationScopes = []struct {
	operation string
	scopes    []string
}{
	{"startStream", []string{"chat:write"}},
	{"appendStream", []string{"chat:write"}},
	{"stopStream", []string{"chat:write"}},
	{"postMessage", []string{"chat:write"}},
	{"updateMessage", []string{"chat:write"}},
	{"deleteMessage", []string{"chat:write"}},
	{"setThreadStatus", []string{"chat:write", "assistant:write"}},
	{"openView", nil},
}

// checkSlack calls auth.test with the token in env, as the Outbound Connector does at startup, and
// reports the team and bot user, then whether the token's scopes, which Slack returns in auth.test's
// X-OAuth-Scopes header, cover every operation.
func checkSlack(ctx context.Context, env settings.Env, _ map[string]string) configui.Check {
	c := configui.Check{Title: "Slack"}
	vals, err := slackconnector.Settings.Load(env)
	if err != nil {
		c.Skipped = "Fix the settings first."
		return c
	}
	ctx, cancel := context.WithTimeout(ctx, slackTimeout)
	defer cancel()
	_, auth, err := slackconnector.Connect(ctx, slackconnector.BotToken.From(vals), slackOptions...)
	if err != nil {
		c.Problems = append(c.Problems, "Failed to connect to Slack: "+describeSlackError(err))
		return c
	}
	c.Passed = append(c.Passed, fmt.Sprintf("Connected to Slack: team %s (%s), bot user %s (%s).", auth.Team, auth.TeamID, auth.User, auth.UserID))

	header := auth.Header.Get("X-OAuth-Scopes")
	if header == "" {
		c.Warnings = append(c.Warnings, "Slack didn't report the token's scopes, so they weren't checked. "+
			"The operations need chat:write: see OAuth & Permissions in the app's settings.")
		return c
	}
	granted := map[string]bool{}
	for s := range strings.SplitSeq(header, ",") {
		granted[strings.TrimSpace(s)] = true
	}
	c.Passed = append(c.Passed, "The token's scopes: "+header+".")
	c.Problems = append(c.Problems, missingScopes(granted)...)
	return c
}

// missingScopes are the problems for the operations whose scopes granted doesn't cover, one per
// set of scopes, naming the operations that need it.
func missingScopes(granted map[string]bool) []string {
	var keys []string               // each missing set of scopes, in operationScopes' order
	needed := map[string][]string{} // its operations
	for _, op := range operationScopes {
		if len(op.scopes) == 0 || slices.ContainsFunc(op.scopes, func(s string) bool { return granted[s] }) {
			continue
		}
		key := strings.Join(op.scopes, " or ")
		if _, ok := needed[key]; !ok {
			keys = append(keys, key)
		}
		needed[key] = append(needed[key], op.operation)
	}
	var problems []string
	for _, key := range keys {
		verb := "need"
		if len(needed[key]) == 1 {
			verb = "needs"
		}
		problems = append(problems, fmt.Sprintf("The token lacks the %s scope, which %s %s. Add it under OAuth & Permissions, "+
			"Bot Token Scopes, then reinstall the app to the workspace.", key, strings.Join(needed[key], ", "), verb))
	}
	return problems
}

// describeSlackError is err from auth.test, with what to do about a token Slack refuses.
func describeSlackError(err error) string {
	var ae *temporal.ApplicationError
	if !errors.As(err, &ae) {
		return err.Error()
	}
	msg := ae.Message()
	var slackErr string
	if ae.HasDetails() && ae.Details(&slackErr) == nil {
		switch slackErr {
		case "invalid_auth", "not_authed", "token_revoked", "token_expired", "account_inactive":
			msg += ". Slack refused SLACK_BOT_TOKEN: set it to the app's current Bot User OAuth Token (xoxb-...), " +
				"from OAuth & Permissions in the app's settings."
		default: // Slack's own message says enough
		}
	}
	return msg
}
