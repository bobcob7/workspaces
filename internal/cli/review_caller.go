package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/review/record"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// claudeCodeEnv is the variable Claude Code sets in each shell it starts.
const claudeCodeEnv = "CLAUDECODE"

// Why a call counts as an agent's.
const (
	reasonAgentWorkspaceEnv = agentWorkspaceEnv + " is set"
	reasonClaudeCodeEnv     = claudeCodeEnv + " is set"
	reasonAgentDirectory    = "the working directory is in an agent's workspace"
	reasonUnreadableSession = "the workspace's session record can't be read"
)

// reviewCaller is who runs a ws review command (ADR 0099).
type reviewCaller struct {
	agent bool
	// workspace is the agent's workspace id, or empty when it has none.
	workspace string
	// reason is why the call counts as an agent's, or empty for a person.
	reason string
}

// because ends a refusal of an agent with why it counts as one. It is empty
// for a person.
func (c reviewCaller) because() string {
	if !c.agent {
		return ""
	}
	return " (this call counts as an agent's: " + c.reason + ")"
}

// findReviewCaller says whether a person or an agent runs this command. It
// guards against mistakes: a process can hide what it is.
func (a *App) findReviewCaller(ctx context.Context) (reviewCaller, error) {
	if a.environment != "" {
		return reviewCaller{}, nil
	}
	if id := envValue(a.environ, agentWorkspaceEnv); id != "" {
		return reviewCaller{agent: true, workspace: id, reason: reasonAgentWorkspaceEnv}, nil
	}
	if envValue(a.environ, claudeCodeEnv) != "" {
		enclosing, err := a.enclosingOr("")
		if err != nil {
			return reviewCaller{}, err
		}
		return reviewCaller{agent: true, workspace: enclosing, reason: reasonClaudeCodeEnv}, nil
	}
	enclosing, err := a.enclosingOr("")
	if err != nil {
		return reviewCaller{}, err
	}
	if enclosing == "" {
		return reviewCaller{}, nil
	}
	listing, err := a.lifetime.List(ctx)
	if err != nil {
		return reviewCaller{}, fmt.Errorf("listing sessions: %w", err)
	}
	for i := range listing.Workspaces {
		e := &listing.Workspaces[i]
		if e.Workspace.ID != enclosing {
			continue
		}
		// It may be an agent's, so it never counts as a person's.
		if e.RecordUnreadable {
			return reviewCaller{agent: true, workspace: enclosing, reason: reasonUnreadableSession}, nil
		}
		if e.Session != nil && e.Session.Kind == lifetime.KindAgent {
			return reviewCaller{agent: true, workspace: enclosing, reason: reasonAgentDirectory}, nil
		}
	}
	return reviewCaller{}, nil
}

// inReviewWorkspace is the id of the review workspace that holds the working
// directory, or empty.
func (a *App) inReviewWorkspace() (string, error) {
	dir, err := a.getwd()
	if err != nil {
		return "", fmt.Errorf("finding the working directory: %w", err)
	}
	ws, err := a.workspaces.Containing(dir)
	if errors.Is(err, workspace.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	_, err = record.Read(record.Path(a.paths.State, ws.ID))
	if errors.Is(err, record.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading the review record: %w", err)
	}
	return ws.ID, nil
}
