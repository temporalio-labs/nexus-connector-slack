# Errors

## Error types

| Type | Cause | Retried |
|---|---|---|
| `SlackError` | Slack answered `ok: false`. The message is `<method>: <Slack's error>`, such as `chat.postMessage: channel_not_found`; the `ApplicationError`'s details hold Slack's error string alone. | No |
| `InvalidRequest` | Input the contract allows but the connector can't send: a chunk with fields its type doesn't use, a loading message with a comma, a view field `ModalViewRequest` doesn't have. Nothing is sent to Slack. | No |
| other | A network error, or an HTTP error from Slack such as a 429 or a 5xx: whatever the SDK makes of the Go error, with the method in the message. | No |

Nothing is retried. See [docs/how-it-works.md](how-it-works.md#known-gaps) for why and what is
planned.

## Handling errors in Go

A failed call reaches a Go caller as a `NexusOperationError`; `errors.As` finds the
`ApplicationError` inside it:

```go
var appErr *temporal.ApplicationError
var slackErr string
if errors.As(err, &appErr) && appErr.Type() == "SlackError" && appErr.Details(&slackErr) == nil {
    // slackErr is Slack's error string, such as "channel_not_found".
}
```

## Contract violations

Input that breaks the contract (an unknown field, a missing `channel`, an unlisted chunk `type`)
fails before the operation runs:

- A `PayloadValidationError` when a generated caller encodes it.
- A `BAD_REQUEST` handler error for raw JSON.

## Token safety

No error message or log line contains the bot token: slack-go sends it in the request body or the
`Authorization` header, never in the URL.
