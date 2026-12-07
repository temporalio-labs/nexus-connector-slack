# Testing

## Running tests

```bash
make test             # go test -race -count=1 ./...; includes the end-to-end test
go test -short ./...  # skip the end-to-end test
go test ./slackconnector -run TestSlackErrors -v  # run one suite with verbose output
```

The end-to-end test needs the `temporal` CLI on the PATH. It is skipped automatically when
the CLI isn't found, or when `-short` is passed.

No Slack credentials are needed for any test: all tests run against
[`fakeslack`](#fakeslack), an in-process fake of the Slack Web API.

> **Note:** No real-Slack test workflow exists yet because there are no test credentials. The
> end-to-end test exercises every operation through `fakeslack` instead.

## Test suites

### `slackconnector/activities_test.go`

Runs each activity in the Go SDK's activity test environment against `fakeslack`. Checks:

- The exact form fields (or JSON body, for `views.open`) that slack-go sends.
- The returned `ts` or view ID.
- Error mapping for `ok: false` from every Slack method.
- That an HTTP error doesn't become a `SlackError` and doesn't carry the token.
- That input refused before sending (bad chunks, comma in loading message, unknown view field)
  returns `InvalidRequest` without making a Slack call.

### `slackconnector/contract_test.go`

Checks that the generated types in `generated/slackapi`:

- Refuse unknown fields.
- Refuse missing required fields.
- Refuse unlisted enum values.
- Accept any members in a `Block` (open object).

### `slackconnector/settings_test.go`

The namespace (`connectors` when neither `TEMPORAL_NAMESPACE` nor the profile file sets one,
`default` when set to it), and `SLACK_BOT_TOKEN`'s check: required, an `xoxb-` bot token, and
never quoted in an error.

### `cmd/outbound/main_test.go`

That startup reports a bad token, or one Slack refuses, and a failed Temporal connection together,
without the token; and that the startup report shows the token only as set, the team and bot
user, the Temporal section, and what the Outbound Connector will do.

### `nexus-connector-shared/`

The shared code's own tests, the same in every Go connector repo. `settings/nobypass_test.go`
parses every non-test Go file in the repo and fails on a direct environment read (`os.Getenv`,
`os.LookupEnv`, `os.Environ`, ...) outside `nexus-connector-shared/settings/env.go`.

### `configui/main_test.go` and `configui/gendocs`

The setup page: the settings JSON (every variable in order, the token only as set or not), the
Settings check matching startup's error, the Slack check against `fakeslack` (team and bot user with
the page's token or a kept one, missing scopes named with their operations, `invalid_auth`, the
token never returned), every operation having its scopes listed, the Temporal check against a dev
server (skipped with `-short`), and that the page makes no Slack client of its own. The page's
generic checks (Host and JSON, bad test requests) are tested in `nexus-connector-shared/configui`.
`configui/gendocs` fails while docs/setup.md's table is out of date: run `make docs`.

### `testcaller/e2e_test.go`

Starts a local dev server via the `temporal` CLI (skipped without it, or with `-short`), creates
the Nexus endpoint, then runs the Outbound Connector and the caller worker in separate namespaces.
Exercises:

- Every operation (`setThreadStatus`, `startStream`, `appendStream`, `stopStream`,
  `postMessage`, `updateMessage`, `deleteMessage`, `views.open`) once, end to end.
- A `channel_not_found` Slack error propagating to the caller as a `NexusOperationError` with a
  `SlackError` `ApplicationError`, with exactly one Slack call (no retries).

`TestEndToEnd_Encrypted` runs every operation with the caller encrypting with the demo codec and the
Outbound Connector using a codec server (its client options from `temporalclient.Options`, as at
startup). Slack gets the input decrypted; every Nexus operation's input in the caller's history, and
every activity's input and result in the Outbound Connector's namespace, is `binary/encrypted`
without the plaintext.

## testcaller/

[`testcaller/workflow.go`](../testcaller/workflow.go) defines `ReplyWorkflow`, a workflow that
calls every `SlackService` operation in sequence. It is test-only code (not part of the
connector library) and serves as the reference example for calling the connector from Go. See
[docs/usage.md](usage.md) for the relevant code snippets.

## fakeslack

[`fakeslack/fakeslack.go`](../fakeslack/fakeslack.go) is an `httptest` fake of the Slack Web API.
It records each call's method and form or JSON body, provides `FailNext` to return an `ok: false`
answer for a named method, `FaultNext` to return an HTTP error status, and `SetScopes` to set
the `X-OAuth-Scopes` header `auth.test` answers with (`chat:write` by default). Tests pass
`fake.Options()` to `slackconnector.Connect` to point slack-go at the fake instead of Slack.

## Run it encrypted

To run the Outbound Connector with every payload encrypted, see
[Encryption: try it locally](encryption.md#try-it-locally).

## Generated code staleness check

CI runs `make generate` and fails if `generated/slackapi` differs from what is committed:

```bash
make generate
git diff generated/
```

This catches edits to `slack.nexusrpc.yaml` that weren't followed by `make generate`. See
[docs/how-it-works.md](how-it-works.md#changing-the-contract) for the full workflow.
