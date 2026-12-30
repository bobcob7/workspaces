package tools

import (
	"context"
	"errors"
	"strings"
)

// askedText is what ask answers: the message itself reaches the model through
// the run's inbox, so there is one delivery path.
const askedText = "A message arrived. It follows as a <ws-message>."

type askArgs struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

type sendArgs struct {
	Text string `json:"text"`
}

// mailTools are the tools that reach the person or the parent; none without a
// Mailer, and no ask unless the run may ask.
func mailTools(cfg *Config) []Tool {
	if cfg.Mailer == nil {
		return nil
	}
	var out []Tool
	if cfg.Asks {
		out = append(out, askTool(cfg))
	}
	return append(out, sendMessageTool(cfg))
}

// mailHint points a refused ws command to the mail tools the run has.
func mailHint(cfg *Config) string {
	switch {
	case cfg.Mailer == nil:
		return ""
	case cfg.Asks:
		return "; to ask or tell someone, use the ask or send_message tool"
	}
	return "; to tell someone, use the send_message tool"
}

func askTool(cfg *Config) Tool {
	options := field("array", "answers you expect; a free-text answer is still possible")
	options["items"] = map[string]any{"type": "string"}
	return Tool{
		Name:        "ask",
		Description: "Ask " + cfg.MailTo + " a question and wait until a message arrives. Call it by itself.",
		Parameters: objectSchema(map[string]map[string]any{
			"question": field("string", "the question, with what "+cfg.MailTo+" needs to answer it"),
			"options":  options,
		}, "question"),
		Call: typed(func(ctx context.Context, args askArgs) (Result, error) {
			if strings.TrimSpace(args.Question) == "" {
				return Result{}, errors.New("missing question")
			}
			waited, err := cfg.Mailer.Ask(ctx, args.Question, args.Options)
			if err != nil {
				return Result{Waited: waited}, err
			}
			return Result{Text: askedText, Waited: waited}, nil
		}),
	}
}

func sendMessageTool(cfg *Config) Tool {
	return Tool{
		Name:        "send_message",
		Description: "Tell " + cfg.MailTo + " something, without waiting for an answer.",
		Parameters:  objectSchema(map[string]map[string]any{"text": field("string", "the message")}, "text"),
		Call: typed(func(ctx context.Context, args sendArgs) (Result, error) {
			if strings.TrimSpace(args.Text) == "" {
				return Result{}, errors.New("missing text")
			}
			if err := cfg.Mailer.Send(ctx, args.Text); err != nil {
				return Result{}, err
			}
			return Result{Text: "sent"}, nil
		}),
	}
}
