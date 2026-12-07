# Troubleshooting

## Check the Outbound Connector is running

At startup the Outbound Connector logs its configuration, with the Slack team and bot user the
token belongs to, then starts the worker:

```
Outbound Connector configuration (values marked "default" come from variables that aren't set):
  Slack
    SLACK_BOT_TOKEN  (set)
    team             Acme (T0123)
    bot user         my-app (U0456)
  ...
Starting worker on namespace "connectors", task queue "nexus-connector-slack"
```

If neither appears, the Outbound Connector crashed before connecting. Check `SLACK_BOT_TOKEN` and
the Temporal address.

## Check a running call

A call in progress is a standalone activity in the connector's namespace:

```bash
temporal activity list --namespace connectors
temporal activity describe --namespace connectors --activity-id <id>
```

The activity ID is `slack-<Nexus request ID>`.

## A caller that never progresses

Usually one of:

- No worker is polling the caller's own task queue.
- The endpoint doesn't exist (dev server restarted — endpoints are in memory).
- The endpoint targets the wrong namespace or task queue.

Re-create the endpoint after every dev server restart:

```bash
temporal operator nexus endpoint create --name slack-endpoint \
  --target-namespace connectors --target-task-queue nexus-connector-slack \
  --description-file ./endpoint-description.md
```

## Common Slack errors

| Error | Cause | Fix |
|---|---|---|
| `invalid_auth` | The bot token is wrong or expired. | Fix `SLACK_BOT_TOKEN` and restart the Outbound Connector. |
| `not_in_channel` | The bot is not a member of the channel. | `/invite @your-app` in the channel. |
| `missing_scope` | The bot token lacks a required scope. | Add the scope in the app's OAuth settings and reinstall the app. |
| `channel_not_found` | The channel ID is wrong or the bot can't see it. | Check the channel ID starts with `C` or `D`. |
| `message_not_found` | The `ts` doesn't match a message in that channel. | Verify the `ts` returned by `postMessage` or `startStream`. |
| `expired_trigger_id` | The `trigger_id` for `openView` is older than ~3 seconds. | Call `openView` immediately after the user interaction that produced the trigger ID. |

## `handler error (BAD_REQUEST)` on every call

The Outbound Connector's namespace does not have standalone activities with completion callbacks
enabled.

- **Dev server:** add `--dynamic-config-value activity.enableCallbacks=true` when starting it.
- **Temporal Cloud:** confirm with Temporal support that it is enabled for the namespace.

## `InvalidRequest` errors

These come from input the contract allows but the connector can't send to Slack:

- A `chunks` entry has a field that doesn't belong to its `type` (such as `text` on a
  `taskUpdate`).
- A `loadingMessages` entry contains a comma (slack-go joins them with commas).
- A `view` field is not in slack-go's `ModalViewRequest`.

Fix the input; nothing is sent to Slack for these errors.

## Token safety

Never print, log, or echo the bot token, and never pass it on a command line. The connector
never includes it in an error message, a log line, or a URL — it travels only in the HTTP
request body or `Authorization` header.

## Links

- [Slack API method reference](https://api.slack.com/methods)
- [Slack Block Kit builder](https://app.slack.com/block-kit-builder)
- [Slack error codes](https://api.slack.com/methods/chat.postMessage#errors)
- [Temporal Nexus docs](https://docs.temporal.io/nexus)
- [Temporal dev server](https://docs.temporal.io/cli#server)
- [slack-go source](https://github.com/slack-go/slack)
