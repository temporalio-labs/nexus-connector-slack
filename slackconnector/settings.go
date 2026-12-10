package slackconnector

import (
	"errors"
	"strings"

	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/logging"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/settings"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/temporalclient"
)

// This file lists every environment variable the Outbound Connector reads, in the order the setup page
// (configui) and docs/setup.md show them. cmd/outbound loads the Outbound Connector's configuration through
// Settings, the setup page shows it, and `make docs` generates docs/setup.md's table from it. Add
// a new variable here only, with its help text and check, then run `make docs`.

// Settings is the Outbound Connector's process and every environment variable it reads.
var Settings = &settings.Program{
	ID:      "outbound",
	Name:    "Outbound Connector",
	Command: "go run ./cmd/outbound",
	Sections: []*settings.Section{
		{Title: "Slack", Variables: []*settings.Variable{BotToken.Variable}},
		settings.Temporal{
			Namespace: temporalclient.DefaultNamespace,
			NamespaceHelp: "The namespace the Outbound Connector runs in. The Nexus endpoint must target it and the task queue " +
				"`" + TaskQueue + "`. All connectors default to `" + temporalclient.DefaultNamespace + "` and are kept apart by " +
				"task queue, so a second Slack app's copy needs another namespace. `default` is an ordinary name.",
			Docs: "See [Temporal Cloud](#temporal-cloud).",
		}.Section(),
		logging.Section(),
		{Title: "Network", Variables: proxyVariables},
	},
}

// BotToken is SLACK_BOT_TOKEN: the Slack app's bot token, which every operation's Slack call
// uses. Read it with BotToken.From on the Values Settings.Load returns.
var BotToken = settings.Define(settings.Variable{
	Name:     "SLACK_BOT_TOKEN",
	Required: "yes",
	Default:  "none",
	Secret:   true,
	Help: "The Slack app's Bot User OAuth Token (`xoxb-...`), with the `chat:write` scope. The Outbound " +
		"Connector checks it with `auth.test` at startup. Set it only in the Outbound Connector's environment, " +
		"never on a command line or in a caller's input.",
	Docs: "See [Create a Slack app and bot token](#create-a-slack-app-and-bot-token).",
}, parseBotToken)

// parseBotToken checks SLACK_BOT_TOKEN's value: set, and a bot token. Its errors never quote the
// value.
func parseBotToken(v string) (string, error) {
	if v == "" {
		return "", errors.New("SLACK_BOT_TOKEN must be set to the Slack app's bot token (xoxb-...)")
	}
	if !strings.HasPrefix(v, "xoxb-") {
		return "", errors.New("SLACK_BOT_TOKEN must be the Slack app's bot token, which starts with xoxb- " +
			"(the Bot User OAuth Token under OAuth & Permissions), not a user or app-level token")
	}
	return v, nil
}

// proxyVariables are the proxy settings Go's net/http reads (http.ProxyFromEnvironment, which
// slack-go's default http.Client uses through http.DefaultTransport; Connect passes no client of its
// own) and gRPC reads for the connection to Temporal (its delegating resolver calls
// http.ProxyFromEnvironment for an https URL of the address, so it uses HTTPS_PROXY and NO_PROXY only).
var proxyVariables = []*settings.Variable{
	{
		Name: "HTTPS_PROXY", Default: "none", External: "slack-go's HTTP client and gRPC", Aliases: []string{"https_proxy"},
		Mask: settings.MaskURLPassword,
		Help: "The proxy for the Outbound Connector's Slack API calls and for its connection to Temporal, such as " +
			"`http://proxy.example:8080`, or `http://user:password@proxy.example:8080` for a proxy that asks for a " +
			"password.",
	},
	{
		Name: "HTTP_PROXY", Default: "none", External: "slack-go's HTTP client", Aliases: []string{"http_proxy"},
		Mask: settings.MaskURLPassword,
		Help: "The proxy for requests to `http` URLs, in the same form as `HTTPS_PROXY`. The Slack API is `https`, " +
			"so only a test's `http` Slack URL uses it; the connection to Temporal doesn't.",
	},
	{
		Name: "NO_PROXY", Default: "none", External: "slack-go's HTTP client and gRPC", Aliases: []string{"no_proxy"},
		Help: "Hosts reached without the proxies, for Slack calls and the connection to Temporal: a comma-separated " +
			"list of domains (each with its subdomains; with a leading `.`, subdomains only), IP addresses or CIDR " +
			"ranges, each optionally with a port, or `*` for every host.",
	},
}
