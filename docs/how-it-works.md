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

## Code structure

| Path | What it is |
|---|---|
| `slack.nexusrpc.yaml` | The contract. `generated/slackapi` is generated from it with `make generate`. |
| `generated/slackapi/` | Generated types: inputs, outputs, service definition. Never edit directly. |
| `slackconnector/` | The connector as a library: `Connect`, `Register`, activities, error mapping. `settings.go` lists every environment variable the Outbound Connector reads (`Settings`). |
| `cmd/outbound/` | The Outbound Connector's runnable process. |
| `configui/` | The setup page (`make configui`): `connector.go` lists the program and its Slack check; the page itself is in `nexus-connector-shared/configui`. It shows `slackconnector.Settings`, tests values (settings, Temporal, Slack's `auth.test` and the token's scopes) without changing any environment, and lists the `export` lines. Not part of the Outbound Connector. `configui/gendocs` writes `docs/setup.md`'s table (`make docs`). |
| `testcaller/` | Test only: `ReplyWorkflow` (calls every operation) and the end-to-end test. |
| `fakeslack/` | Test only: an `httptest` fake of the Slack Web API that records each request. |
| `nexus-connector-shared/` | Code every Go connector shares, the same in every Go connector repo; see its [README](../nexus-connector-shared/README.md). `settings` (declaring and reading environment variables; the only code that reads the environment), `temporalclient` (the Temporal client options), `codec` ([encryption](encryption.md)), `startup` (how the Outbound Connector starts), `report` (the startup report), `configui` (the setup page), and test helpers with the demo codec (`test/encryption`). It also has `deadline` and `nexussend`, which this repo doesn't use. |

## Key functions

### `Connect(ctx, token, opts...)`

Makes a slack-go client and calls `auth.test`, which checks the token and returns the bot's
team ID. That team ID becomes the default `recipientTeamId` for `startStream`. `opts` are
slack-go options; tests pass `slack.OptionAPIURL` to redirect calls to `fakeslack`.

### `Register(w, activities)`

Registers the `SlackService` Nexus service and all activities on the given worker. Each
operation calls `temporalnexus.StartActivity` to start its activity as a standalone activity,
with ID `slack-<Nexus request ID>` (so a retried start of the same operation reaches the same
activity), a 30-second start-to-close timeout, and `MaximumAttempts: 1`. The server completes
the Nexus operation through a completion callback when the activity finishes. There is no
handler workflow.

### Activities (`slackconnector/activities.go`)

One method per operation on `Activities`. Each converts the input to slack-go options and makes
one Slack Web API call:

- **Chunks** become slack-go's `MarkdownTextChunk` and `TaskUpdateChunk`.
- **Blocks** become `rawBlock`, a `slack.Block` that marshals as the caller's raw JSON,
  so they reach Slack unchanged rather than through slack-go's typed blocks (which drop
  unknown fields).
- **A view** is decoded into `ModalViewRequest` strictly, with its blocks as `rawBlock`s.
  Any field not in `ModalViewRequest` returns `InvalidRequest` before making a call.

### Error mapping (`slackconnector/errors.go`)

Maps slack-go's `SlackErrorResponse` (an `ok: false` answer) to a `SlackError`
`ApplicationError` whose details hold Slack's error string alone. Any other error is wrapped
with the method name. The token never appears in an error message.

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
- **Eight methods.** Only the calls the agent harness makes today. Files, reactions, reading
  history, `chat.postEphemeral`, plan updates, and block chunks in streams are not served.

## Changing the contract

Edit `slack.nexusrpc.yaml`, then:

```bash
make generate          # regenerates generated/slackapi and formats it
git add generated/slackapi
```

Commit `generated/slackapi` together with the contract change. CI fails if the generated code
is stale. Never edit generated code directly.

The `fqn` fields in the YAML pin the wire names for each service and operation; keep them
unchanged to avoid breaking callers.

Optional fields in the contract are pointers in Go. An open JSON object (blocks, view) is
`type: object` with `additionalProperties: true`, which nexgen 0.2.9 generates as a struct with
`AdditionalProperties map[string]json.RawMessage`.

For a new Slack method: add it to the contract, run `make generate`, add an activity method in
`slackconnector/activities.go`, register it in `Register`, add a case in
`fakeslack/fakeslack.go` so tests can answer it, and add test coverage in
`slackconnector/activities_test.go`. For any test that guards a fix, break the production code
and confirm the test fails with the expected message before marking it done.
