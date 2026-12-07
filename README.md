![Nexus Connectors](docs/images/NexusConnectors.webp)

# Slack Connector

## What are Nexus Connectors?

A Nexus Connector lets a Temporal workflow work with a system outside Temporal, such as a message
broker, a payment provider, a chat platform, or an HTTP API, without writing that integration
itself. Each connector runs as a Temporal worker and offers its operations through a
[Nexus](https://docs.temporal.io/nexus) endpoint. Some operations map directly to one call on the
outside system; others wrap several calls into one durable step, such as creating, finalizing, and
sending an invoice. Because callers reach the connector through Nexus, it is written once and
called from any language Temporal supports, with [typed clients](docs/clients.md) generated from
the connector's contract.

Connectors lower the cost of adopting Temporal. Teams arriving from platforms that ship
hundreds of prebuilt connectors can reach the systems they already depend on without building
each integration by hand, and a service moving into Temporal can keep talking to the services
around it over the Kafka topics or HTTP calls they already use. Running a connector behind a Nexus
endpoint also keeps credentials in one place: the connector holds the keys, and you decide which
namespaces may call which endpoint, such as a read-only endpoint for one team and a read-write one
for another, following the principle of least privilege.

## What is the Slack Connector?

**Slack Web API calls for your workflows, without a token in your code.** The Slack connector is a
Temporal worker that calls the Slack Web API for your workflows. A workflow names the operation —
post a message, start a stream, open a modal — and the connector's bot token makes the call. The
workflow needs no Slack token or SDK of its own, and can be written in any language Temporal
supports. It runs as one program, the Outbound Connector, which runs as a Nexus operation and
calls Slack: it sends messages **out** of Temporal to Slack.

```
 your namespace                         connector namespace
┌──────────────────────┐    Nexus     ┌──────────────────────────────────────┐
│ your workflow        │────────────▶ │ SlackService.<operation>             │
│  postMessage(input)  │              │   one attempt, bot token kept here   │
│  → MessageOutput{ts} │ ◀─────────── │   ──▶ Slack Web API call            │
└──────────────────────┘              └──────────────────────────────────────┘
```

| Operation | Slack method | Input (contract fields) | Returns | Bot token scope |
|---|---|---|---|---|
| `startStream` | `chat.startStream` | `channel`, `threadTs`, `recipientUserId`, `recipientTeamId`, `taskDisplayMode`, `chunks` | `ts` | `chat:write` |
| `appendStream` | `chat.appendStream` | `channel`, `ts`, `chunks` (at least one) | | `chat:write` |
| `stopStream` | `chat.stopStream` | `channel`, `ts`, `chunks` | | `chat:write` |
| `postMessage` | `chat.postMessage` | `channel`, `threadTs`, `text`, `blocks` | `ts` | `chat:write` |
| `updateMessage` | `chat.update` | `channel`, `ts`, `text`, `markdownText`, `blocks` | | `chat:write` |
| `deleteMessage` | `chat.delete` | `channel`, `ts` | | `chat:write` |
| `setThreadStatus` | `assistant.threads.setStatus` | `channel`, `threadTs`, `status`, `loadingMessages` | | `chat:write` (or `assistant:write`) |
| `openView` | `views.open` | `triggerId`, `view` | `viewId` | none; needs a `trigger_id` from a user interaction |

The contract, [`slack.nexusrpc.yaml`](slack.nexusrpc.yaml), has a full description of each field.

> **Known gap:** This connector does not yet have the retry, timeout, and rate-limit behavior of
> nexus-connector-http and nexus-connector-stripe. Each call gets one attempt of up to 30 seconds
> with no retries. See [docs/how-it-works.md](docs/how-it-works.md#known-gaps) for the full list.

## The problem it solves

Running Slack calls from a workflow leaves a few things to handle, and the connector handles them
today:

- **Keeping the token out of workflow history and callers.** A workflow names a channel, text,
  or view; the bot token stays on the connector. Callers in any namespace or language reach the
  connector through a Nexus endpoint without holding the token.
- **One endpoint, shared across namespaces and languages.** A workflow in any namespace or
  language calls the same `SlackService` operations. The Outbound Connector runs once and handles
  all of them.
- **Access control per endpoint.** You decide which namespaces can call which endpoint. Teams can
  reach Slack without you handing them a token.

Retries when Slack returns a 429 or 5xx, and rate-limit handling, are planned. Today each call
gets one attempt; a failure reaches the caller as an error.

## When to use it

Use it when:

- Workflows post messages, stream AI replies in Slack threads, update status lines, or open
  modals.
- Several namespaces or languages all need to call the Slack Web API, and you want the bot token
  in one place.
- You want to grant Slack access per endpoint rather than by distributing a token.

It is not yet a fit when:

- You need retries after 429s or 5xx responses. Each call gets one attempt today; retry in the
  caller if the operation is safe to repeat. (`postMessage` and `startStream` are not, because a
  retry creates a second message or stream.)
- Your workflow depends on Block Kit block types or view fields the connector refuses. See
  [Errors](docs/errors.md) and [How it works](docs/how-it-works.md#known-gaps).
- You need Slack features the connector doesn't yet serve: files, reactions, reading history,
  `chat.postEphemeral`, or block chunks in streams.

## FAQ

**Why do I need this? I can write an Activity that calls the Slack API myself.**
You can, and for a single call that is often the right choice. The connector is that activity,
written once. Today the main benefits are that the bot token lives only on the connector, one
endpoint is shared across namespaces and languages, and access is controlled per endpoint. Retries
and rate-limit handling are planned. The trade-off is a Nexus call in front of each operation.

**Which bot token scopes does the connector need?**
`chat:write` for all message and streaming operations. `setThreadStatus` needs the Agents & AI
Apps feature enabled in your app's settings; it may also need `assistant:write`. `openView` needs
no scope but requires a fresh `trigger_id` from a user interaction. See [Setup](docs/setup.md).

**Can I send Block Kit blocks or build approval buttons?**
Yes. Pass blocks as a JSON array in the `blocks` field of `postMessage` or `updateMessage`. The
connector sends them to Slack unchanged. See [Usage](docs/usage.md#blocks).

**Can I generate strongly typed clients for this connector?**
Yes. The connector's operations are defined in a contract file, `slack.nexusrpc.yaml`, and a tool
called nexgen turns it into typed request and response classes in Go, Python, TypeScript, and
Java. See [Typed clients](docs/clients.md).

**How does streaming work?**
Call `startStream` to begin a streamed message and get its `ts`, then one or more `appendStream`
calls to add content, then `stopStream` to finish. Each is a separate Nexus operation. See
[Usage](docs/usage.md).

**Why does `openView` fail with `expired_trigger_id`?**
A `trigger_id` from a Slack interaction expires about 3 seconds after the click. The workflow must
call `openView` immediately after receiving it. Any waiting before the call will miss the window.

**Can my data reach Temporal only encrypted?**
Yes. Set `TEMPORAL_CODEC_ENDPOINT` to your payload codec server on the Outbound Connector, or build
it with your codec, and every payload it sends is encrypted before it leaves the process. Your own
workers use the same codec. What reaches Slack is not changed. See [Encryption](docs/encryption.md).

## Configuration

The Outbound Connector reads `SLACK_BOT_TOKEN` (required: the app's bot token, `xoxb-...`) and the
usual `TEMPORAL_*` variables; [Setup](docs/setup.md#environment-variables) lists them all. To work
them out in a form, run `make configui` and open <http://localhost:8090> (it answers on localhost
only). Its **Test** checks every variable as the Outbound Connector does at startup, connects to
Temporal and checks the namespace and that a Nexus endpoint targets it and `nexus-connector-slack`,
then calls Slack's `auth.test` with the token, showing the team and bot user, and checks the token
has the scopes the operations need. It never shows the token, changes no environment, and lists
the `export` lines to set (see [Setup page](docs/setup.md#setup-page)).

## Documentation

- [Setup](docs/setup.md): prerequisites, creating a Slack app and bot token, environment
  variables, starting Temporal, creating the Nexus endpoint, and running the Outbound Connector.
- [Usage](docs/usage.md): calling the connector from a workflow, field semantics, and Go examples.
- [Typed clients](docs/clients.md): the contract, and generating clients for Go, Python,
  TypeScript, and Java.
- [Errors](docs/errors.md): error types, causes, and how to handle them in Go.
- [Encryption](docs/encryption.md): encrypting every payload so data reaches Temporal only
  encrypted, with your codec server or a codec compiled in, and trying it locally.
- [Testing](docs/testing.md): test suites and the end-to-end test.
- [How it works](docs/how-it-works.md): code structure, known gaps, and changing the contract.
- [Troubleshooting](docs/troubleshooting.md): common Slack errors, debugging tips, and links to
  Slack API and Temporal docs.

AI agents: see [AGENTS.md](AGENTS.md) for how to set up, run and call this connector, and how the
code works.

## License

MIT License, please see [LICENSE](LICENSE) for details.
