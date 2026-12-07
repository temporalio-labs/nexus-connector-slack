package slackconnector

import (
	"errors"
	"fmt"

	"github.com/slack-go/slack"
	"go.temporal.io/sdk/temporal"
)

// Error types. A failure from Slack's answer, or from a request the connector can't send, is an
// ApplicationError with one of these as its type; callers find it with errors.As. Other failures
// (network errors, HTTP errors such as a 429 or a 5xx) are returned as the SDK makes them from
// the Go error. No failure is retried: each activity has one attempt.
const (
	// ErrorTypeSlackError: Slack answered ok:false. The message is "<method>: <Slack's error>",
	// such as "chat.postMessage: channel_not_found", and the details hold Slack's error string
	// alone.
	ErrorTypeSlackError = "SlackError"
	// ErrorTypeInvalidRequest: the input is valid against the contract but can't be sent, such as
	// a markdownText chunk without text, or a view field slack-go doesn't send.
	ErrorTypeInvalidRequest = "InvalidRequest"
)

// slackError turns an error from a slack-go call to method into the error the caller sees. Slack's
// ok:false answers become SlackError ApplicationErrors; anything else is wrapped with the method.
// slack-go sends the token in the request body or the Authorization header, never in the URL, so
// no error has it.
func slackError(method string, err error) error {
	var resp slack.SlackErrorResponse
	if errors.As(err, &resp) {
		return temporal.NewApplicationErrorWithOptions(method+": "+resp.Err, ErrorTypeSlackError,
			temporal.ApplicationErrorOptions{NonRetryable: true, Details: []any{resp.Err}})
	}
	return fmt.Errorf("%s: %w", method, err)
}

// invalidRequest is the error for input the connector can't turn into a Slack call.
func invalidRequest(err error) error {
	return temporal.NewApplicationErrorWithOptions(err.Error(), ErrorTypeInvalidRequest,
		temporal.ApplicationErrorOptions{NonRetryable: true})
}
