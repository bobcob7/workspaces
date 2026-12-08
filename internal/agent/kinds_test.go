package agent

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKinds(t *testing.T) {
	t.Parallel()
	t.Run("every kind of design section 3.2 is spelled as the design says", func(t *testing.T) {
		pairs := []struct{ got, want string }{
			{KindStart, "start"},
			{KindUser, "user"},
			{KindMessageIn, "message_in"},
			{KindMessageOut, "message_out"},
			{KindNotice, "notice"},
			{KindRequest, "request"},
			{KindResponse, "response"},
			{KindToolResult, "tool_result"},
			{KindPermissionDenied, "permission_denied"},
			{KindApprovalRequest, "approval_request"},
			{KindApproval, "approval"},
			{KindRetry, "retry"},
			{KindUsage, "usage"},
			{KindResult, "result"},
			{KindStructuredResult, "structured_result"},
			{KindBlocked, "blocked"},
			{KindInterrupted, "interrupted"},
			{KindRestart, "restart"},
			{KindExit, "exit"},
			{KindCompaction, "compaction"},
			{KindConfigWarning, "config_warning"},
			{KindEndpointChanged, "endpoint_changed"},
			{KindEndpointRejected, "endpoint_rejected"},
			{KindInvalidCall, "invalid_call"},
			{KindNudge, "nudge"},
			{KindTruncated, "truncated"},
		}
		seen := map[string]bool{}
		for _, p := range pairs {
			assert.Equal(t, p.want, p.got)
			assert.False(t, seen[p.got], "duplicate kind %q", p.got)
			seen[p.got] = true
		}
	})
	t.Run("schema version is 1", func(t *testing.T) {
		assert.Equal(t, 1, SchemaVersion)
	})
}
