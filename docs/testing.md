# Testing

## Running tests

```bash
make test             # every test, including the end-to-end test
go test -short ./...  # skip the end-to-end test
```

No test needs a Slack token: they all run against `fakeslack`, an in-process fake of the Slack Web
API. The end-to-end test needs the `temporal` CLI on the PATH, and is skipped without it. It starts a
dev server and runs every operation through a Nexus endpoint, once in plaintext and once encrypted
(`TestEndToEnd_Encrypted`).

## Sample code

[`testcaller/workflow.go`](../testcaller/workflow.go) has `ReplyWorkflow`, which calls every
`SlackService` operation in turn, and `PostWorkflow`, which `testcaller/starter` runs to
[send a test message](setup.md#send-a-test-message). Copy from them to call the connector from Go;
[Usage](usage.md) explains the fields.

## Run it encrypted

To run the Outbound Connector with every payload encrypted, see
[Encryption: try it locally](encryption.md#try-it-locally).
