package slackconnector

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/temporalio/nexus-connector-slack/nexus-connector-shared/settings"
)

// SLACK_BOT_TOKEN is required and must be a bot token; its value never appears in an error.
func TestBotToken(t *testing.T) {
	vals, err := Settings.Load(settings.Map{"SLACK_BOT_TOKEN": "xoxb-s3cret"})
	require.NoError(t, err)
	require.Equal(t, "xoxb-s3cret", BotToken.From(vals))

	for _, bad := range []string{"", "xoxp-s3cret", "xapp-s3cret", " xoxb-s3cret"} {
		_, err := Settings.Load(settings.Map{"SLACK_BOT_TOKEN": bad})
		require.Error(t, err, bad)
		require.Contains(t, err.Error(), "SLACK_BOT_TOKEN must", bad)
		require.NotContains(t, err.Error(), "s3cret", bad)
	}
}
