package mailapi

// ReportRequest is Mail.Report: a note ws writes for the person about a
// workspace (notifications design §7, §10 and §11). Type is what happened:
// ItemLoopBlocked (Title, Body and Loop), ItemBlockedAction (Blocked) or
// ItemUntrusted (Untrusted). The service writes the message's From and To.
type ReportRequest struct {
	Caller Caller `json:"caller"`
	Type   string `json:"type"`
	Title  string `json:"title,omitempty"`
	Body   string `json:"body,omitempty"`
	Loop   string `json:"loop,omitempty"`

	Blocked   *Blocked   `json:"blocked,omitempty"`
	Untrusted *Untrusted `json:"untrusted,omitempty"`
}

// Blocked is an action Claude Code's reviewer blocked, as its PermissionDenied
// hook saw it. Command is the Bash command, or for another tool its input as
// JSON. Subagent is whether the hook's input named an agent_id.
type Blocked struct {
	Tool      string `json:"tool"`
	Command   string `json:"command"`
	Reason    string `json:"reason,omitempty"`
	Session   string `json:"session,omitempty"`
	ToolUseID string `json:"tool_use_id,omitempty"`
	Subagent  bool   `json:"subagent,omitempty"`
}

// Untrusted is a folder ws could not trust, or with Resolved, one it since
// has. Workspace names whose it is when the person reports; a workspace that
// reports leaves it empty or names itself.
type Untrusted struct {
	Workspace string `json:"workspace,omitempty"`
	Directory string `json:"directory,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Resolved  bool   `json:"resolved,omitempty"`
}

// AllowRequest is Mail.Allow: the person approves the blocked action of item
// ID. SHA256 is the hex hash of the command the person was shown.
type AllowRequest struct {
	Caller Caller `json:"caller"`
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
}
