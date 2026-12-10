# Encryption

The Outbound Connector can encrypt every payload it sends to Temporal and decrypt every payload it
reads, so your data reaches Temporal, and Temporal Cloud, only encrypted. It uses a **payload
codec**, the standard Temporal mechanism: the same codec your own workers use, and the same codec
server the Temporal UI uses to show payloads decrypted.

With no codec set, payloads go to Temporal as they are. The startup report's `payload codec` line
says which.

## How it fits together

```
 your workflow ──encrypt──▶ Temporal ──▶ Outbound Connector ──decrypt──▶ Slack
 (codec)                    (ciphertext)  (same codec)
```

**Everything that reads or writes these payloads must use the same codec and keys**: your callers'
workers and the Outbound Connector, and the codec server behind the Temporal UI, if you want to
read payloads there. A worker without the codec can't decode what the others encrypted.

The Outbound Connector has to see plaintext to do its job: it sends your text, blocks and views to
Slack. Run it where you would run any code that handles the data.

## Turn it on

### With a codec server (no code)

Point the Outbound Connector at your codec server, the HTTP service that encodes and decodes
payloads for the Temporal UI and CLI:

```bash
export TEMPORAL_CODEC_ENDPOINT=https://codec.example.com
export TEMPORAL_CODEC_AUTH="Bearer <token>"     # if the server wants an Authorization header
```

Or set them in the temporal CLI's profile file, which the Outbound Connector reads like the CLI
does:

```toml
[profile.default.codec]
endpoint = "https://codec.example.com"
auth = "Bearer <token>"
```

The Outbound Connector sends each payload to `<endpoint>/encode` and `<endpoint>/decode`, with the
`X-Namespace` header set to its namespace, as the UI and CLI do, so a codec server that picks keys
by namespace works unchanged. The Outbound Connector holds no keys.

At startup the Outbound Connector encrypts a test payload and decrypts it again, and logs
`Payload codec works`. Until that works it waits, and starts the worker only once it does. An
endpoint that isn't an `http` or `https` URL stops it at once.

Each call to the codec server is an HTTP round trip, a few per operation. Run the codec server
close to the Outbound Connector.

### With a codec compiled in

This means building your own copy of the connector from source, and adding the file again when
you upgrade. Prefer a codec server unless your codec exists only as Go code.

If you would rather not run a codec server, build the Outbound Connector with your codec. Add a
file to the `codec` package, such as `nexus-connector-shared/codec/mycodec.go`:

```go
package codec

import "example.com/yourcompany/temporalcodec"

func init() { PayloadCodecs = append(PayloadCodecs, temporalcodec.New()) }
```

then build as usual (`go build -o bin/ ./cmd/outbound`). The startup log says
`encoded with 1 codec(s) compiled in`, and the same startup check runs. You can combine both: the
codec server's encoding runs first, then the compiled-in codecs.

## What is encrypted

| | Encrypted | Not encrypted |
|---|---|---|
| **Outbound Connector** | Each operation's input (channel, text, chunks, blocks, views, trigger IDs) and result (`ts`, `viewId`), and the activity input and result behind it. Errors it returns: their details, messages (an `InvalidRequest`'s can quote the input it refused) and stack traces. | The activity ID (`slack-<Nexus request ID>`: no message content). The endpoint, service and operation names. Each error's type (`SlackError`, `InvalidRequest`). |
| **Slack** | | Everything Slack receives: the Outbound Connector sends what the caller passed, decrypted, and Slack stores and shows it as usual. |

**Errors are encrypted too.** With a codec set, the Outbound Connector uses a failure converter that
encrypts each error's details, message and stack trace (`EncodeCommonAttributes`). Temporal then
stores the message as `Encoded failure`; the error's type (such as `InvalidRequest`) and whether it
is retryable stay readable, so callers can still branch on them. Your workers need the same failure
converter to read the messages: `temporal.NewDefaultFailureConverter` with your data converter and
`EncodeCommonAttributes: true` (`testcaller/e2e_test.go`'s `TestEndToEnd_Encrypted` shows how).
Without it, a worker sees `Encoded failure` as the message. A worker that encrypts errors reads
unencrypted ones as they are, so the two can be mixed.

## Try it locally

You can run the Outbound Connector encrypted against a local dev server with a demo codec,
AES-256-GCM with a key derived from a passphrase (`nexus-connector-shared/test/encryption`), and a
demo codec server that serves it (`nexus-connector-shared/test/encryption/codecserver`). They are
for testing only: a real codec gets its keys from a key management service.

1. Pick a passphrase and use it in every terminal below:

   ```bash
   export DEMO_ENCRYPTION_KEY="correct horse battery staple"
   ```

2. Start the demo codec server (its own terminal):

   ```bash
   go run ./nexus-connector-shared/test/encryption/codecserver     # serves http://localhost:8089
   ```

3. Start Temporal with the UI using it, instead of the command in
   [Setup](setup.md#local-dev-server):

   ```bash
   temporal server start-dev \
     --dynamic-config-value activity.enableCallbacks=true \
     --namespace connectors --namespace my-app \
     --ui-codec-endpoint http://localhost:8089
   ```

4. Create the endpoint and run the Outbound Connector as in [Setup](setup.md#create-the-nexus-endpoint),
   with this in its terminal too:

   ```bash
   export TEMPORAL_CODEC_ENDPOINT=http://localhost:8089
   ```

5. Give your caller's worker the same codec. In Go, for testing, the demo codec's data converter
   goes in its client options:

   ```go
   dc, err := encryption.DataConverter(encryption.Key()) // github.com/temporalio/nexus-connector-slack/nexus-connector-shared/test/encryption
   // handle err
   c, err := client.Dial(client.Options{Namespace: "my-app", DataConverter: dc})
   ```

6. See that Temporal holds only ciphertext. The UI shows payloads decrypted, through the codec
   server; the CLI, without it, shows what Temporal stores:

   ```bash
   temporal workflow show --namespace my-app --workflow-id <your workflow's ID> --output json | grep -m3 encoding
   ```

   Each payload's `encoding` is `binary/encrypted` (base64 in the output).

## Troubleshooting

See [Troubleshooting: Encryption](troubleshooting.md#encryption).
