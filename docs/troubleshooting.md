# Troubleshooting

## Logs

The Outbound Connector logs to stderr. Set `LOG_LEVEL` and `LOG_FORMAT` as for the `temporal` CLI
([Setup](setup.md#logging)).

## The Outbound Connector exits at startup

It prints `The Outbound Connector can't start:` and lists every problem it found, such as a missing
`SLACK_BOT_TOKEN` or an unreachable Temporal server. Fix each one and start it again. When it
starts, it logs `msg="Starting worker"` ([Setup](setup.md#verify-the-outbound-connector-is-running)).

## A caller that never progresses

Usually one of:

- No worker is polling the caller's own task queue.
- The endpoint doesn't exist. The dev server keeps endpoints in memory, so
  [create it again](setup.md#create-the-nexus-endpoint) after every restart.
- The endpoint targets the wrong namespace or task queue (`connectors`, `nexus-connector-slack`).

Each call is a standalone activity in the Outbound Connector's namespace, with ID
`slack-<Nexus request ID>`. To see whether a call arrived and why it failed:

```bash
temporal activity list --namespace connectors
temporal activity describe --namespace connectors --activity-id <id>
```

## `handler error (BAD_REQUEST)` on every call

The Outbound Connector logs `completion callbacks are not enabled for this namespace`. Enable
standalone activities with completion callbacks:

- **Dev server:** start it with `--dynamic-config-value activity.enableCallbacks=true`.
- **Temporal Cloud:** confirm with Temporal support that it is enabled for the namespace.

If the error says `cannot deserialize operation input`, see [Encryption](#encryption).

## A Slack error

The call fails with a `SlackError`, and the Outbound Connector logs `msg="Slack call"` with
`outcome=` set to Slack's error. All error types are in [Errors](errors.md).

| Error | Cause | Fix |
|---|---|---|
| `invalid_auth` | The bot token is wrong or expired. | Fix `SLACK_BOT_TOKEN` and restart the Outbound Connector. |
| `not_in_channel` | The bot is not a member of the channel. | `/invite @your-app` in the channel. |
| `missing_scope` | The bot token lacks a required scope. | Add the scope in the app's OAuth settings and reinstall the app. |
| `channel_not_found` | The channel ID is wrong or the bot can't see it. | Use a channel ID (`C...` or `D...`), not a name. |
| `message_not_found` | The `ts` doesn't match a message in that channel. | Use the `ts` returned by `postMessage` or `startStream`. |
| `expired_trigger_id` | The `trigger_id` for `openView` is older than about 3 seconds. | Call `openView` immediately after the user interaction that produced it. |

A call that fails with `outcome=failed` (a network error, a 429 or a 5xx) is not retried. Retry in
the caller only if the call is safe to repeat: `postMessage` and `startStream` are not.

## `InvalidRequest`

The input is allowed by the contract but can't be sent to Slack, so nothing was sent. The message
says which field. [Usage](usage.md#field-semantics) has each field's rules.

## Encryption

Setup is in [Encryption](encryption.md).

- **The Outbound Connector waits at startup, logging `Can't use the payload codec yet` every 5
  seconds.** The codec server is unreachable or refused the request. `Unauthorized` means
  `TEMPORAL_CODEC_AUTH` is wrong. Fix it and the Outbound Connector carries on without a restart.
- **Payloads reach Temporal unencrypted.** At startup the Outbound Connector logs `The payload codec
  returned a test payload unchanged` and runs anyway: `TEMPORAL_CODEC_ENDPOINT` points at a codec
  server that doesn't encrypt. With no codec set, the startup report's `payload codec` line says
  `none`. To check what Temporal stores, see step 6 of
  [Try it locally](encryption.md#try-it-locally): each payload's `encoding` should be
  `binary/encrypted`.
- **Every call fails with `cannot deserialize operation input`.** Your callers encrypt, and the
  Outbound Connector has no codec or a different one. Give every worker the same codec and keys.
- **The caller's worker fails with `encoding binary/encrypted: payload encoding is not supported`,
  or sees `Encoded failure` as an error's message.** The caller has no codec, or no failure
  converter with `EncodeCommonAttributes: true` ([what is encrypted](encryption.md#what-is-encrypted)).
  With the demo codec, `payload encrypted with key "...", but this codec has key "..."` means the
  programs have different `DEMO_ENCRYPTION_KEY` values.
- **The Temporal UI shows `binary/encrypted` payloads or `Encoded failure`.** Point the UI at the
  codec server: `--ui-codec-endpoint` for the dev server; on Temporal Cloud, the codec server in
  the UI's settings.
- **The codec server fails while the Outbound Connector is running.** If the Outbound Connector
  can't decode a call's input, the call fails before reaching Slack. If the codec fails after the
  Slack call, when the result is encoded, the Outbound Connector logs `Unhandled panic.` and the
  operation fails with a timeout after 30 seconds, even though the message was posted (or
  updated, deleted, or the modal opened). It is not retried. Check the channel before you retry
  `postMessage` or `startStream`.

## Links

- [Slack API method reference](https://api.slack.com/methods)
- [Slack Block Kit builder](https://app.slack.com/block-kit-builder)
- [Temporal Nexus docs](https://docs.temporal.io/nexus)
