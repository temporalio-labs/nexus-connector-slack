# Slack Connector

Slack Web API calls, made with one Slack app's bot token. The `SlackService` service has one
operation per call:

| Operation | Slack method | Returns |
|---|---|---|
| `startStream` | `chat.startStream` | `ts` |
| `appendStream` | `chat.appendStream` | |
| `stopStream` | `chat.stopStream` | |
| `postMessage` | `chat.postMessage` | `ts` |
| `updateMessage` | `chat.update` | |
| `deleteMessage` | `chat.delete` | |
| `setThreadStatus` | `assistant.threads.setStatus` | |
| `openView` | `views.open` | `viewId` |

Blocks and views are Block Kit JSON, sent to Slack unchanged. Each call is made once, with up to
30 seconds, and is not retried. When Slack answers `ok: false`, the operation fails with an
`ApplicationError` of type `SlackError` whose details hold Slack's error, such as
`channel_not_found`. Input the connector can't send fails with `InvalidRequest`.
