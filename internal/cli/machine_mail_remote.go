package cli

import (
	"github.com/bobcob7/workspaces/internal/mail"
)

// remoteMailBy is who a mirrored message's receipt names.
const remoteMailBy = "environment"

// toOtherEnvironment reports whether e is a message from a workspace of this
// machine that is waiting to be appended on another environment's log.
func toOtherEnvironment(e *mail.Entry) bool {
	return e.State == mail.StateQueued && e.To.Environment != "" && e.From.Environment == "" && e.From.Kind == mail.PartyAgent
}
