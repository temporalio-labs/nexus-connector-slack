# How it works

## Architecture

```
┌──────────────────────────┐   Nexus    ┌──────────────────────────────────┐
│ caller workflow          │ ─────────▶ │ Outbound Connector (connectors)  │
│ (any namespace)          │            │  SlackService.<operation>        │
│  SlackService.postMessage│            │   └▶ standalone activity          │
│   (PostMessageInput)     │ ◀───────── │       └▶ one Slack Web API call  │
│  → MessageOutput {ts}    │ completion └──────────────────────────────────┘
└──────────────────────────┘  callback
```

Each operation starts one standalone activity (no handler workflow) that makes one Slack Web API
call. When the activity finishes, the server completes the Nexus operation through a completion
callback. The operations are listed in the [README](../README.md).

## Guarantees and limits

- **Auth:** the bot token lives only in the Outbound Connector's environment; it never reaches a
  caller, an error or a log ([Setup](setup.md#create-a-slack-app-and-bot-token)).
- **Encryption:** payloads can reach Temporal only encrypted; what reaches Slack isn't
  ([Encryption](encryption.md)).
- **Delivery and retries:** one attempt of up to 30 seconds, never retried
  ([Known gaps](#known-gaps)).
- **Ordering:** operations a workflow waits on one after another reach Slack in that order;
  operations it doesn't wait on, or from separate callers, run in any order.
- **Slack rate limits:** not tracked; a 429 fails the operation ([Known gaps](#known-gaps)).

## Code structure

| Path | What it is |
|---|---|
| `clients/` | The contract, `slack.nexusrpc.yaml`, and the typed clients generated from it; the connector imports `clients/go/slackapi`. |
| `slackconnector/` | The connector as a library: `Connect`, `Register`, the activities, error mapping, and `settings.go`, every environment variable the Outbound Connector reads. |
| `cmd/outbound/` | The Outbound Connector. |
| `configui/` | The [setup page](setup.md#setup-page). |
| `testcaller/` | Test only: `ReplyWorkflow`, which calls every operation, and `starter`, which [sends a test message](setup.md#send-a-test-message). |
| `fakeslack/` | Test only: a fake of the Slack Web API. |
| `nexus-connector-shared/` | Code shared by every Go connector: settings, the Temporal client, the payload codec, logging and startup. See its [README](../nexus-connector-shared/README.md). |

## Known gaps

Compared with nexus-connector-http and nexus-connector-stripe:

- **No retries.** Each call gets one attempt of up to 30 seconds. A 429, a 5xx, or a network
  error fails the operation. Retries with backoff honoring Slack's `Retry-After` header, and
  deadlines from the caller's Nexus timeout, are planned. Until then, retry in the caller if
  a call is safe to repeat; `postMessage` and `startStream` are not, since a second call makes
  a second message.
- **No rate limiting.** The connector doesn't track Slack's per-method rate limits.
- **No idempotency.** A Nexus start retried with the same request ID reaches the same
  activity, but two distinct operations make two Slack calls.
- **The caller's timeout isn't read.** Each call's activity has its own 30-second limit,
  regardless of the caller's Nexus operation timeout.
- **Eight methods.** Files, reactions, reading history, `chat.postEphemeral`, plan updates, and
  block chunks in streams are not served.

## Changing the contract

To change the contract or add an operation, see "Changing the code" in [AGENTS.md](../AGENTS.md).
