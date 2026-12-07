# Usage

## Calling from a Go workflow

Use the generated types in [`generated/slackapi`](../generated/slackapi).
[`testcaller/workflow.go`](../testcaller/workflow.go) (`ReplyWorkflow`) calls every operation and
is the best example to copy.

```go
c := workflow.NewNexusClient("slack-endpoint", slackapi.SlackService.ServiceName)
opts := workflow.NexusOperationOptions{ScheduleToCloseTimeout: time.Minute}

// Stream a reply in a thread.
var stream slackapi.MessageOutput
err := c.ExecuteOperation(ctx, slackapi.SlackService.StartStream, slackapi.StartStreamInput{
    Channel:  "C0123",
    ThreadTs: new("1700000000.000100"),
    Chunks:   []slackapi.StreamChunk{{Type: slackapi.StreamChunkTypeMarkdownText, Text: new("Looking into it")}},
}, opts).Get(ctx, &stream)
if err != nil {
    return err
}
err = c.ExecuteOperation(ctx, slackapi.SlackService.AppendStream, slackapi.AppendStreamInput{
    Channel: "C0123",
    Ts:      stream.Ts,
    Chunks: []slackapi.StreamChunk{{
        Type: slackapi.StreamChunkTypeTaskUpdate, ID: new("t1"), Title: new("Search"),
        Status: new(slackapi.StreamChunkStatusComplete),
    }},
}, opts).Get(ctx, nil)
if err != nil {
    return err
}
err = c.ExecuteOperation(ctx, slackapi.SlackService.StopStream,
    slackapi.StopStreamInput{Channel: "C0123", Ts: stream.Ts}, opts).Get(ctx, nil)

// Post a message with Block Kit blocks, given as JSON.
var blocks []slackapi.Block
if err := json.Unmarshal([]byte(`[{"type":"section","text":{"type":"mrkdwn","text":"Run *shell*?"}}]`), &blocks); err != nil {
    return err
}
var posted slackapi.MessageOutput
err = c.ExecuteOperation(ctx, slackapi.SlackService.PostMessage, slackapi.PostMessageInput{
    Channel:  "C0123",
    ThreadTs: new("1700000000.000100"),
    Text:     new("Tool approval required: shell"), // the notification text
    Blocks:   blocks,
}, opts).Get(ctx, &posted)
```

Optional fields are pointers; `new(x)` makes one (Go 1.26).

## Field semantics

### `chunks`

Chunks are a stream's content. Each is an object with a `type`:

- `{"type": "markdownText", "text": "..."}` — markdown to add. Slack's `markdown_text` chunk.
- `{"type": "taskUpdate", "id": "t1", "title": "Search", "status": "inProgress", "details": "...", "output": "..."}` — a task card. Slack's `task_update` chunk. `id` and `title` are required; `status` is `inProgress`, `complete`, or `error`. A later chunk with the same `id` updates the same card.

A chunk with a field its type doesn't use (such as `text` on a `taskUpdate`) is refused with
`InvalidRequest`, since Slack would ignore it silently.

### `blocks`

Block Kit blocks, as Slack's JSON. The connector sends them to Slack exactly as given, so any
block Slack accepts works, including ones slack-go doesn't know. An empty list in `updateMessage`
clears the message's blocks.

### `view`

A modal view, as Slack's JSON. Its `blocks` are sent unchanged. Its other fields must be ones
slack-go's `ModalViewRequest` has: `type`, `title`, `close`, `submit`, `private_metadata`,
`callback_id`, `clear_on_close`, `notify_on_close`, and `external_id`. Any other field is refused
with `InvalidRequest`, rather than silently dropped.

### `text`

Sent unescaped, as the harness sends it: `<`, `>`, and `&` are Slack's formatting syntax.

### `recipientTeamId`

Defaults to the bot's own team, which the Outbound Connector learns from `auth.test` at
startup.

### `loadingMessages`

Joined with commas, so none may contain a comma (`InvalidRequest`). An empty `status` clears the
status line.

## Required fields

`channel` is required everywhere it appears. `ts` is required where it appears. `chunks` is
required for `appendStream` (at least one). `threadTs` and `status` are required for
`setThreadStatus`. `triggerId` and `view` are required for `openView`. Everything else is
optional. The contract, [`slack.nexusrpc.yaml`](../slack.nexusrpc.yaml), has a full field
description.

## Generating clients in other languages

The contract, [`slack.nexusrpc.yaml`](../slack.nexusrpc.yaml), generates typed callers with
nexgen in Go, Python, TypeScript, and Java. See [Typed clients](clients.md).
