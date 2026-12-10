package agent

// SchemaVersion is the transcript schema version this package writes. A
// breaking change bumps it; adding a kind or a field does not (design §3.3).
const SchemaVersion = 1

// Transcript event kinds (design §3.2). Every writer spells a kind through
// these constants, so a kind is spelled once.
const (
	KindStart            = "start"
	KindUser             = "user"
	KindMessageIn        = "message_in"
	KindMessageOut       = "message_out"
	KindNotice           = "notice"
	KindRequest          = "request"
	KindResponse         = "response"
	KindToolResult       = "tool_result"
	KindPermissionDenied = "permission_denied"
	KindApprovalRequest  = "approval_request"
	KindApproval         = "approval"
	KindRetry            = "retry"
	KindUsage            = "usage"
	KindResult           = "result"
	KindStructuredResult = "structured_result"
	KindBlocked          = "blocked"
	KindInterrupted      = "interrupted"
	KindRestart          = "restart"
	KindExit             = "exit"
	KindCompaction       = "compaction"
	KindConfigWarning    = "config_warning"
	KindEndpointChanged  = "endpoint_changed"
	KindEndpointRejected = "endpoint_rejected"
	KindInvalidCall      = "invalid_call"
	KindNudge            = "nudge"
	KindTruncated        = "truncated"
)
