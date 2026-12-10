# AGENTS.md

Instructions for AI agents that set up, run, call, and change this connector. README.md has the
full explanations; this file has what you need to act, and the mistakes to avoid.

## What this is

A Temporal connector for **one Slack app's bot token** (Go, module
`github.com/temporalio/nexus-connector-slack`). It serves the `SlackService` Nexus service behind a
Nexus endpoint. Each operation makes **one Slack Web API call** through slack-go v0.23.1: the calls
the agent harness's Slack connector makes today. Callers pass text, stream chunks, and Block Kit
JSON; building prompts, guides, forms, and timelines stays with the caller. It ships as one
program, the Outbound Connector (`cmd/outbound`).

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

Each operation is backed by a **standalone activity**, not a workflow: it calls
`temporalnexus.StartActivity`, and the server completes the Nexus operation through a completion
callback when the activity finishes.

## Requirements

- Go 1.26 or later, and Go SDK v1.50 or later (`temporalnexus.StartActivity`).
- Temporal Server 1.32 or later (Temporal CLI 1.9.1 or later for a local dev server), or Temporal
  Cloud. The Outbound Connector's namespace needs **standalone activities with completion
  callbacks**:
  - Dev server: `--dynamic-config-value activity.enableCallbacks=true`.
  - Without it, every call fails with `handler error (BAD_REQUEST)` and the Outbound Connector logs
    `completion callbacks are not enabled for this namespace`.
  - On Temporal Cloud, ask the user to confirm with Temporal that it is enabled for the namespace.
    Don't assume.
- A Slack bot token (`xoxb-...`) in `SLACK_BOT_TOKEN`, with the `chat:write` scope. `openView`
  needs no scope but a fresh `trigger_id`; `setThreadStatus` needs the app's Agents & AI Apps
  feature (docs/setup.md has the steps). If the user has no token, ask
  them to create one; don't invent one. Tests never need one.
- **Never print, log, or echo the token**, and don't pass it on a command line. Ask the user to
  export it in the Outbound Connector's terminal.

The Outbound Connector connects to Temporal like the `temporal` CLI, with `envconfig`:
`TEMPORAL_ADDRESS`, `TEMPORAL_NAMESPACE` (default `connectors`), `TEMPORAL_API_KEY`,
`TEMPORAL_TLS_*`, `TEMPORAL_PROFILE`, and the CLI's profile file. With none, `localhost:7233`.

`connectors` is used only when neither `TEMPORAL_NAMESPACE` nor the profile sets a namespace;
`TEMPORAL_NAMESPACE=default` uses `default`, so don't special-case that name. All Nexus connectors
default to `connectors` and are kept apart by task queue. This one's is the constant
`nexus-connector-slack`, so a second Slack app's copy needs another namespace.

## Run the Outbound Connector

1. **Start Temporal** (local):

   ```bash
   temporal server start-dev \
     --dynamic-config-value activity.enableCallbacks=true \
     --namespace connectors --namespace <callers' namespace>
   ```

   If the user already runs a dev server on port 7233, ask before stopping it.
2. **Create the Nexus endpoint** targeting the Outbound Connector's namespace and task queue
   `nexus-connector-slack` (`slackconnector.TaskQueue`):

   ```bash
   temporal operator nexus endpoint create --name slack-endpoint \
     --target-namespace connectors --target-task-queue nexus-connector-slack \
     --description-file ./endpoint-description.md
   ```

   The dev server keeps endpoints in memory: create it again after every restart. On Temporal
   Cloud, create it in the Cloud UI or with `tcld`, and allow the callers' namespaces to call it.
3. **Run the Outbound Connector**, with the token exported in the same terminal:

   ```bash
   go run ./cmd/outbound
   ```

   To work out and test the variables with the user, run `make configui` and have them open
   http://localhost:8090 (localhost only). Its Test checks every variable as startup does,
   connects to Temporal, checks the namespace and that an endpoint targets it and
   `nexus-connector-slack`, calls `auth.test` with the token (team, bot user), and names any scope
   the token lacks with the operations that need it. The user can type the token there instead of
   pasting it to you; it never comes back. It changes no environment; it lists the `export` lines.
   The full list of variables is in docs/setup.md, generated from `slackconnector/settings.go`.

## Call it

From a workflow, with a Nexus client for `SlackService` on the endpoint. Go callers use
`generated/slackapi`; `testcaller/workflow.go` (`ReplyWorkflow`) calls every operation and is the
example to copy. Other languages generate types from `slack.nexusrpc.yaml` with nexgen 0.2.9
(`go`, `python`, `typescript`, `java`; exact commands in docs/clients.md, and
`make clients` runs all four into `.build/clients/`).

```go
c := workflow.NewNexusClient("slack-endpoint", slackapi.SlackService.ServiceName)
var out slackapi.MessageOutput
err := c.ExecuteOperation(ctx, slackapi.SlackService.PostMessage, slackapi.PostMessageInput{
    Channel: "C0123", Text: new("hello"),
}, workflow.NexusOperationOptions{ScheduleToCloseTimeout: time.Minute}).Get(ctx, &out)
```

- Fields are camelCase (`threadTs`, `recipientUserId`, `markdownText`, `loadingMessages`,
  `triggerId`). `channel` is a channel ID (`C...`, `D...`), not a name.
- `chunks`: `{"type": "markdownText", "text": ...}` or `{"type": "taskUpdate", "id", "title",
  "status": "inProgress" | "complete" | "error", "details", "output"}`. Fields from the other type
  are refused with `InvalidRequest`.
- `blocks` (array of Block Kit blocks) and `view` (a modal) are Slack's JSON, sent unchanged. A
  view field outside slack-go's `ModalViewRequest` (`type`, `title`, `blocks`, `close`, `submit`,
  `private_metadata`, `callback_id`, `clear_on_close`, `notify_on_close`, `external_id`) is
  refused.
- `recipientTeamId` defaults to the bot's team, from `auth.test` at startup.

## Encryption

To keep data from reaching Temporal unencrypted, set `TEMPORAL_CODEC_ENDPOINT` (and
`TEMPORAL_CODEC_AUTH` if needed) on the Outbound Connector to the user's payload codec server, or
build it with a codec appended to `codec.PayloadCodecs` in an `init`. The callers' workers must use
the same codec and keys. The Outbound Connector checks the codec at startup and waits for it. What
reaches Slack is not encrypted by it. Errors are encrypted too (details, message, stack trace; the
type stays readable), so callers need the same failure converter (`EncodeCommonAttributes: true`)
to read them.
`docs/encryption.md` has the setup, what is and isn't encrypted, and how to try it locally
(`DEMO_ENCRYPTION_KEY`, `go run ./nexus-connector-shared/test/encryption/codecserver`).

## Rules that break things when ignored

- **Nothing is retried.** Each call gets one attempt of 30 seconds (`MaximumAttempts: 1`), as in
  the harness. A 429, 5xx, or network error fails the operation. This is a known gap; richer
  retry, timeout, and rate-limit handling like the other connectors' is planned. Don't add retries
  to `postMessage` or `startStream` without idempotency: a retry after a lost response posts a
  second message.
- **The bot must be in the channel** (`chat:write`), or Slack answers `not_in_channel`.
- **A `trigger_id` expires about 3 seconds after the click.** Call `openView` right away, or Slack
  answers `expired_trigger_id`.
- **`loadingMessages` can't contain commas**: slack-go joins them with commas.
- **Text is sent unescaped**: `<`, `>` and `&` are Slack's formatting syntax.

## Check it is working

- The Outbound Connector logs its startup report, `Outbound Connector configuration ...`: a Slack
  section (`SLACK_BOT_TOKEN` only as set, the `team <name> (<T...>)` and `bot user <name>
  (<U...>)` from `auth.test`), a Temporal section (namespace, address, payload codec), and what it
  will do. With a codec set, then `Payload codec works` once it does (until then a `WARN Can't use
  the payload codec yet` every 5 seconds). Then `msg="Starting worker" namespace=connectors
  taskQueue=nexus-connector-slack`, and one `msg="Slack call"` line per call (operation, method,
  channel, `outcome`: `ok` or Slack's error). `LOG_LEVEL` and `LOG_FORMAT` set the level and
  `text`/`json`, as the `temporal` CLI's flags.
  If anything fails at startup, the Outbound Connector reports every problem together and exits
  with `The Outbound Connector can't start:`, listing each under its category (`Invalid Outbound
  Connector configuration:`, `Failed to connect to Slack:`, `Failed to connect to Temporal:`).
  Each check runs independently so one run reveals all problems.
- To send a test message: `TEMPORAL_NAMESPACE=<callers' namespace> go run ./testcaller/starter
  -channel <C...>` (the bot must be in the channel); it prints the message's `ts`.
- A call is a standalone activity in the Outbound Connector's namespace with ID
  `slack-<Nexus request ID>`: `temporal activity list --namespace connectors`, then
  `temporal activity describe --namespace connectors --activity-id <id>` for its failure.
- A caller that never progresses usually means no worker is polling the caller's own task queue,
  or the endpoint doesn't exist (dev server restarted) or targets the wrong namespace or task
  queue.

## Errors

| Type | Cause | Fix |
|---|---|---|
| `SlackError` | Slack answered `ok: false`. Message `<method>: <error>`, such as `chat.postMessage: channel_not_found`; details hold the error string alone. | Per Slack's error: `not_in_channel` (invite the bot), `missing_scope` (add the scope, reinstall the app), `invalid_auth` (fix the token, restart), `channel_not_found`, `message_not_found`, `expired_trigger_id`. |
| `InvalidRequest` | Input the contract allows but the connector can't send (chunk fields, a comma in a loading message, an unknown view field). Nothing sent. | Fix the input. |
| other | Network error, or an HTTP error such as 429 or 5xx. Not retried. | Retry in the caller if the call is safe to repeat. |

Input that breaks the contract (unknown field, missing `channel`, unlisted enum value) fails before
the operation runs: a `PayloadValidationError` when a generated caller encodes it, or a
`BAD_REQUEST` handler error for raw JSON.

## Changing the code

### Commands

```bash
make generate        # regenerate generated/slackapi from slack.nexusrpc.yaml (downloads the pinned nexgen into .build/)
make clients         # generate Go, Python, TypeScript and Java callers into .build/clients/ (not committed)
make docs            # regenerate docs/setup.md's table of environment variables from slackconnector/settings.go
make configui        # serve the setup page on http://localhost:8090
make test            # go test -race; includes testcaller's end-to-end test, which needs the temporal CLI
go test -short ./... # skip the end-to-end test
go test ./slackconnector -run TestSlackErrors -v
make ci              # vet, workflowcheck, lint, test
```

Check slack-go's source under `$(go env GOMODCACHE)/github.com/slack-go/slack@v0.23.1` rather than
memory: which form field each option sets, and which methods send JSON (`views.open`) rather than
a form.

### Rules for changes

- The contract is `slack.nexusrpc.yaml`. After editing it, run `make generate` and commit
  `generated/slackapi`; CI fails if it is stale. Never edit generated code. The `fqn`s pin the wire
  names; keep them. Optional fields are pointers. An open JSON object (blocks, view) is
  `type: object` with `additionalProperties: true`, which nexgen 0.2.9 generates as a struct with
  `AdditionalProperties map[string]json.RawMessage`.
- **A new environment variable goes in `slackconnector/settings.go` only**: a `settings.Define`
  with its help, default, required and check, added to a section of `Settings`; read it with
  `.From(vals)` on what `Settings.Load` returns. Then run `make docs`; a test fails while
  docs/setup.md is stale. Never read the environment directly (`os.Getenv`, `os.LookupEnv`,
  `os.Environ`, ...): only `nexus-connector-shared/settings/env.go` may, and its
  `nobypass_test.go` fails otherwise.
- Add a new setting to the startup report too (`startupReport` in `cmd/outbound/main.go`, built
  with `report.Format` and `report.Env`). The report never shows the token, only that it is set.
- A new operation needs its bot token scopes in `operationScopes` in `configui/connector.go`, so
  the setup page checks them; a test fails until it is listed.
- One operation, one activity, one Slack call. Behavior matches the harness's: no retries, 30s.
- Send blocks as `rawBlock`, never through slack-go's typed blocks, which drop fields they don't
  know.
- The token must never reach an error, a log, or a caller; nor may message text or blocks reach a
  log (`called` in `activities.go` logs each call). Don't enable slack-go's debug logging,
  which prints requests.
- A new Slack method the fake doesn't answer needs a case in `fakeslack`.
- For a test that guards a fix, break the code and confirm the test fails before calling it done.
  Existing tests were checked this way: the namespace default, the team default, task status mapping, the comma check,
  strict view decoding, raw blocks, `SlackError` mapping, chunk field checks, and (end to end) a
  missing operation.
- **`nexus-connector-shared/` is the same in every Go connector repo** (apart from the module path).
  Never edit it here for Slack alone. Change it only for something every connector needs, then
  copy it to the other repos with the create-nexus-connector skill's `scripts/sync-shared.sh` and
  run `make ci` in each. Code about Slack never goes there. Its
  [README](nexus-connector-shared/README.md) lists the packages.

### How the code works

- `slackconnector/slack.go`: `TaskQueue`; `Connect` (slack-go client, `auth.test`, the bot's team
  ID); `activityOptions` (ID `slack-<request ID>`, StartToClose 30s, `MaximumAttempts: 1`);
  `operation`, which makes each Nexus operation start its activity; `Register`.
- `slackconnector/activities.go`: one method per operation on `Activities`; `withChunks` and
  `streamChunk` (contract chunks to slack-go's); `rawBlock` and `rawBlocks`; `modalView` (strict
  decode into `ModalViewRequest`, blocks raw).
- `slackconnector/errors.go`: `ErrorTypeSlackError`, `ErrorTypeInvalidRequest`; `slackError` maps
  slack-go's `SlackErrorResponse`.
- `slackconnector/settings.go`: `Settings`, every variable the Outbound Connector reads, in
  sections; `BotToken` (`SLACK_BOT_TOKEN`, secret, required, must start `xoxb-`). The Temporal
  section's namespace default is `temporalclient.DefaultNamespace`.
- `cmd/outbound`: `checkAll(settings.OS(), dial, connect)`: `startup.New`, `Config` for
  `Settings.Load` (the token), `Add("Failed to connect to Slack", ...)` for `Connect`, then
  `Temporal()` (`temporalclient.Options`, then the injected dial). `main` then exits on
  `Problems()`, logs `startupReport` (`report.Format`), waits in `Ready` (the payload codec), and
  runs `worker.New` on `TaskQueue`, `Register`.
- `nexus-connector-shared/` (the same in every Go connector repo; see its README):
  - `startup`: `New`, `Config(err)`, `Add`, `Temporal()`, `Problems()` (every problem in one
    error), and `Ready(ctx, waits...)`, which waits for the payload codec first. `ErrStopped`
    means interrupted while waiting: stop quietly.
  - `temporalclient.Options(env)`: envconfig from env (TEMPORAL_* and the profile file),
    namespace defaulting to `connectors`, then `codec.Apply`. `Section` is the report's Temporal
    section.
  - `codec`: `Apply(env, &opts)` wraps the data converter in `PayloadCodecs` (compiled in) and a
    remote codec for `TEMPORAL_CODEC_ENDPOINT` or the profile's codec section, with `X-Namespace`
    and `TEMPORAL_CODEC_AUTH`. Not envconfig's `IncludeRemoteCodec`, which sends the namespace
    before the `connectors` default applies. `WaitAtStartup` round-trips a test payload (`Check`)
    until it works; `Describe` is the report's `payload codec` line. `ErrUnchanged`: a codec that
    encodes nothing.
  - `report`: `Format`, `Section`, `Setting`, `Env` (marks defaults) for the startup report.
  - `logging`: `LOG_LEVEL` and `LOG_FORMAT` (`Section()`, in `Settings`; `ReportSection` for the
    report), `New`, and `Install`, which main calls first; `startup.Temporal` gives the default
    logger to the Temporal client.
  - `settings`: `Program` (sections of `Variable`s and `Family`s), `Load(env)` (every problem at
    once), `Define`/`Typed`, `Env` (`OS()` or `Map`), and `Markdown` for the docs table.
  - `configui`: the setup page; `test/codectest` and `test/configuitest`: test helpers;
    `test/encryption`: the demo AES-GCM codec (`DEMO_ENCRYPTION_KEY`) and `codecserver`. Nothing
    outside the encrypted end-to-end test uses it (the starter doesn't encrypt).
    `deadline` and `nexussend` are unused here.
- `configui/`: the setup page, never imported by the Outbound Connector. The page is
  `nexus-connector-shared/configui`; this repo's `main.go` runs it and `connector.go` has this
  repo's program and `checkSlack` (`auth.test` with the page's token, then the `X-OAuth-Scopes`
  header against `operationScopes`). A test runs against a `settings.Map` with the page's values;
  nothing calls `os.Setenv`. External variables (the proxies) come from the process's environment
  only: the page shows them read-only, masked, and `/api/test` refuses them; it also shows what the
  Temporal profile file sets, and the Temporal check says which profile it read. configui makes no
  Slack client of its own (`TestNoOwnClient`): only `slackconnector.Connect`. `gendocs/` writes
  docs/setup.md's table.
- `fakeslack/` (test only): an `httptest` Slack that records each call's method, form or JSON
  body; `FailNext` (an `ok: false` answer), `FaultNext` (an HTTP status) and `SetScopes`
  (auth.test's `X-OAuth-Scopes`).
- `testcaller/` (test only): `ReplyWorkflow`, the end-to-end test, and `starter` (`PostWorkflow`
  through `Post`, with its own worker).

### Tests

- `slackconnector/activities_test.go`: each activity in the SDK's activity test environment
  against `fakeslack`, asserting the exact fields slack-go sends, the returned `ts` or view ID,
  `SlackError` for every method, HTTP errors, and input refused before sending.
- `slackconnector/contract_test.go`: the generated types' validation.
- `slackconnector/settings_test.go`: the namespace (`connectors` when unset, `default` when set to
  it) and the token's check.
- `cmd/outbound/main_test.go`: a bad token, or one Slack refuses, and a Temporal failure reported
  together; the startup report (the token only as set, team, bot user).
- `nexus-connector-shared/`: its own tests; `settings/nobypass_test.go` fails on a direct
  environment read outside `nexus-connector-shared/settings/env.go`.
- `configui/`: the settings JSON (the token only as set or not), the Settings check matching
  startup, the Slack check against `fakeslack` (team, missing scopes, `invalid_auth`, the token
  never returned), the Temporal check against a dev server, and `TestNoOwnClient`.
  `configui/gendocs` fails if docs/setup.md is stale.
- `testcaller/e2e_test.go`: a dev server via the `temporal` CLI (skipped without it or with
  `-short`), the Outbound Connector and caller in separate namespaces, every operation through the
  endpoint, and a `SlackError` reaching the caller. `TestEndToEnd_Encrypted`: the caller with the
  demo codec, the Outbound Connector with a codec server; every operation's input in the caller's
  history and every activity's input and result are `binary/encrypted`.
