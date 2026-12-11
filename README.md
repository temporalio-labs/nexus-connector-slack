<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/NexusConnectorsLogo2Dark.png">
  <img alt="Nexus Connectors" src="docs/images/NexusConnectorsLogo2.png">
</picture>
</p>

# Slack Connector

> [!WARNING]
> This project is experimental and may change without notice.
>
> - It may never become a long-term supported Temporal product. It may change drastically, or stop
>   being maintained.
> - There is no extra charge for the connector itself. On Temporal Cloud, the Actions it uses are
>   billed at the standard rate.

A Nexus connector lets a Temporal workflow work with a system outside Temporal without writing that
integration itself. It runs as a Temporal worker and offers its operations through a
[Nexus](https://docs.temporal.io/nexus) endpoint, so it is written once and called from any language
Temporal supports. The connector holds the credentials, and you decide which namespaces may call
which endpoint.

The Slack connector runs as one program, the Outbound Connector, which serves a Nexus operation for
each Slack Web API call it makes with its bot token: it sends messages **out** of Temporal to Slack.
Your workflow needs no Slack token or SDK of its own.

```
 your namespace                         namespace: connectors
┌──────────────────────┐    Nexus     ┌──────────────────────────────────────┐
│ your workflow        │────────────▶ │ Outbound Connector:                  │
│  postMessage(input)  │   endpoint   │  SlackService.<operation> →          │
│  → {ts}              │ ◀─────────── │  one Slack Web API call              │
└──────────────────────┘              └──────────────────────────────────────┘
```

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

The contract, [`slack.nexusrpc.yaml`](clients/slack.nexusrpc.yaml), describes every field.

## When to use it

**Use the Outbound Connector** when workflows post messages, stream replies in Slack threads, set
a thread's status line, or open modals. For a single workflow, an activity that calls Slack is often
enough. Behind a Nexus endpoint, the Outbound Connector adds what an activity in your own worker
can't: other teams, namespaces and languages call Slack through the same Outbound Connector, the bot
token lives only on it, and access is granted per endpoint. Each call adds a Nexus hop.

**Your data can be encrypted whenever it leaves your workers.** The Outbound Connector can use your
payload codec, so what it sends to Temporal is encrypted. What reaches Slack is not changed. See
[Encryption](docs/encryption.md).

What to know before you start:

- **It only sends.** Messages users send, button clicks and form submissions go to your own Slack
  app's handler, not to this connector.
- **Nothing is retried.** Each call gets one attempt of up to 30 seconds, unlike the other
  connectors. Retry in the caller only if the call is safe to repeat: `postMessage` and
  `startStream` are not, because a retry makes a second message. See
  [Known gaps](docs/how-it-works.md#known-gaps).
- **The bot must be in the channel**, or Slack answers `not_in_channel`.
- **A modal needs a fresh `trigger_id`**: it expires about 3 seconds after the user's click.
- **Only the operations above are supported.** Files, reactions, reading history,
  `chat.postEphemeral`, plan updates and block chunks in streams are not yet supported.

## Documentation

**How it works**

- [How it works](docs/how-it-works.md): the design, the guarantees and the known gaps.

**Setup**

There are a lot of options, because the connector is meant to be flexible enough for different
Slack setups. Most of them can stay at their defaults: you need a handful of settings to get
started.

- [Setup](docs/setup.md): create the Slack app and bot token and the endpoint, set the environment
  variables and run the Outbound Connector.
- There is a setup page that tests your configuration and makes sure everything is set up right:
  run `make configui` and open <http://localhost:8090>.
- At startup, the Outbound Connector checks all its settings, and won't start if anything is wrong;
  it tells you what to fix.

**How to call it**

- [Usage](docs/usage.md): calling each operation from a workflow, with Go examples.
- [Typed clients](clients/README.md): generated callers for Go, Python, TypeScript, Java and C#.

**Usage and encryption**

- [Errors](docs/errors.md): error types and how to handle them.
- [Encryption](docs/encryption.md): encrypting every payload with your codec.
- [Troubleshooting](docs/troubleshooting.md): common problems and how to fix them.

**Testing**

- [Testing](docs/testing.md): running the tests, and a working caller that calls every operation
  to copy from.

AI agents: see [AGENTS.md](AGENTS.md).

## License

MIT License, please see [LICENSE](LICENSE) for details.
