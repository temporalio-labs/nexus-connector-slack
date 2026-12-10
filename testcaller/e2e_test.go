package testcaller_test

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/temporalio/nexus-connector-slack/fakeslack"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/temporalclient"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/test/codectest"
	"github.com/temporalio/nexus-connector-slack/slackconnector"
	"github.com/temporalio/nexus-connector-slack/testcaller"
	nexuspb "go.temporal.io/api/nexus/v1"
	"go.temporal.io/api/operatorservice/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
)

const connectorNamespace = "connectors"

// TestEndToEnd runs the Outbound Connector and the test caller in separate namespaces on a dev
// server, as the README describes, against a fake Slack, and calls every operation through the Nexus
// endpoint. It needs the temporal CLI on the PATH.
func TestEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	server := startTemporal(ctx, t)

	connectorClient := server.Client()
	fake := fakeslack.Start(t)
	activities, _, err := slackconnector.Connect(ctx, fakeslack.Token, fake.Options()...)
	require.NoError(t, err)
	connectorWorker := worker.New(connectorClient, slackconnector.TaskQueue, worker.Options{})
	slackconnector.Register(connectorWorker, activities)
	require.NoError(t, connectorWorker.Start())
	t.Cleanup(connectorWorker.Stop)

	callerClient, err := client.Dial(client.Options{HostPort: server.FrontendHostPort(), Namespace: testcaller.Namespace})
	require.NoError(t, err)
	t.Cleanup(callerClient.Close)
	callerWorker := worker.New(callerClient, testcaller.TaskQueue, worker.Options{})
	callerWorker.RegisterWorkflow(testcaller.ReplyWorkflow)
	callerWorker.RegisterWorkflow(testcaller.PostWorkflow) // Post's own worker shares the task queue
	require.NoError(t, callerWorker.Start())
	t.Cleanup(callerWorker.Stop)

	reply := func(t *testing.T, in testcaller.ReplyInput) (testcaller.ReplyOutput, error) {
		t.Helper()
		run, err := callerClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{TaskQueue: testcaller.TaskQueue}, testcaller.ReplyWorkflow, in)
		require.NoError(t, err)
		var out testcaller.ReplyOutput
		err = run.Get(ctx, &out)
		return out, err
	}
	in := testcaller.ReplyInput{Channel: "C1", ThreadTS: "1699999999.000001", TriggerID: "trig-1"}

	t.Run("every operation", func(t *testing.T) {
		out, err := reply(t, in)
		require.NoError(t, err)
		assert.Equal(t, fakeslack.ViewID, out.ViewID)

		var methods []string
		for _, c := range fake.Calls() {
			methods = append(methods, c.Method)
		}
		assert.Equal(t, []string{"auth.test", "assistant.threads.setStatus", "chat.startStream", "chat.appendStream",
			"chat.stopStream", "chat.postMessage", "chat.update", "chat.delete", "views.open"}, methods, "one call each, no retries")

		start := fake.CallsTo("chat.startStream")[0]
		assert.Equal(t, "1699999999.000001", start.Form.Get("thread_ts"))
		assert.Equal(t, fakeslack.TeamID, start.Form.Get("recipient_team_id"))
		assert.JSONEq(t, `[{"type":"markdown_text","text":"Looking"}]`, start.Form.Get("chunks"))
		assert.Equal(t, out.StreamTS, fake.CallsTo("chat.appendStream")[0].Form.Get("ts"), "appendStream got startStream's ts")
		assert.JSONEq(t, `[{"type":"task_update","id":"t1","title":"Search","status":"complete"}]`,
			fake.CallsTo("chat.appendStream")[0].Form.Get("chunks"))
		assert.Equal(t, out.StreamTS, fake.CallsTo("chat.stopStream")[0].Form.Get("ts"))
		assert.JSONEq(t, `[{"type":"section","text":{"type":"mrkdwn","text":"Run *shell*?"}}]`,
			fake.CallsTo("chat.postMessage")[0].Form.Get("blocks"))
		assert.Equal(t, out.PromptTS, fake.CallsTo("chat.update")[0].Form.Get("ts"), "updateMessage got postMessage's ts")
		assert.Equal(t, out.PromptTS, fake.CallsTo("chat.delete")[0].Form.Get("ts"))
		assert.Contains(t, fake.CallsTo("views.open")[0].JSON, `"trigger_id":"trig-1"`)
	})

	t.Run("the starter posts a message", func(t *testing.T) {
		before := len(fake.CallsTo("chat.postMessage"))
		ts, err := testcaller.Post(ctx, callerClient, "C9", "Hello from Temporal")
		require.NoError(t, err)
		require.NotEmpty(t, ts)
		posted := fake.CallsTo("chat.postMessage")
		require.Len(t, posted, before+1)
		assert.Equal(t, "C9", posted[before].Form.Get("channel"))
		assert.Equal(t, "Hello from Temporal", posted[before].Form.Get("text"))
	})

	t.Run("a Slack error reaches the caller, not retried", func(t *testing.T) {
		before := len(fake.CallsTo("chat.postMessage"))
		fake.FailNext("chat.postMessage", "channel_not_found")
		_, err := reply(t, in)
		var opErr *temporal.NexusOperationError
		require.ErrorAs(t, err, &opErr)
		var appErr *temporal.ApplicationError
		require.ErrorAs(t, err, &appErr)
		assert.Equal(t, slackconnector.ErrorTypeSlackError, appErr.Type())
		assert.Equal(t, "chat.postMessage: channel_not_found", appErr.Message())
		var slackErr string
		require.NoError(t, appErr.Details(&slackErr))
		assert.Equal(t, "channel_not_found", slackErr)
		assert.Len(t, fake.CallsTo("chat.postMessage"), before+1, "one attempt")
	})
}

// With encryption, the caller's operation inputs reach Temporal only encrypted. The Outbound
// Connector, with its client options from temporalclient.Options and TEMPORAL_CODEC_ENDPOINT set
// to the codec server, as at startup, decrypts them, Slack gets what the caller sent, and the
// activities' inputs and results it writes are encrypted too.
func TestEndToEnd_Encrypted(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	server := startTemporal(ctx, t)

	// The Outbound Connector, with the codec server set as it would be in its environment.
	opts, err := temporalclient.Options(codectest.Server(t))
	require.NoError(t, err)
	require.Equal(t, connectorNamespace, opts.Namespace)
	connectorClient, err := client.NewClientFromExisting(server.Client(), opts)
	require.NoError(t, err)
	t.Cleanup(connectorClient.Close)
	fake := fakeslack.Start(t)
	activities, _, err := slackconnector.Connect(ctx, fakeslack.Token, fake.Options()...)
	require.NoError(t, err)
	connectorWorker := worker.New(connectorClient, slackconnector.TaskQueue, worker.Options{})
	slackconnector.Register(connectorWorker, activities)
	require.NoError(t, connectorWorker.Start())
	t.Cleanup(connectorWorker.Stop)

	// The caller, encrypting with the same key.
	callerClient := codectest.WithDemoCodec(t, server.Client(), testcaller.Namespace)
	callerWorker := worker.New(callerClient, testcaller.TaskQueue, worker.Options{})
	callerWorker.RegisterWorkflow(testcaller.ReplyWorkflow)
	require.NoError(t, callerWorker.Start())
	t.Cleanup(callerWorker.Stop)

	const secret = "1699999999.000042"
	run, err := callerClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{TaskQueue: testcaller.TaskQueue}, testcaller.ReplyWorkflow,
		testcaller.ReplyInput{Channel: "C1", ThreadTS: secret, TriggerID: "trig-1"})
	require.NoError(t, err)
	var out testcaller.ReplyOutput
	require.NoError(t, run.Get(ctx, &out))
	assert.Equal(t, fakeslack.ViewID, out.ViewID)
	assert.Equal(t, secret, fake.CallsTo("chat.startStream")[0].Form.Get("thread_ts"), "Slack got the input decrypted")

	// In Temporal, every Nexus operation's input is ciphertext.
	history := callerClient.GetWorkflowHistory(ctx, run.GetID(), run.GetRunID(), false, 0)
	scheduled := 0
	for history.HasNext() {
		event, err := history.Next()
		require.NoError(t, err)
		if a := event.GetNexusOperationScheduledEventAttributes(); a != nil {
			scheduled++
			codectest.RequireEncrypted(t, a.GetInput(), secret)

			// And so are the activity's input and result, in the Outbound Connector's namespace.
			activity, err := server.Client().WorkflowService().DescribeActivityExecution(ctx, &workflowservice.DescribeActivityExecutionRequest{
				Namespace: connectorNamespace, ActivityId: "slack-" + a.GetRequestId(), IncludeInput: true, IncludeOutcome: true,
			})
			require.NoError(t, err)
			codectest.RequireEncrypted(t, activity.GetInput().GetPayloads()[0], secret)
			codectest.RequireEncrypted(t, activity.GetOutcome().GetResult().GetPayloads()[0], secret)
		}
	}
	require.Equal(t, 8, scheduled, "one Nexus operation per SlackService operation")
}

// startTemporal starts a dev server via the temporal CLI with the Outbound Connector's and the
// caller's namespaces, and creates the endpoint. It skips the test with -short or without the CLI.
func startTemporal(ctx context.Context, t *testing.T) *testsuite.DevServer {
	t.Helper()
	if testing.Short() {
		t.Skip("starts a dev server")
	}
	cli, err := exec.LookPath("temporal")
	if err != nil {
		t.Skip("the temporal CLI is not on the PATH")
	}
	server, err := testsuite.StartDevServer(ctx, testsuite.DevServerOptions{
		ExistingPath:  cli,
		ClientOptions: &client.Options{Namespace: connectorNamespace},
		ExtraArgs: []string{
			"--namespace", testcaller.Namespace,
			// The operations complete through standalone activities' callbacks.
			"--dynamic-config-value", "activity.enableCallbacks=true",
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, server.Stop()) })

	_, err = server.Client().OperatorService().CreateNexusEndpoint(ctx, &operatorservice.CreateNexusEndpointRequest{
		Spec: &nexuspb.EndpointSpec{
			Name: testcaller.EndpointName,
			Target: &nexuspb.EndpointTarget{Variant: &nexuspb.EndpointTarget_Worker_{Worker: &nexuspb.EndpointTarget_Worker{
				Namespace: connectorNamespace,
				TaskQueue: slackconnector.TaskQueue,
			}}},
		},
	})
	require.NoError(t, err)
	return server
}
