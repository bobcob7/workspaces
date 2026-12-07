package runner

import (
	"errors"
	"io/fs"
	"syscall"
	"time"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/mcp"
	sessionapi "github.com/bobcob7/workspaces/internal/session"
)

// The states Files.State names, ADR 0063's. The daemon acts on them too.
const (
	StateStarting = "starting"
	StateWorking  = "working"
	StateIdle     = "idle"
	StateStopped  = "stopped"
	StateUnknown  = "unknown"
)

const (
	statusVersion = 1
	// startGrace is how long a run without status.json counts as starting.
	startGrace = 10 * time.Second
	// restartWindow is how long after a resume a dead runner counts as starting.
	restartWindow = 3 * time.Minute
	// startTolerance absorbs status.json's whole-second start times.
	startTolerance = time.Second
)

// Status is status.json (reference.md). Exit and ExitMessage are nil while
// the run is going; Verdict is nil until there is one.
type Status struct {
	Version          int                   `json:"version"`
	Session          string                `json:"session"`
	PID              int                   `json:"pid"`
	ProcessStartedAt time.Time             `json:"process_started_at"`
	State            string                `json:"state"`
	Step             int                   `json:"step"`
	MaxSteps         int                   `json:"max_steps"`
	Restarts         int                   `json:"restarts"`
	Usage            agent.Usage           `json:"usage"`
	MCP              []mcp.Status          `json:"mcp"`
	Exit             *string               `json:"exit"`
	ExitMessage      *string               `json:"exit_message"`
	Verdict          *string               `json:"verdict"`
	UpdatedAt        time.Time             `json:"updated_at"`
	Endpoint         string                `json:"endpoint"`
	Model            string                `json:"model"`
	EndpointChanges  int                   `json:"endpoint_changes"`
	Endpoints        []agent.EndpointUsage `json:"endpoints"`
	// The fields below are the claude-headless session's (design 5.3); the ws
	// runner leaves them empty, so its JSON is unchanged.
	Provider            string                  `json:"provider,omitzero"`
	Conversation        string                  `json:"conversation,omitzero"`
	ConversationStarted bool                    `json:"conversation_started,omitzero"`
	Detail              string                  `json:"detail,omitzero"`
	Pending             *sessionapi.Approval    `json:"pending,omitzero"`
	ProfileTokens       int                     `json:"profile_tokens,omitzero"`
	TokenSource         string                  `json:"token_source,omitzero"`
	ResetsAt            *time.Time              `json:"resets_at,omitzero"`
	Turns               int                     `json:"turns,omitzero"`
	CostUSD             float64                 `json:"cost_usd,omitzero"`
	ClaudeVersion       string                  `json:"claude_version,omitzero"`
	ChildPID            int                     `json:"child_pid,omitzero"`
	ChildStartedAt      time.Time               `json:"child_started_at,omitzero"`
	Interrupted         *sessionapi.Interrupted `json:"interrupted,omitzero"`
	// PermissionPolicy is the run's policy name (strict, auto, accept-edits,
	// bypass, ask), or the unknown name it failed on.
	PermissionPolicy string `json:"permission_policy,omitzero"`
}

// State is ADR 0063's state of the run in f: starting, working, idle,
// stopped or unknown (the status can't be read, or the process can't be told
// from gone). recordedAt is when the run was started; it decides
// starting against stopped while there is no status.json yet. It returns
// the live pid for working, else 0, and the status it read, if any.
func (f Files) State(now, recordedAt time.Time, procs processReader) (state string, pid int, st *Status) {
	status, err := f.ReadStatus()
	if isMissing(err) {
		return startingOrStopped(now.Sub(recordedAt) < startGrace), 0, nil
	}
	if err != nil {
		return StateUnknown, 0, nil
	}
	if status.Exit != nil {
		return StateIdle, 0, &status
	}
	start, err := procs.StartTime(status.PID)
	if err == nil && sameStart(start, status.ProcessStartedAt) {
		return StateWorking, status.PID, &status
	}
	if err == nil {
		return StateStopped, 0, &status
	}
	if !processGone(err) {
		// A permission, descriptor or parse failure says nothing about the
		// process: a live runner must not read as dead and be resumed.
		return StateUnknown, 0, &status
	}
	resumed := status.Restarts > 0 && now.Sub(status.UpdatedAt) < restartWindow
	return startingOrStopped(resumed), 0, &status
}

// processGone reports whether err from reading a start time means the process
// doesn't exist.
func processGone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH)
}

func startingOrStopped(starting bool) string {
	if starting {
		return StateStarting
	}
	return StateStopped
}

func sameStart(live, recorded time.Time) bool {
	diff := live.Sub(recorded)
	return diff < startTolerance && diff > -startTolerance
}
