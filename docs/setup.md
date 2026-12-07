# Setup

## Tested versions

| Component | Version |
|---|---|
| Go | 1.26 or later (go.mod: `go 1.26.1`) |
| Go SDK | v1.50 or later (`temporalnexus.StartActivity`) |
| Temporal Server | 1.32 or later |
| Temporal CLI | 1.9.1 or later (for the local dev server) |

## Prerequisites

- **Go 1.26 or later.**
- **Temporal Server 1.32 or later**, or Temporal Cloud. The connector's namespace needs
  **standalone activities with completion callbacks** enabled (see below).
- **A Slack app with a bot token** (`xoxb-...`). See [Create a Slack app](#create-a-slack-app-and-bot-token) below.

### Create a Slack app and bot token

1. Go to [api.slack.com/apps](https://api.slack.com/apps), choose **Create New App**, then
   **From scratch**, and pick the workspace.
2. Under **OAuth & Permissions**, **Scopes**, **Bot Token Scopes**, add `chat:write`. Add
   `assistant:write` too if Slack asks for it when you use `setThreadStatus`.
3. To use `setThreadStatus`, turn on **Agents & AI Apps** in the app's settings.
4. To get `trigger_id`s for `openView`, turn on **Interactivity & Shortcuts**. The trigger comes
   from your own app's interaction handler (such as a webhook), not from this connector.
5. **Install to Workspace**, then copy the **Bot User OAuth Token** (`xoxb-...`).
6. Invite the bot to each channel it will post in: `/invite @your-app` in the channel.

Keep the token secret: set it only in the Outbound Connector's environment, never in a caller's
input, a command line, or a log.

`chat:write` lets the bot post only in conversations it is a member of. Invite the bot to a
channel first, or Slack answers `not_in_channel`. Assistant threads, and so `setThreadStatus`,
exist only in apps with Slack's **Agents & AI Apps** feature turned on.

## Environment variables

Set these on the Outbound Connector (`cmd/outbound`). The [setup page](#setup-page) shows the same
list and tests your values. The tables below are generated from `slackconnector/settings.go` with
`make docs`: change a variable there, not here.

<!-- settings:start -->
### Slack

| Variable | Required | Default | Meaning |
|---|---|---|---|
| `SLACK_BOT_TOKEN` (secret) | yes | none | The Slack app's Bot User OAuth Token (`xoxb-...`), with the `chat:write` scope. The Outbound Connector checks it with `auth.test` at startup. Set it only in the Outbound Connector's environment, never on a command line or in a caller's input. See [Create a Slack app and bot token](#create-a-slack-app-and-bot-token). |

### Temporal

gRPC headers sent with every call to Temporal: `TEMPORAL_GRPC_META_<NAME>` sends header `<name>`, lower case with `-` for `_`. Shown as secrets, since a header can hold credentials.

| Variable | Required | Default | Meaning |
|---|---|---|---|
| `TEMPORAL_ADDRESS` |  | localhost:7233 | The Temporal frontend's `host:port`; for Temporal Cloud, the namespace's gRPC endpoint. The Temporal SDK's `envconfig` reads this and every variable below as the `temporal` CLI does: each one that is set overrides the profile file's value. See [Temporal Cloud](#temporal-cloud). |
| `TEMPORAL_NAMESPACE` |  | connectors | The namespace the Outbound Connector runs in. The Nexus endpoint must target it and the task queue `nexus-connector-slack`. All connectors default to `connectors` and are kept apart by task queue, so a second Slack app's copy needs another namespace. `default` is an ordinary name. |
| `TEMPORAL_API_KEY` (secret) |  | none | An API key, for a Temporal Cloud namespace that uses API key authentication. Turns on TLS unless `TEMPORAL_TLS` is `false`. |
| `TEMPORAL_PROFILE` |  | default | The profile to read from the profile file. If it is set and the file has no such profile, the program can't connect; `default` may be missing. |
| `TEMPORAL_CONFIG_FILE` |  | temporalio/temporal.toml in the user's config directory | The profile file, which `temporal config set` writes. A missing file is fine: only the variables apply. The user's config directory is `~/.config` on Linux (or `$XDG_CONFIG_HOME`) and `~/Library/Application Support` on macOS. |
| `TEMPORAL_TLS` |  | on with an API key or any TLS setting, else off | `true` or `1` to connect with TLS, `false` or `0` not to. Any other value is ignored. |
| `TEMPORAL_TLS_CLIENT_CERT_PATH` |  | none | The path to the client certificate for mTLS, with `TEMPORAL_TLS_CLIENT_KEY_PATH`. |
| `TEMPORAL_TLS_CLIENT_CERT_DATA` |  | none | The client certificate for mTLS itself, in PEM, instead of a path, with `TEMPORAL_TLS_CLIENT_KEY_DATA`. |
| `TEMPORAL_TLS_CLIENT_KEY_PATH` |  | none | The path to the client certificate's private key, with `TEMPORAL_TLS_CLIENT_CERT_PATH`. |
| `TEMPORAL_TLS_CLIENT_KEY_DATA` (secret) |  | none | The client certificate's private key itself, in PEM, instead of a path, with `TEMPORAL_TLS_CLIENT_CERT_DATA`. |
| `TEMPORAL_TLS_SERVER_CA_CERT_PATH` |  | the system's | The path to the CA certificate to verify the server with, for a server whose certificate the system doesn't trust. |
| `TEMPORAL_TLS_SERVER_CA_CERT_DATA` |  | the system's | The CA certificate itself, in PEM, instead of a path. |
| `TEMPORAL_TLS_SERVER_NAME` |  | the address's host | The name to expect on the server's certificate, and to send as SNI. |
| `TEMPORAL_TLS_DISABLE_HOST_VERIFICATION` |  | false | `true` or `1` to accept a server certificate that doesn't name the host. For testing only. |
| `TEMPORAL_CLIENT_AUTHORITY` |  | the address | The `:authority` header to send, for a proxy or load balancer that routes on it. |
| `TEMPORAL_CODEC_ENDPOINT` |  | none: payloads are not encoded | A payload codec server, such as `https://codec.example.com`, to encrypt every payload the program sends to Temporal and decrypt every payload it reads, so data reaches Temporal only encrypted. The same codec server the Temporal UI uses works. The program checks it at startup and waits for it. See [Encryption](encryption.md). |
| `TEMPORAL_CODEC_AUTH` (secret) |  | none | The `Authorization` header value to send to `TEMPORAL_CODEC_ENDPOINT`, such as `Bearer <token>`. |
| `TEMPORAL_GRPC_META_<NAME>` (secret) |  |  | The header's value. |

### Network

| Variable | Required | Default | Meaning |
|---|---|---|---|
| `HTTPS_PROXY` |  | none | *Read by slack-go's HTTP client and gRPC from the process's environment; also as `https_proxy` when unset or empty.* The proxy for the Outbound Connector's Slack API calls and for its connection to Temporal, such as `http://proxy.example:8080`, or `http://user:password@proxy.example:8080` for a proxy that asks for a password. |
| `HTTP_PROXY` |  | none | *Read by slack-go's HTTP client from the process's environment; also as `http_proxy` when unset or empty.* The proxy for requests to `http` URLs, in the same form as `HTTPS_PROXY`. The Slack API is `https`, so only a test's `http` Slack URL uses it; the connection to Temporal doesn't. |
| `NO_PROXY` |  | none | *Read by slack-go's HTTP client and gRPC from the process's environment; also as `no_proxy` when unset or empty.* Hosts reached without the proxies, for Slack calls and the connection to Temporal: a comma-separated list of domains (each with its subdomains; with a leading `.`, subdomains only), IP addresses or CIDR ranges, each optionally with a port, or `*` for every host. |

<!-- settings:end -->

The Outbound Connector connects to Temporal using the same environment variables as the
`temporal` CLI ([envconfig](https://pkg.go.dev/go.temporal.io/sdk/contrib/envconfig)), and the
same profile file. A variable overrides the file.

The namespace defaults to `connectors`. To use another, set `TEMPORAL_NAMESPACE` or the profile's
`namespace`. `default` is an ordinary name: `TEMPORAL_NAMESPACE=default` uses the `default`
namespace.

All Nexus connectors default to the same `connectors` namespace, and their task queues keep them
apart. This connector's task queue is `nexus-connector-slack`, a constant that can't be changed.
To serve a second Slack app, run its copy in another namespace.

## Setup page

To work out the variables in a form and test them before starting the Outbound Connector, run:

```bash
make configui    # or: go run ./configui --addr localhost:8090
```

and open <http://localhost:8090>. The page shows every variable above with its help and default,
and the value set in the terminal you started it from. `SLACK_BOT_TOKEN` and `TEMPORAL_API_KEY`
show only as set or not set; a token you type is used for the test only, never shown again or
saved. **Test** checks:

- **Settings**: every variable, as the Outbound Connector checks them at startup, listing every
  problem at once.
- **Temporal**: it connects as the Outbound Connector would, then checks that the namespace exists
  and that a Nexus endpoint targets it and the task queue `nexus-connector-slack`. If none does, it
  shows the command to create one.
- **Slack**: it calls `auth.test` with the token, as the Outbound Connector does at startup, and
  shows the team and bot user, or Slack's error (such as `invalid_auth`). Then it checks the
  token's scopes, which Slack returns with `auth.test`, against what the operations need, and names
  each missing scope with the operations that need it: `chat:write` for every operation but
  `openView` (`setThreadStatus` also accepts `assistant:write`).

The page ends with the `export` lines to set, with a `<set NAME>` placeholder for the token. It
never changes the Outbound Connector's environment, and it only answers on localhost.

## Start Temporal

### Local dev server

```bash
temporal server start-dev \
  --dynamic-config-value activity.enableCallbacks=true \
  --namespace connectors --namespace my-app
```

Replace `my-app` with the namespace your callers run in. The Outbound Connector uses
`connectors` by default; pass additional `--namespace` flags for each caller namespace.

**Why `activity.enableCallbacks=true`?** The Outbound Connector completes Nexus operations through
standalone activity completion callbacks. Without this flag, every call fails with
`handler error (BAD_REQUEST)` and the Outbound Connector logs
`completion callbacks are not enabled for this namespace`.

If a dev server is already running on port 7233, check before stopping it.

### On another server

Create the Outbound Connector's namespace:

```bash
temporal operator namespace create --namespace connectors
```

Then confirm with Temporal support that **standalone activities with completion callbacks** are
enabled for the namespace before starting the Outbound Connector.

## Create the Nexus endpoint

```bash
temporal operator nexus endpoint create --name slack-endpoint \
  --target-namespace connectors --target-task-queue nexus-connector-slack \
  --description-file ./endpoint-description.md
```

The dev server keeps endpoints in memory: create it again after every restart.

## Run the Outbound Connector

```bash
export SLACK_BOT_TOKEN=xoxb-...
go run ./cmd/outbound
```

The Outbound Connector polls task queue `nexus-connector-slack`.

## Verify the Outbound Connector is running

At startup the Outbound Connector checks the token with `auth.test` and connects to Temporal,
then logs its configuration (the token only as set), the team and bot user the token belongs to,
and what it will do:

```
Outbound Connector configuration (values marked "default" come from variables that aren't set):
  Slack
    SLACK_BOT_TOKEN  (set)
    team             Acme (T0123)
    bot user         my-app (U0456)
  Temporal
    namespace        connectors (default)
    address          localhost:7233 (default)
    payload codec    none: payloads go to Temporal as they are, unencrypted (set TEMPORAL_CODEC_ENDPOINT to encrypt them)
What the Outbound Connector will do:
  - Serve the SlackService Nexus service: each operation runs as a standalone activity that makes one Slack Web API call as the bot user.
  - Take Nexus requests on the task queue "nexus-connector-slack": point the Nexus endpoint at it.
  - Give each Slack call one attempt of up to 30s: nothing is retried.
  - Send streams to the team T0123 unless the caller sets recipientTeamId.
Starting worker on namespace "connectors", task queue "nexus-connector-slack"
```

If anything fails at startup — a bad or missing token, an unreachable Temporal server — the
Outbound Connector reports every problem together and exits:

```
The Outbound Connector can't start:
Invalid Outbound Connector configuration:
  - SLACK_BOT_TOKEN must be set to the Slack app's bot token (xoxb-...)
Failed to connect to Temporal:
  - failed reaching server: ... connection refused
```

Each check runs independently, so one run shows all problems rather than only the first.

A running call appears as a standalone activity in the Outbound Connector's namespace:

```bash
temporal activity list --namespace connectors
```

## Temporal Cloud

Set `TEMPORAL_ADDRESS` to your Cloud frontend, `TEMPORAL_API_KEY` to your Cloud API key (or use
mTLS with `TEMPORAL_TLS_CLIENT_CERT_PATH` / `TEMPORAL_TLS_CLIENT_KEY_PATH`), and `TEMPORAL_NAMESPACE` to your Cloud
namespace. Create the Nexus endpoint in the Cloud UI or with `tcld`, and allow the callers'
namespaces to call it. Confirm with Temporal that **standalone activities with completion
callbacks** are enabled for the namespace.
