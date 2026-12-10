// Package testcaller is for testing only. It holds a workflow that runs in its own namespace and
// calls every SlackService operation through the connector's Nexus endpoint, the way a real caller
// would.
package testcaller

import (
	"encoding/json"
	"time"

	"github.com/temporalio/nexus-connector-slack/clients/go/slackapi"
	"go.temporal.io/sdk/workflow"
)

const (
	// TaskQueue is the test caller worker's task queue.
	TaskQueue = "slack-testcaller"
	// Namespace is the test caller's namespace.
	Namespace = "slack-testcaller"
	// EndpointName is the Nexus endpoint that routes to the Outbound Connector.
	EndpointName = "slack-endpoint"
)

// ReplyInput says where ReplyWorkflow replies.
type ReplyInput struct {
	Channel   string
	ThreadTS  string
	TriggerID string // from a button click, for openView
}

// ReplyOutput is what ReplyWorkflow's operations returned.
type ReplyOutput struct {
	StreamTS string
	PromptTS string
	ViewID   string
}

// ReplyWorkflow replies in a thread the way the agent harness does, with every operation: it sets
// the thread's status, streams a reply with a task card, posts an approval prompt with blocks,
// replaces it with the decision, deletes it, and opens a modal. A failed operation is a
// NexusOperationError; errors.As finds the ApplicationError inside it, whose Type is one of the
// slackconnector.ErrorType* values.
func ReplyWorkflow(ctx workflow.Context, in ReplyInput) (ReplyOutput, error) {
	c := workflow.NewNexusClient(EndpointName, slackapi.SlackService.ServiceName)
	opts := workflow.NexusOperationOptions{ScheduleToCloseTimeout: time.Minute}
	s := slackapi.SlackService
	var out ReplyOutput

	status := slackapi.SetThreadStatusInput{Channel: in.Channel, ThreadTs: in.ThreadTS, Status: "is thinking..."}
	if err := c.ExecuteOperation(ctx, s.SetThreadStatus, status, opts).Get(ctx, nil); err != nil {
		return out, err
	}

	var stream slackapi.MessageOutput
	start := slackapi.StartStreamInput{
		Channel:  in.Channel,
		ThreadTs: &in.ThreadTS,
		Chunks:   []slackapi.StreamChunk{{Type: slackapi.StreamChunkTypeMarkdownText, Text: new("Looking")}},
	}
	if err := c.ExecuteOperation(ctx, s.StartStream, start, opts).Get(ctx, &stream); err != nil {
		return out, err
	}
	out.StreamTS = stream.Ts
	appendIn := slackapi.AppendStreamInput{
		Channel: in.Channel,
		Ts:      stream.Ts,
		Chunks: []slackapi.StreamChunk{{Type: slackapi.StreamChunkTypeTaskUpdate, ID: new("t1"), Title: new("Search"),
			Status: new(slackapi.StreamChunkStatusComplete)}},
	}
	if err := c.ExecuteOperation(ctx, s.AppendStream, appendIn, opts).Get(ctx, nil); err != nil {
		return out, err
	}
	if err := c.ExecuteOperation(ctx, s.StopStream, slackapi.StopStreamInput{Channel: in.Channel, Ts: stream.Ts}, opts).Get(ctx, nil); err != nil {
		return out, err
	}

	section := slackapi.Block{AdditionalProperties: map[string]json.RawMessage{
		"type": json.RawMessage(`"section"`),
		"text": json.RawMessage(`{"type":"mrkdwn","text":"Run *shell*?"}`),
	}}
	var prompt slackapi.MessageOutput
	post := slackapi.PostMessageInput{
		Channel: in.Channel, ThreadTs: &in.ThreadTS, Text: new("Tool approval required: shell"), Blocks: []slackapi.Block{section},
	}
	if err := c.ExecuteOperation(ctx, s.PostMessage, post, opts).Get(ctx, &prompt); err != nil {
		return out, err
	}
	out.PromptTS = prompt.Ts
	update := slackapi.UpdateMessageInput{Channel: in.Channel, Ts: prompt.Ts, Text: new("Approved: shell")}
	if err := c.ExecuteOperation(ctx, s.UpdateMessage, update, opts).Get(ctx, nil); err != nil {
		return out, err
	}
	del := slackapi.DeleteMessageInput{Channel: in.Channel, Ts: prompt.Ts}
	if err := c.ExecuteOperation(ctx, s.DeleteMessage, del, opts).Get(ctx, nil); err != nil {
		return out, err
	}

	view := slackapi.View{AdditionalProperties: map[string]json.RawMessage{
		"type":   json.RawMessage(`"modal"`),
		"title":  json.RawMessage(`{"type":"plain_text","text":"Request"}`),
		"blocks": json.RawMessage(`[{"type":"section","text":{"type":"mrkdwn","text":"Fill this in"}}]`),
	}}
	var opened slackapi.OpenViewOutput
	if err := c.ExecuteOperation(ctx, s.OpenView, slackapi.OpenViewInput{TriggerID: in.TriggerID, View: view}, opts).Get(ctx, &opened); err != nil {
		return out, err
	}
	out.ViewID = opened.ViewID
	return out, nil
}

// PostWorkflow posts text to channel with postMessage and returns the message's ts. The starter
// runs it to send a test message after setup.
func PostWorkflow(ctx workflow.Context, channel, text string) (string, error) {
	c := workflow.NewNexusClient(EndpointName, slackapi.SlackService.ServiceName)
	var out slackapi.MessageOutput
	err := c.ExecuteOperation(ctx, slackapi.SlackService.PostMessage, slackapi.PostMessageInput{Channel: channel, Text: &text},
		workflow.NexusOperationOptions{ScheduleToCloseTimeout: time.Minute}).Get(ctx, &out)
	return out.Ts, err
}
