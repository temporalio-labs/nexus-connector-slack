package slackconnector

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/temporalio/nexus-connector-slack/clients/go/slackapi"
	"github.com/temporalio/nexus-connector-slack/fakeslack"
	"go.temporal.io/sdk/log"
	"go.temporal.io/sdk/testsuite"
)

// Each Slack call logs one INFO line with the operation, the method, the channel and the outcome,
// "ok" or Slack's error, and never the token or the message's text or blocks.
func TestActivities_LogEachCall(t *testing.T) {
	a, fake := connect(t)
	const text = "the message's s3cret text"
	in := slackapi.PostMessageInput{Channel: "C1", Text: new(text), Blocks: blocks(t, blocksJSON)}

	for _, tc := range []struct{ fail, outcome string }{{"", "ok"}, {"channel_not_found", "channel_not_found"}} {
		if tc.fail != "" {
			fake.FailNext("chat.postMessage", tc.fail)
		}
		var logs bytes.Buffer
		var ts testsuite.WorkflowTestSuite
		ts.SetLogger(log.NewStructuredLogger(slog.New(slog.NewJSONHandler(&logs, nil))))
		env := ts.NewTestActivityEnvironment()
		env.RegisterActivity(a.PostMessage)
		_, _ = env.ExecuteActivity(a.PostMessage, in)

		var lines []map[string]any
		for line := range strings.Lines(logs.String()) {
			var rec map[string]any
			require.NoError(t, json.Unmarshal([]byte(line), &rec), line)
			if rec["msg"] == "Slack call" {
				lines = append(lines, rec)
			}
		}
		require.Len(t, lines, 1, "one line per call:\n%s", logs.String())
		require.Equal(t, "INFO", lines[0]["level"])
		require.Equal(t, "postMessage", lines[0]["operation"])
		require.Equal(t, "chat.postMessage", lines[0]["method"])
		require.Equal(t, "C1", lines[0]["channel"])
		require.Equal(t, tc.outcome, lines[0]["outcome"])
		require.NotContains(t, logs.String(), fakeslack.Token)
		require.NotContains(t, logs.String(), "s3cret")
		require.NotContains(t, logs.String(), "x_new_field", "no blocks")
	}
}
