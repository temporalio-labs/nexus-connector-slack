package slackconnector

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/temporalio/nexus-connector-slack/clients/go/slackapi"
	"github.com/temporalio/nexus-connector-slack/fakeslack"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

// connect returns Activities on a fake Slack, after the auth.test Connect makes.
func connect(t *testing.T) (*Activities, *fakeslack.Server) {
	t.Helper()
	fake := fakeslack.Start(t)
	a, _, err := Connect(context.Background(), fakeslack.Token, fake.Options()...)
	require.NoError(t, err)
	return a, fake
}

// run runs activity with in in the SDK's activity test environment, so the input and output go
// through the generated types' JSON encoding, as they do on a worker.
func run[I, O any](t *testing.T, activity func(context.Context, I) (O, error), in I) (O, error) {
	t.Helper()
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestActivityEnvironment()
	env.RegisterActivity(activity)
	var out O
	val, err := env.ExecuteActivity(activity, in)
	if err != nil {
		return out, err
	}
	require.NoError(t, val.Get(&out))
	return out, nil
}

// only returns the one call the fake got for method.
func only(t *testing.T, fake *fakeslack.Server, method string) fakeslack.Call {
	t.Helper()
	calls := fake.CallsTo(method)
	require.Len(t, calls, 1, method)
	return calls[0]
}

func appErr(t *testing.T, err error) *temporal.ApplicationError {
	t.Helper()
	var ae *temporal.ApplicationError
	require.ErrorAs(t, err, &ae)
	return ae
}

// blocks decodes Block Kit JSON into contract blocks.
func blocks(t *testing.T, js string) []slackapi.Block {
	t.Helper()
	var out []slackapi.Block
	require.NoError(t, json.Unmarshal([]byte(js), &out))
	return out
}

// A section with a field slack-go's SectionBlock doesn't have, and a block type slack-go doesn't
// know: both must reach Slack as the caller wrote them.
const blocksJSON = `[
  {"type": "section", "block_id": "b1", "text": {"type": "mrkdwn", "text": "*hi*"}, "x_new_field": {"a": [1, 2]}},
  {"type": "x_future_block", "anything": true}
]`

const chunksWire = `[{"type":"markdown_text","text":"Hello "},` +
	`{"type":"task_update","id":"t1","title":"Search","status":"in_progress","details":"q=cats","output":"3 results"},` +
	`{"type":"task_update","id":"t2","title":"Fetch","status":"complete"},` +
	`{"type":"task_update","id":"t3","title":"Write","status":"error"}]`

func chunks() []slackapi.StreamChunk {
	return []slackapi.StreamChunk{
		{Type: slackapi.StreamChunkTypeMarkdownText, Text: new("Hello ")},
		{Type: slackapi.StreamChunkTypeTaskUpdate, ID: new("t1"), Title: new("Search"),
			Status: new(slackapi.StreamChunkStatusInProgress), Details: new("q=cats"), Output: new("3 results")},
		{Type: slackapi.StreamChunkTypeTaskUpdate, ID: new("t2"), Title: new("Fetch"), Status: new(slackapi.StreamChunkStatusComplete)},
		{Type: slackapi.StreamChunkTypeTaskUpdate, ID: new("t3"), Title: new("Write"), Status: new(slackapi.StreamChunkStatusError)},
	}
}

func TestConnect_LearnsTheTeam(t *testing.T) {
	fake := fakeslack.Start(t)
	a, auth, err := Connect(context.Background(), fakeslack.Token, fake.Options()...)
	require.NoError(t, err)
	assert.Equal(t, fakeslack.TeamID, a.teamID)
	assert.Equal(t, fakeslack.UserID, auth.UserID)
	only(t, fake, "auth.test")
}

func TestConnect_RefusedToken(t *testing.T) {
	fake := fakeslack.Start(t)
	fake.FailNext("auth.test", "invalid_auth")
	_, _, err := Connect(context.Background(), fakeslack.Token, fake.Options()...)
	ae := appErr(t, err)
	assert.Equal(t, ErrorTypeSlackError, ae.Type())
	assert.Equal(t, "auth.test: invalid_auth", ae.Message())
	assert.NotContains(t, err.Error(), fakeslack.Token)
}

func TestStartStream(t *testing.T) {
	a, fake := connect(t)
	out, err := run(t, a.StartStream, slackapi.StartStreamInput{
		Channel:         "C1",
		ThreadTs:        new("1699999999.000001"),
		RecipientUserID: new("U1"),
		RecipientTeamID: new("T1"),
		TaskDisplayMode: new(slackapi.StartStreamInputTaskDisplayModePlan),
		Chunks:          chunks(),
	})
	require.NoError(t, err)
	call := only(t, fake, "chat.startStream")
	assert.Equal(t, "C1", call.Form.Get("channel"))
	assert.Equal(t, "1699999999.000001", call.Form.Get("thread_ts"))
	assert.Equal(t, "U1", call.Form.Get("recipient_user_id"))
	assert.Equal(t, "T1", call.Form.Get("recipient_team_id"), "the caller's team, not the bot's")
	assert.Equal(t, "plan", call.Form.Get("task_display_mode"))
	assert.JSONEq(t, chunksWire, call.Form.Get("chunks"))
	assert.Equal(t, "1700000000.000002", out.Ts, "the ts the fake gave the new message")
}

func TestStartStream_Minimal(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.StartStream, slackapi.StartStreamInput{Channel: "C1"})
	require.NoError(t, err)
	call := only(t, fake, "chat.startStream")
	assert.Equal(t, fakeslack.TeamID, call.Form.Get("recipient_team_id"), "the bot's team from auth.test")
	for _, field := range []string{"thread_ts", "recipient_user_id", "task_display_mode", "chunks"} {
		assert.False(t, call.Form.Has(field), field)
	}
}

func TestAppendStream(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.AppendStream, slackapi.AppendStreamInput{Channel: "C1", Ts: "1700000000.000009", Chunks: chunks()})
	require.NoError(t, err)
	call := only(t, fake, "chat.appendStream")
	assert.Equal(t, "C1", call.Form.Get("channel"))
	assert.Equal(t, "1700000000.000009", call.Form.Get("ts"))
	assert.JSONEq(t, chunksWire, call.Form.Get("chunks"))
}

func TestStopStream(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.StopStream, slackapi.StopStreamInput{Channel: "C1", Ts: "1700000000.000009",
		Chunks: []slackapi.StreamChunk{{Type: slackapi.StreamChunkTypeMarkdownText, Text: new("\n\n_footer_")}}})
	require.NoError(t, err)
	_, err = run(t, a.StopStream, slackapi.StopStreamInput{Channel: "C1", Ts: "1700000000.000010"})
	require.NoError(t, err)

	calls := fake.CallsTo("chat.stopStream")
	require.Len(t, calls, 2)
	assert.Equal(t, "C1", calls[0].Form.Get("channel"))
	assert.Equal(t, "1700000000.000009", calls[0].Form.Get("ts"))
	assert.JSONEq(t, `[{"type":"markdown_text","text":"\n\n_footer_"}]`, calls[0].Form.Get("chunks"))
	assert.Equal(t, "1700000000.000010", calls[1].Form.Get("ts"))
	assert.False(t, calls[1].Form.Has("chunks"))
}

func TestPostMessage(t *testing.T) {
	a, fake := connect(t)
	out, err := run(t, a.PostMessage, slackapi.PostMessageInput{
		Channel:  "C1",
		ThreadTs: new("1699999999.000001"),
		Text:     new("Tool approval required: <shell> & more"),
		Blocks:   blocks(t, blocksJSON),
	})
	require.NoError(t, err)
	call := only(t, fake, "chat.postMessage")
	assert.Equal(t, "C1", call.Form.Get("channel"))
	assert.Equal(t, "1699999999.000001", call.Form.Get("thread_ts"))
	assert.Equal(t, "Tool approval required: <shell> & more", call.Form.Get("text"), "unescaped")
	assert.JSONEq(t, blocksJSON, call.Form.Get("blocks"))
	assert.Equal(t, "1700000000.000002", out.Ts)
}

func TestPostMessage_TextOnly(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.PostMessage, slackapi.PostMessageInput{Channel: "C1", Text: new("hi")})
	require.NoError(t, err)
	call := only(t, fake, "chat.postMessage")
	assert.Equal(t, "hi", call.Form.Get("text"))
	assert.False(t, call.Form.Has("blocks"))
	assert.False(t, call.Form.Has("thread_ts"))
}

func TestUpdateMessage(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.UpdateMessage, slackapi.UpdateMessageInput{
		Channel:      "C1",
		Ts:           "1700000000.000005",
		Text:         new("Denied: shell"),
		MarkdownText: new("**done**"),
		Blocks:       blocks(t, blocksJSON),
	})
	require.NoError(t, err)
	call := only(t, fake, "chat.update")
	assert.Equal(t, "C1", call.Form.Get("channel"))
	assert.Equal(t, "1700000000.000005", call.Form.Get("ts"))
	assert.Equal(t, "Denied: shell", call.Form.Get("text"))
	assert.Equal(t, "**done**", call.Form.Get("markdown_text"))
	assert.JSONEq(t, blocksJSON, call.Form.Get("blocks"))
}

func TestUpdateMessage_MarkdownOnly(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.UpdateMessage, slackapi.UpdateMessageInput{Channel: "C1", Ts: "1700000000.000005", MarkdownText: new("final")})
	require.NoError(t, err)
	call := only(t, fake, "chat.update")
	assert.Equal(t, "final", call.Form.Get("markdown_text"))
	assert.False(t, call.Form.Has("text"))
	assert.False(t, call.Form.Has("blocks"))
}

func TestDeleteMessage(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.DeleteMessage, slackapi.DeleteMessageInput{Channel: "C1", Ts: "1700000000.000005"})
	require.NoError(t, err)
	call := only(t, fake, "chat.delete")
	assert.Equal(t, "C1", call.Form.Get("channel"))
	assert.Equal(t, "1700000000.000005", call.Form.Get("ts"))
}

func TestSetThreadStatus(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.SetThreadStatus, slackapi.SetThreadStatusInput{
		Channel: "C1", ThreadTs: "1699999999.000001", Status: "is thinking...",
		LoadingMessages: []string{"Reading the thread", "Searching"},
	})
	require.NoError(t, err)
	// An empty status clears the line, so it is sent even when empty.
	_, err = run(t, a.SetThreadStatus, slackapi.SetThreadStatusInput{Channel: "C1", ThreadTs: "1699999999.000001", Status: ""})
	require.NoError(t, err)

	calls := fake.CallsTo("assistant.threads.setStatus")
	require.Len(t, calls, 2)
	assert.Equal(t, "C1", calls[0].Form.Get("channel_id"))
	assert.Equal(t, "1699999999.000001", calls[0].Form.Get("thread_ts"))
	assert.Equal(t, "is thinking...", calls[0].Form.Get("status"))
	assert.Equal(t, "Reading the thread,Searching", calls[0].Form.Get("loading_messages"))
	assert.True(t, calls[1].Form.Has("status"))
	assert.Empty(t, calls[1].Form.Get("status"))
	assert.False(t, calls[1].Form.Has("loading_messages"))
}

func TestSetThreadStatus_CommaInLoadingMessageIsRefused(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.SetThreadStatus, slackapi.SetThreadStatusInput{
		Channel: "C1", ThreadTs: "1699999999.000001", Status: "working", LoadingMessages: []string{"one, two"},
	})
	ae := appErr(t, err)
	assert.Equal(t, ErrorTypeInvalidRequest, ae.Type())
	assert.Contains(t, ae.Message(), `loading message "one, two" has a comma`)
	assert.Empty(t, fake.CallsTo("assistant.threads.setStatus"))
}

const viewJSON = `{
  "type": "modal",
  "callback_id": "form",
  "private_metadata": "{\"session\":\"s1\"}",
  "title": {"type": "plain_text", "text": "Request"},
  "submit": {"type": "plain_text", "text": "Send"},
  "close": {"type": "plain_text", "text": "Cancel"},
  "clear_on_close": true,
  "notify_on_close": true,
  "external_id": "ext-1",
  "blocks": [
    {"type": "input", "block_id": "name", "label": {"type": "plain_text", "text": "Name"},
     "element": {"type": "plain_text_input", "action_id": "v"}, "x_new_field": 1}
  ]
}`

func view(t *testing.T, js string) slackapi.View {
	t.Helper()
	var v slackapi.View
	require.NoError(t, json.Unmarshal([]byte(js), &v))
	return v
}

func TestOpenView(t *testing.T) {
	a, fake := connect(t)
	out, err := run(t, a.OpenView, slackapi.OpenViewInput{TriggerID: "trig-1", View: view(t, viewJSON)})
	require.NoError(t, err)
	assert.Equal(t, fakeslack.ViewID, out.ViewID)

	call := only(t, fake, "views.open")
	var body struct {
		TriggerID string          `json:"trigger_id"`
		View      json.RawMessage `json:"view"`
	}
	require.NoError(t, json.Unmarshal([]byte(call.JSON), &body))
	assert.Equal(t, "trig-1", body.TriggerID)
	assert.JSONEq(t, viewJSON, string(body.View))
}

func TestOpenView_UnknownViewFieldIsRefused(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.OpenView, slackapi.OpenViewInput{TriggerID: "trig-1",
		View: view(t, `{"type": "modal", "title": {"type": "plain_text", "text": "x"}, "blocks": [], "submit_disabled": true}`)})
	ae := appErr(t, err)
	assert.Equal(t, ErrorTypeInvalidRequest, ae.Type())
	assert.Contains(t, ae.Message(), `unknown field "submit_disabled"`)
	assert.Empty(t, fake.CallsTo("views.open"))
}

// Every operation turns Slack's ok:false into a SlackError carrying Slack's error string, and the
// token is in no error.
func TestSlackErrors(t *testing.T) {
	a, fake := connect(t)
	ch, ts := "C1", "1700000000.000005"
	for method, call := range map[string]func() error{
		"chat.startStream": func() error {
			_, err := run(t, a.StartStream, slackapi.StartStreamInput{Channel: ch})
			return err
		},
		"chat.appendStream": func() error {
			_, err := run(t, a.AppendStream, slackapi.AppendStreamInput{Channel: ch, Ts: ts, Chunks: chunks()})
			return err
		},
		"chat.stopStream": func() error {
			_, err := run(t, a.StopStream, slackapi.StopStreamInput{Channel: ch, Ts: ts})
			return err
		},
		"chat.postMessage": func() error {
			_, err := run(t, a.PostMessage, slackapi.PostMessageInput{Channel: ch, Text: new("x")})
			return err
		},
		"chat.update": func() error {
			_, err := run(t, a.UpdateMessage, slackapi.UpdateMessageInput{Channel: ch, Ts: ts, Text: new("x")})
			return err
		},
		"chat.delete": func() error {
			_, err := run(t, a.DeleteMessage, slackapi.DeleteMessageInput{Channel: ch, Ts: ts})
			return err
		},
		"assistant.threads.setStatus": func() error {
			_, err := run(t, a.SetThreadStatus, slackapi.SetThreadStatusInput{Channel: ch, ThreadTs: ts, Status: "x"})
			return err
		},
		"views.open": func() error {
			_, err := run(t, a.OpenView, slackapi.OpenViewInput{TriggerID: "trig-1", View: view(t, viewJSON)})
			return err
		},
	} {
		t.Run(method, func(t *testing.T) {
			fake.FailNext(method, "channel_not_found")
			err := call()
			ae := appErr(t, err)
			assert.Equal(t, ErrorTypeSlackError, ae.Type())
			assert.Equal(t, method+": channel_not_found", ae.Message())
			assert.True(t, ae.NonRetryable())
			var slackErr string
			require.NoError(t, ae.Details(&slackErr))
			assert.Equal(t, "channel_not_found", slackErr)
			assert.NotContains(t, err.Error(), fakeslack.Token)
			assert.Len(t, fake.CallsTo(method), 1, "one attempt")
			// The next call succeeds: FailNext fails only one.
			require.NoError(t, call())
		})
	}
}

// An HTTP error isn't a Slack answer, so it isn't a SlackError, and it doesn't carry the token.
func TestHTTPErrorIsNotASlackError(t *testing.T) {
	a, fake := connect(t)
	fake.FaultNext("chat.postMessage", http.StatusInternalServerError)
	_, err := run(t, a.PostMessage, slackapi.PostMessageInput{Channel: "C1", Text: new("x")})
	ae := appErr(t, err)
	assert.NotEqual(t, ErrorTypeSlackError, ae.Type())
	assert.Contains(t, ae.Message(), "chat.postMessage: slack server error: 500")
	assert.NotContains(t, err.Error(), fakeslack.Token)
	assert.Len(t, fake.CallsTo("chat.postMessage"), 1, "one attempt")
}

// A chunk whose fields don't fit its type is refused before anything is sent.
func TestStreamChunkMismatchIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		chunk slackapi.StreamChunk
		want  string
	}{
		"markdownText without text":  {slackapi.StreamChunk{Type: slackapi.StreamChunkTypeMarkdownText}, "chunks[0]: a markdownText chunk needs text"},
		"markdownText with an id":    {slackapi.StreamChunk{Type: slackapi.StreamChunkTypeMarkdownText, Text: new("x"), ID: new("t")}, "chunks[0]: a markdownText chunk has only text"},
		"taskUpdate without a title": {slackapi.StreamChunk{Type: slackapi.StreamChunkTypeTaskUpdate, ID: new("t")}, "chunks[0]: a taskUpdate chunk needs id and title"},
		"taskUpdate with text":       {slackapi.StreamChunk{Type: slackapi.StreamChunkTypeTaskUpdate, ID: new("t"), Title: new("x"), Text: new("x")}, "chunks[0]: a taskUpdate chunk has no text"},
	} {
		t.Run(name, func(t *testing.T) {
			a, fake := connect(t)
			_, err := run(t, a.AppendStream, slackapi.AppendStreamInput{Channel: "C1", Ts: "1", Chunks: []slackapi.StreamChunk{tc.chunk}})
			ae := appErr(t, err)
			assert.Equal(t, ErrorTypeInvalidRequest, ae.Type())
			assert.Equal(t, tc.want, ae.Message())
			assert.Empty(t, fake.CallsTo("chat.appendStream"))
		})
	}
}

func TestActivityOptions(t *testing.T) {
	opts := activityOptions("req-1")
	assert.Equal(t, "slack-req-1", opts.ID)
	assert.Equal(t, AttemptTimeout, opts.StartToCloseTimeout)
	require.NotNil(t, opts.RetryPolicy)
	assert.Equal(t, int32(1), opts.RetryPolicy.MaximumAttempts)
}

// TestStartStream_ChunkErrorIsRefused covers the withChunks error path in StartStream: an invalid
// chunk is refused before any Slack call is made.
func TestStartStream_ChunkErrorIsRefused(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.StartStream, slackapi.StartStreamInput{
		Channel: "C1",
		Chunks:  []slackapi.StreamChunk{{Type: slackapi.StreamChunkTypeMarkdownText}}, // missing text
	})
	ae := appErr(t, err)
	assert.Equal(t, ErrorTypeInvalidRequest, ae.Type())
	assert.Equal(t, "chunks[0]: a markdownText chunk needs text", ae.Message())
	assert.Empty(t, fake.CallsTo("chat.startStream"))
}

// TestStopStream_ChunkErrorIsRefused covers the withChunks error path in StopStream: an invalid
// chunk is refused before any Slack call is made.
func TestStopStream_ChunkErrorIsRefused(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.StopStream, slackapi.StopStreamInput{
		Channel: "C1", Ts: "1700000000.000009",
		Chunks: []slackapi.StreamChunk{{Type: slackapi.StreamChunkTypeMarkdownText}}, // missing text
	})
	ae := appErr(t, err)
	assert.Equal(t, ErrorTypeInvalidRequest, ae.Type())
	assert.Equal(t, "chunks[0]: a markdownText chunk needs text", ae.Message())
	assert.Empty(t, fake.CallsTo("chat.stopStream"))
}

// TestStreamChunk_UnknownType covers the default branch of streamChunk, reached when a chunk
// carries a type the contract doesn't define.
func TestStreamChunk_UnknownType(t *testing.T) {
	_, err := streamChunk(slackapi.StreamChunk{Type: "x_future_type"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown chunk type "x_future_type"`)
}

// TestRawBlock_InterfaceMethods covers rawBlock's BlockType and ID methods, which satisfy the
// slack.Block interface but carry no semantic data.
func TestRawBlock_InterfaceMethods(t *testing.T) {
	rb := rawBlock(`{"type":"section"}`)
	assert.Empty(t, rb.BlockType())
	assert.Empty(t, rb.ID())
}

// TestOpenView_BlocksNotArray covers the modalView error when view.blocks is not a JSON array.
func TestOpenView_BlocksNotArray(t *testing.T) {
	a, fake := connect(t)
	_, err := run(t, a.OpenView, slackapi.OpenViewInput{
		TriggerID: "trig-1",
		View:      view(t, `{"type": "modal", "title": {"type": "plain_text", "text": "x"}, "blocks": "not-an-array"}`),
	})
	ae := appErr(t, err)
	assert.Equal(t, ErrorTypeInvalidRequest, ae.Type())
	assert.Contains(t, ae.Message(), "view.blocks must be an array of blocks")
	assert.Empty(t, fake.CallsTo("views.open"))
}
