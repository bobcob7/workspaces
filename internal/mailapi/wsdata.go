package mailapi

// WSData is the data of a message ws wrote to the person (notifications design
// §7). Every writer marshals it and the feed reads it, so the JSON names are
// written once. Type is one of ItemLoopBlocked, ItemBlockedAction and
// ItemUntrusted, and says which other members are set.
type WSData struct {
	Type string `json:"type"`
	Loop string `json:"loop,omitzero"`
	Tool string `json:"tool,omitzero"`
	// Command is normally empty: a blocked command is the message's body, as
	// it may not fit in the data once it is escaped.
	Command       string `json:"command,omitzero"`
	CommandSHA256 string `json:"command_sha256,omitzero"`
	Session       string `json:"session,omitzero"`
	Reason        string `json:"reason,omitzero"`
	Allow         bool   `json:"allow,omitzero"`
	AllowRefused  string `json:"allow_refused,omitzero"`
	Directory     string `json:"directory,omitzero"`
}
