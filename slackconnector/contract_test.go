package slackconnector

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/temporalio/nexus-connector-slack/clients/go/slackapi"
	"go.temporal.io/sdk/temporal"
)

// violations decodes js into v and returns the contract's violations, as "path: reason".
func violations(t *testing.T, js string, v any) []string {
	t.Helper()
	err := json.Unmarshal([]byte(js), v)
	var ae *temporal.ApplicationError
	require.ErrorAs(t, err, &ae)
	require.Equal(t, "PayloadValidationError", ae.Type())
	var vs []slackapi.Violation
	require.NoError(t, ae.Details(&vs))
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.String())
	}
	slices.Sort(out)
	return out
}

// The generated types enforce the contract when a request is decoded, before any connector code
// runs.
func TestContract(t *testing.T) {
	assert.Equal(t, []string{"chanel: unknown field", "channel: required"},
		violations(t, `{"chanel": "C1"}`, &slackapi.PostMessageInput{}))
	assert.Equal(t, []string{"ts: required"},
		violations(t, `{"channel": "C1"}`, &slackapi.DeleteMessageInput{}))
	assert.Equal(t, []string{"channel: must have length >= 1, got 0"},
		violations(t, `{"channel": "", "ts": "1"}`, &slackapi.DeleteMessageInput{}))
	assert.Contains(t, violations(t, `{"channel": "C1", "ts": "1", "chunks": []}`, &slackapi.AppendStreamInput{})[0], "chunks")
	assert.Contains(t, violations(t, `{"channel": "C1", "ts": "1", "chunks": [{"type": "markdown_text", "text": "x"}]}`,
		&slackapi.AppendStreamInput{})[0], "chunks[0].type")
	assert.Contains(t, violations(t, `{"channel": "C1", "ts": "1", "chunks": [{"type": "taskUpdate", "id": "t", "title": "x", "status": "in_progress"}]}`,
		&slackapi.AppendStreamInput{})[0], "chunks[0].status")
	assert.Equal(t, []string{"view: required"},
		violations(t, `{"triggerId": "t"}`, &slackapi.OpenViewInput{}))

	// Blocks and views are open: any members pass.
	var in slackapi.PostMessageInput
	require.NoError(t, json.Unmarshal([]byte(`{"channel": "C1", "blocks": [{"type": "anything", "x": 1}]}`), &in))
	assert.JSONEq(t, `1`, string(in.Blocks[0].AdditionalProperties["x"]))
}
