package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/temporalio/nexus-connector-slack/clients/go/slackapi"
	"github.com/temporalio/nexus-connector-slack/fakeslack"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/configui"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/settings"
	ct "github.com/temporalio/nexus-connector-slack/nexus-connector-shared/test/configuitest"
	"github.com/temporalio/nexus-connector-slack/slackconnector"
	nexuspb "go.temporal.io/api/nexus/v1"
	"go.temporal.io/api/operatorservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
)

const botTokenVar = "SLACK_BOT_TOKEN"

// connectorClientMakers are the client constructors of slack-go, which this repo's connector calls
// Slack with. configui makes its Slack client through slackconnector.Connect only.
var connectorClientMakers = []string{"github.com/slack-go/slack.New"}

// useFakeSlack sends the Slack check's calls to a fake Slack for the test.
func useFakeSlack(t *testing.T) *fakeslack.Server {
	fake := fakeslack.Start(t)
	old := slackOptions
	slackOptions = fake.Options()
	t.Cleanup(func() { slackOptions = old })
	return fake
}

// The page gets every variable in the settings list, in order, with what index.html reads, and
// the values set now, but never a secret's value.
func TestSettings_JSON(t *testing.T) {
	h := configui.NewServer(pageTitle, ct.BaseEnv(t, settings.Map{
		botTokenVar:        "xoxb-never_sent",
		"TEMPORAL_ADDRESS": "temporal.example:7233",
	}), programs)
	rec := ct.Get(t, h, "/api/settings")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotContains(t, rec.Body.String(), "never_sent")

	var page configui.Page
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Equal(t, pageTitle, page.Title)
	require.Len(t, page.Programs, 1)
	p := page.Programs[0]
	require.Equal(t, "outbound", p.ID)
	require.Equal(t, "go run ./cmd/outbound", p.Command)

	var names []string
	for _, s := range p.Sections {
		for _, v := range s.Variables {
			names = append(names, v.Name)
			require.NotEmpty(t, v.Help, v.Name)
		}
	}
	var want []string
	for _, v := range slackconnector.Settings.Variables() {
		want = append(want, v.Name)
	}
	require.Equal(t, want, names, "every variable in the settings list, in its order")
	require.Equal(t, map[string]string{
		"TEMPORAL_ADDRESS":     "temporal.example:7233",
		"TEMPORAL_CONFIG_FILE": filepath.Join(filepath.Dir(page.TemporalProfile.File), "none.toml"),
	}, page.Values)
	require.Equal(t, map[string]bool{botTokenVar: true, "TEMPORAL_API_KEY": false, "TEMPORAL_TLS_CLIENT_KEY_DATA": false, "TEMPORAL_CODEC_AUTH": false}, page.SecretsSet)

	// The JSON's field names are what index.html reads; it iterates testFields and families, so
	// they are lists even when empty.
	var raw struct {
		Programs []struct {
			TestFields []any `json:"testFields"`
			Sections   []struct {
				Families []any `json:"families"`
			} `json:"sections"`
		} `json:"programs"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &raw))
	require.NotNil(t, raw.Programs[0].TestFields, "testFields is [], not null")
	require.NotNil(t, raw.Programs[0].Sections[0].Families, "families is [], not null")
	var top map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &top))
	for _, key := range []string{"title", "programs", "values", "secretsSet"} {
		require.Contains(t, top, key)
	}
}

// The Settings check reports exactly what the Outbound Connector would at startup, and the Slack check is
// skipped until the settings are valid.
func TestTest_ReportsSettingsProblemsAsStartupDoes(t *testing.T) {
	programs := ct.WithTemporalTimeout(programs, time.Second)
	useFakeSlack(t)
	values := map[string]string{botTokenVar: "xoxp-user_s3cret", "TEMPORAL_ADDRESS": "127.0.0.1:1"}
	raw, resp := ct.PostTest(t, configui.NewServer(pageTitle, ct.BaseEnv(t, nil), programs), configui.TestRequest{Program: "outbound", Values: values})
	require.False(t, resp.OK)
	require.NotContains(t, raw, "s3cret")

	_, startupErr := slackconnector.Settings.Load(settings.Map(values))
	require.Error(t, startupErr)
	require.Equal(t, strings.Split(startupErr.Error(), "\n"), ct.CheckTitled(t, resp, "Settings").Problems)
	require.Contains(t, ct.CheckTitled(t, resp, "Temporal").Problems[0], "Failed to connect to Temporal at 127.0.0.1:1")
	require.Equal(t, "Fix the settings first.", ct.CheckTitled(t, resp, "Slack").Skipped)
}

// The Slack check calls auth.test with the page's token, reports the team and bot user, and
// passes when the token's scopes cover every operation. The token never comes back.
func TestTest_SlackPassesWithThePageToken(t *testing.T) {
	programs := ct.WithTemporalTimeout(programs, time.Second)
	fake := useFakeSlack(t)
	fake.SetScopes("chat:write,assistant:write")
	h := configui.NewServer(pageTitle, ct.BaseEnv(t, settings.Map{botTokenVar: "xoxb-kept_s3cret"}), programs)
	req := configui.TestRequest{Program: "outbound", Values: map[string]string{botTokenVar: "xoxb-typed_s3cret", "TEMPORAL_ADDRESS": "127.0.0.1:1"}}
	raw, resp := ct.PostTest(t, h, req)
	require.NotContains(t, raw, "s3cret")
	require.Equal(t, "xoxb-typed_s3cret", fake.CallsTo("auth.test")[0].Form.Get("token"), "auth.test used the page's token")
	c := ct.CheckTitled(t, resp, "Slack")
	require.Empty(t, c.Problems)
	require.Empty(t, c.Warnings)
	require.Equal(t, []string{
		"Connected to Slack: team Fake (" + fakeslack.TeamID + "), bot user bot (" + fakeslack.UserID + ").",
		"The token's scopes: chat:write,assistant:write.",
	}, c.Passed)

	// The token set where configui runs, kept by the page.
	req.KeepSecrets = map[string]bool{botTokenVar: true}
	raw, _ = ct.PostTest(t, h, req)
	require.NotContains(t, raw, "s3cret")
	require.Equal(t, "xoxb-kept_s3cret", fake.CallsTo("auth.test")[1].Form.Get("token"))
}

// Missing scopes are problems naming the operations that need them; assistant:write alone covers
// setThreadStatus but not the others.
func TestTest_SlackMissingScopes(t *testing.T) {
	programs := ct.WithTemporalTimeout(programs, time.Second)
	fake := useFakeSlack(t)
	h := configui.NewServer(pageTitle, ct.BaseEnv(t, nil), programs)
	req := configui.TestRequest{Program: "outbound", Values: map[string]string{botTokenVar: "xoxb-s3cret", "TEMPORAL_ADDRESS": "127.0.0.1:1"}}

	fake.SetScopes("channels:read")
	_, resp := ct.PostTest(t, h, req)
	require.Equal(t, []string{
		"The token lacks the chat:write scope, which startStream, appendStream, stopStream, postMessage, updateMessage, " +
			"deleteMessage need. Add it under OAuth & Permissions, Bot Token Scopes, then reinstall the app to the workspace.",
		"The token lacks the chat:write or assistant:write scope, which setThreadStatus needs. Add it under OAuth & " +
			"Permissions, Bot Token Scopes, then reinstall the app to the workspace.",
	}, ct.CheckTitled(t, resp, "Slack").Problems)

	fake.SetScopes("assistant:write, channels:read")
	_, resp = ct.PostTest(t, h, req)
	problems := ct.CheckTitled(t, resp, "Slack").Problems
	require.Len(t, problems, 1)
	require.Contains(t, problems[0], "lacks the chat:write scope, which startStream,")

	fake.SetScopes("")
	_, resp = ct.PostTest(t, h, req)
	c := ct.CheckTitled(t, resp, "Slack")
	require.Empty(t, c.Problems)
	require.Contains(t, c.Warnings[0], "Slack didn't report the token's scopes")
}

// A token Slack refuses is a problem saying what to fix, without the token.
func TestTest_SlackRefusesTheToken(t *testing.T) {
	programs := ct.WithTemporalTimeout(programs, time.Second)
	fake := useFakeSlack(t)
	fake.FailNext("auth.test", "invalid_auth")
	raw, resp := ct.PostTest(t, configui.NewServer(pageTitle, ct.BaseEnv(t, nil), programs), configui.TestRequest{
		Program: "outbound", Values: map[string]string{botTokenVar: "xoxb-s3cret", "TEMPORAL_ADDRESS": "127.0.0.1:1"},
	})
	require.False(t, resp.OK)
	require.NotContains(t, raw, "s3cret")
	require.Equal(t, []string{"Failed to connect to Slack: auth.test: invalid_auth. Slack refused SLACK_BOT_TOKEN: set it to the " +
		"app's current Bot User OAuth Token (xoxb-...), from OAuth & Permissions in the app's settings."},
		ct.CheckTitled(t, resp, "Slack").Problems)
}

// Every operation of SlackService has its scopes listed, so a new operation can't skip the check.
func TestOperationScopes_CoverEveryOperation(t *testing.T) {
	var ops []string
	v := reflect.ValueOf(slackapi.SlackService)
	for i := range v.NumField() {
		if ref, ok := v.Field(i).Interface().(interface{ Name() string }); ok {
			ops = append(ops, ref.Name())
		}
	}
	var listed []string
	for _, op := range operationScopes {
		listed = append(listed, op.operation)
	}
	require.ElementsMatch(t, ops, listed)
}

// Against a dev server: the namespace exists, and the Test reports a missing endpoint with the
// command to create it, then finds the endpoint once it exists.
func TestTest_Temporal(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a dev server")
	}
	cli, err := exec.LookPath("temporal")
	if err != nil {
		t.Skip("the temporal CLI is not on the PATH")
	}
	programs := ct.WithTemporalTimeout(programs, 10*time.Second)
	useFakeSlack(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	server, err := testsuite.StartDevServer(ctx, testsuite.DevServerOptions{
		ExistingPath: cli, ClientOptions: &client.Options{Namespace: "connectors"},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = server.Stop() })

	base := ct.BaseEnv(t, nil)
	h := configui.NewServer(pageTitle, base, programs)
	req := configui.TestRequest{Program: "outbound", Values: map[string]string{
		botTokenVar:            fakeslack.Token,
		"TEMPORAL_ADDRESS":     server.FrontendHostPort(),
		"TEMPORAL_CONFIG_FILE": base["TEMPORAL_CONFIG_FILE"], // as the page sends every variable it shows
	}}
	_, resp := ct.PostTest(t, h, req)
	temporal := ct.CheckTitled(t, resp, "Temporal")
	require.Equal(t, []string{"No Temporal profile file at " + base["TEMPORAL_CONFIG_FILE"] + ": only the TEMPORAL_* variables apply.",
		"Connected to Temporal at " + server.FrontendHostPort() + ".", `Namespace "connectors" exists.`}, temporal.Passed)
	require.Len(t, temporal.Problems, 1)
	require.Contains(t, temporal.Problems[0], `No Nexus endpoint targets namespace "connectors" and task queue "nexus-connector-slack"`)
	require.Contains(t, temporal.Problems[0], "temporal operator nexus endpoint create --name slack-endpoint --target-namespace connectors "+
		"--target-task-queue nexus-connector-slack --description-file ./endpoint-description.md")

	_, err = server.Client().OperatorService().CreateNexusEndpoint(ctx, &operatorservice.CreateNexusEndpointRequest{
		Spec: &nexuspb.EndpointSpec{
			Name: "slack-endpoint",
			Target: &nexuspb.EndpointTarget{Variant: &nexuspb.EndpointTarget_Worker_{Worker: &nexuspb.EndpointTarget_Worker{
				Namespace: "connectors", TaskQueue: slackconnector.TaskQueue,
			}}},
		},
	})
	require.NoError(t, err)
	_, resp = ct.PostTest(t, h, req)
	require.True(t, resp.OK, "%+v", resp.Checks)
	require.Contains(t, ct.CheckTitled(t, resp, "Temporal").Passed,
		`Nexus endpoint "slack-endpoint" targets namespace "connectors" and task queue "nexus-connector-slack".`)

	req.Values["TEMPORAL_NAMESPACE"] = "missing"
	_, resp = ct.PostTest(t, h, req)
	require.Contains(t, ct.CheckTitled(t, resp, "Temporal").Problems[0], `Namespace "missing" doesn't exist.`)
}

// The page's Slack check goes through slackconnector.Connect, not a client of the page's own.
func TestNoOwnClient(t *testing.T) {
	ct.RequireNoOwnClient(t, ".", connectorClientMakers...)
}

// TestDescribeSlackError_NonApplicationError covers the non-ApplicationError path in
// describeSlackError, reached when Connect fails with a network or non-Slack error.
func TestDescribeSlackError_NonApplicationError(t *testing.T) {
	err := errors.New("network error")
	require.Equal(t, "network error", describeSlackError(err))
}
