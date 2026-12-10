// Command starter posts one message to a Slack channel through the Outbound Connector, to check
// the setup. For testing only.
//
//	go run ./testcaller/starter -channel C0123
//
// It runs PostWorkflow with its own worker, connecting with the standard Temporal client
// configuration (the TEMPORAL_* environment variables and the temporal CLI's profile file). The
// namespace defaults to slack-testcaller. The Nexus endpoint is slack-endpoint.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/temporalio/nexus-connector-slack/testcaller"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/contrib/envconfig"
)

func main() {
	channel := flag.String("channel", "", "The channel ID (C...) to post in; the bot must be in it")
	text := flag.String("text", "Hello from Temporal", "The message")
	flag.Parse()
	if *channel == "" {
		fmt.Fprintln(os.Stderr, "Set -channel to a channel ID (C...) the bot is in")
		os.Exit(2)
	}
	if err := run(*channel, *text); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(channel, text string) error {
	opts, err := envconfig.LoadDefaultClientOptions()
	if err != nil {
		return fmt.Errorf("failed to load Temporal client configuration: %w", err)
	}
	if opts.Namespace == "" {
		opts.Namespace = testcaller.Namespace
	}
	c, err := client.Dial(opts)
	if err != nil {
		return fmt.Errorf("failed to connect to Temporal: %w", err)
	}
	defer c.Close()
	ts, err := testcaller.Post(context.Background(), c, channel, text)
	if err != nil {
		return fmt.Errorf("postMessage failed: %w", err)
	}
	fmt.Printf("Posted to %s: ts %s\n", channel, ts)
	return nil
}
