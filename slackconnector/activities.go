package slackconnector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/slack-go/slack"
	"github.com/temporalio/nexus-connector-slack/clients/go/slackapi"
	"go.temporal.io/sdk/activity"
)

// Each activity makes one Slack Web API call, with the slack-go method the agent harness uses.

// StartStream calls chat.startStream. recipientTeamId defaults to the bot's team.
func (a *Activities) StartStream(ctx context.Context, in slackapi.StartStreamInput) (slackapi.MessageOutput, error) {
	var opts []slack.MsgOption
	if in.ThreadTs != nil {
		opts = append(opts, slack.MsgOptionTS(*in.ThreadTs))
	}
	if in.RecipientUserID != nil {
		opts = append(opts, slack.MsgOptionRecipientUserID(*in.RecipientUserID))
	}
	team := a.teamID
	if in.RecipientTeamID != nil {
		team = *in.RecipientTeamID
	}
	if team != "" {
		opts = append(opts, slack.MsgOptionRecipientTeamID(team))
	}
	if in.TaskDisplayMode != nil {
		opts = append(opts, slack.MsgOptionTaskDisplayMode(slack.TaskDisplayMode(*in.TaskDisplayMode)))
	}
	opts, err := withChunks(opts, in.Chunks)
	if err != nil {
		return slackapi.MessageOutput{}, err
	}
	_, ts, err := a.client.StartStreamContext(ctx, in.Channel, opts...)
	if err := called(ctx, "startStream", "chat.startStream", in.Channel, err); err != nil {
		return slackapi.MessageOutput{}, err
	}
	return slackapi.MessageOutput{Ts: ts}, nil
}

// AppendStream calls chat.appendStream.
func (a *Activities) AppendStream(ctx context.Context, in slackapi.AppendStreamInput) (slackapi.EmptyOutput, error) {
	opts, err := withChunks(nil, in.Chunks)
	if err != nil {
		return slackapi.EmptyOutput{}, err
	}
	_, _, err = a.client.AppendStreamContext(ctx, in.Channel, in.Ts, opts...)
	if err := called(ctx, "appendStream", "chat.appendStream", in.Channel, err); err != nil {
		return slackapi.EmptyOutput{}, err
	}
	return slackapi.EmptyOutput{}, nil
}

// StopStream calls chat.stopStream.
func (a *Activities) StopStream(ctx context.Context, in slackapi.StopStreamInput) (slackapi.EmptyOutput, error) {
	opts, err := withChunks(nil, in.Chunks)
	if err != nil {
		return slackapi.EmptyOutput{}, err
	}
	_, _, err = a.client.StopStreamContext(ctx, in.Channel, in.Ts, opts...)
	if err := called(ctx, "stopStream", "chat.stopStream", in.Channel, err); err != nil {
		return slackapi.EmptyOutput{}, err
	}
	return slackapi.EmptyOutput{}, nil
}

// PostMessage calls chat.postMessage. The text is sent unescaped.
func (a *Activities) PostMessage(ctx context.Context, in slackapi.PostMessageInput) (slackapi.MessageOutput, error) {
	var opts []slack.MsgOption
	if in.Text != nil {
		opts = append(opts, slack.MsgOptionText(*in.Text, false))
	}
	if in.Blocks != nil {
		blocks, err := rawBlocks(in.Blocks)
		if err != nil {
			return slackapi.MessageOutput{}, err
		}
		opts = append(opts, slack.MsgOptionBlocks(blocks...))
	}
	if in.ThreadTs != nil {
		opts = append(opts, slack.MsgOptionTS(*in.ThreadTs))
	}
	_, ts, err := a.client.PostMessageContext(ctx, in.Channel, opts...)
	if err := called(ctx, "postMessage", "chat.postMessage", in.Channel, err); err != nil {
		return slackapi.MessageOutput{}, err
	}
	return slackapi.MessageOutput{Ts: ts}, nil
}

// UpdateMessage calls chat.update. The text is sent unescaped.
func (a *Activities) UpdateMessage(ctx context.Context, in slackapi.UpdateMessageInput) (slackapi.EmptyOutput, error) {
	var opts []slack.MsgOption
	if in.Text != nil {
		opts = append(opts, slack.MsgOptionText(*in.Text, false))
	}
	if in.MarkdownText != nil {
		opts = append(opts, slack.MsgOptionMarkdownText(*in.MarkdownText))
	}
	if in.Blocks != nil {
		blocks, err := rawBlocks(in.Blocks)
		if err != nil {
			return slackapi.EmptyOutput{}, err
		}
		opts = append(opts, slack.MsgOptionBlocks(blocks...))
	}
	_, _, _, err := a.client.UpdateMessageContext(ctx, in.Channel, in.Ts, opts...)
	if err := called(ctx, "updateMessage", "chat.update", in.Channel, err); err != nil {
		return slackapi.EmptyOutput{}, err
	}
	return slackapi.EmptyOutput{}, nil
}

// DeleteMessage calls chat.delete.
func (a *Activities) DeleteMessage(ctx context.Context, in slackapi.DeleteMessageInput) (slackapi.EmptyOutput, error) {
	_, _, err := a.client.DeleteMessageContext(ctx, in.Channel, in.Ts)
	if err := called(ctx, "deleteMessage", "chat.delete", in.Channel, err); err != nil {
		return slackapi.EmptyOutput{}, err
	}
	return slackapi.EmptyOutput{}, nil
}

// SetThreadStatus calls assistant.threads.setStatus. slack-go joins loadingMessages with commas,
// so a message with a comma in it is refused rather than split.
func (a *Activities) SetThreadStatus(ctx context.Context, in slackapi.SetThreadStatusInput) (slackapi.EmptyOutput, error) {
	for _, m := range in.LoadingMessages {
		if strings.Contains(m, ",") {
			return slackapi.EmptyOutput{}, invalidRequest(fmt.Errorf("loading message %q has a comma, which would split it in two", m))
		}
	}
	err := a.client.SetAssistantThreadsStatusContext(ctx, slack.AssistantThreadsSetStatusParameters{
		ChannelID:       in.Channel,
		ThreadTS:        in.ThreadTs,
		Status:          in.Status,
		LoadingMessages: in.LoadingMessages,
	})
	if err := called(ctx, "setThreadStatus", "assistant.threads.setStatus", in.Channel, err); err != nil {
		return slackapi.EmptyOutput{}, err
	}
	return slackapi.EmptyOutput{}, nil
}

// OpenView calls views.open.
func (a *Activities) OpenView(ctx context.Context, in slackapi.OpenViewInput) (slackapi.OpenViewOutput, error) {
	view, err := modalView(in.View)
	if err != nil {
		return slackapi.OpenViewOutput{}, invalidRequest(err)
	}
	resp, err := a.client.OpenViewContext(ctx, in.TriggerID, view)
	if err := called(ctx, "openView", "views.open", "", err); err != nil {
		return slackapi.OpenViewOutput{}, err
	}
	return slackapi.OpenViewOutput{ViewID: resp.ID}, nil
}

// called logs the Slack call method that operation made: one INFO line, with the channel (none for
// views.open) and the outcome, "ok" or Slack's error string, through the activity's logger. It
// never logs the token, the text, or the blocks. It returns the error the caller gets, from
// slackError, or nil.
func called(ctx context.Context, operation, method, channel string, err error) error {
	attrs := []any{"operation", operation, "method", method}
	if channel != "" {
		attrs = append(attrs, "channel", channel)
	}
	var resp slack.SlackErrorResponse
	switch {
	case err == nil:
		attrs = append(attrs, "outcome", "ok")
	case errors.As(err, &resp):
		attrs = append(attrs, "outcome", resp.Err)
	default:
		attrs = append(attrs, "outcome", "failed", "error", err.Error())
	}
	activity.GetLogger(ctx).Info("Slack call", attrs...)
	if err != nil {
		return slackError(method, err)
	}
	return nil
}

// withChunks adds chunks to opts as slack-go's chunks option, if there are any.
func withChunks(opts []slack.MsgOption, chunks []slackapi.StreamChunk) ([]slack.MsgOption, error) {
	if len(chunks) == 0 {
		return opts, nil
	}
	out := make([]slack.StreamChunk, 0, len(chunks))
	for i, c := range chunks {
		sc, err := streamChunk(c)
		if err != nil {
			return nil, invalidRequest(fmt.Errorf("chunks[%d]: %w", i, err))
		}
		out = append(out, sc)
	}
	return append(opts, slack.MsgOptionChunks(out...)), nil
}

// streamChunk converts a contract chunk to slack-go's. A field the chunk's type doesn't use is an
// error, since Slack would ignore it.
func streamChunk(c slackapi.StreamChunk) (slack.StreamChunk, error) {
	switch c.Type {
	case slackapi.StreamChunkTypeMarkdownText:
		if c.Text == nil {
			return nil, errors.New("a markdownText chunk needs text")
		}
		if c.ID != nil || c.Title != nil || c.Status != nil || c.Details != nil || c.Output != nil {
			return nil, errors.New("a markdownText chunk has only text")
		}
		return slack.NewMarkdownTextChunk(*c.Text), nil
	case slackapi.StreamChunkTypeTaskUpdate:
		if c.ID == nil || c.Title == nil {
			return nil, errors.New("a taskUpdate chunk needs id and title")
		}
		if c.Text != nil {
			return nil, errors.New("a taskUpdate chunk has no text")
		}
		card := slack.NewTaskUpdateChunk(*c.ID, *c.Title)
		if c.Status != nil {
			switch *c.Status {
			case slackapi.StreamChunkStatusInProgress:
				card.Status = slack.TaskCardStatusInProgress
			case slackapi.StreamChunkStatusComplete:
				card.Status = slack.TaskCardStatusComplete
			case slackapi.StreamChunkStatusError:
				card.Status = slack.TaskCardStatusError
			default: // the contract allows no other status; leave Slack's default
			}
		}
		if c.Details != nil {
			card.Details = *c.Details
		}
		if c.Output != nil {
			card.Output = *c.Output
		}
		return card, nil
	}
	return nil, fmt.Errorf("unknown chunk type %q", c.Type)
}

// rawBlock is one Block Kit block as the caller's JSON. slack-go marshals blocks with
// encoding/json, so it is sent to Slack unchanged, without slack-go's typed blocks dropping fields
// they don't know.
type rawBlock json.RawMessage

func (rawBlock) BlockType() slack.MessageBlockType { return "" }
func (rawBlock) ID() string                        { return "" }

// MarshalJSON returns the block's JSON as it is.
func (b rawBlock) MarshalJSON() ([]byte, error) { return b, nil }

// rawBlocks converts contract blocks to blocks slack-go sends unchanged. An empty list stays empty,
// so chat.update clears the message's blocks.
func rawBlocks(blocks []slackapi.Block) ([]slack.Block, error) {
	out := make([]slack.Block, 0, len(blocks))
	for i, b := range blocks {
		raw, err := json.Marshal(b)
		if err != nil {
			return nil, invalidRequest(fmt.Errorf("blocks[%d]: %w", i, err))
		}
		out = append(out, rawBlock(raw))
	}
	return out, nil
}

// modalView converts the caller's view JSON to slack-go's ModalViewRequest, the type views.open
// takes. Its blocks are sent unchanged. A field ModalViewRequest doesn't have is an error, since
// slack-go would drop it.
func modalView(v slackapi.View) (slack.ModalViewRequest, error) {
	fields := make(map[string]json.RawMessage, len(v.AdditionalProperties))
	for k, val := range v.AdditionalProperties {
		fields[k] = val
	}
	var blocks []json.RawMessage
	if raw, ok := fields["blocks"]; ok {
		if err := json.Unmarshal(raw, &blocks); err != nil {
			return slack.ModalViewRequest{}, fmt.Errorf("view.blocks must be an array of blocks: %w", err)
		}
		delete(fields, "blocks")
	}
	rest, err := json.Marshal(fields)
	if err != nil {
		return slack.ModalViewRequest{}, fmt.Errorf("view: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(rest))
	dec.DisallowUnknownFields()
	var view slack.ModalViewRequest
	if err := dec.Decode(&view); err != nil {
		return slack.ModalViewRequest{}, fmt.Errorf("view: %w", err)
	}
	view.Blocks.BlockSet = make([]slack.Block, 0, len(blocks))
	for _, b := range blocks {
		view.Blocks.BlockSet = append(view.Blocks.BlockSet, rawBlock(b))
	}
	return view, nil
}
