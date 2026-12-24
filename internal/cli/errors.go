package cli

import (
	"errors"
	"fmt"
)

// Exit codes from ADR 0016. Adding one, or moving an error code to another,
// needs a new ADR.
const (
	exitOK       = 0
	exitFailed   = 1
	exitUsage    = 2
	exitNotFound = 3
	exitRefused  = 4
)

// errorCode names a failure in --json error output (ADR 0016). Codes are only
// ever added.
type errorCode string

const (
	codeFetchFailed       errorCode = "fetch_failed"
	codeCloneFailed       errorCode = "clone_failed"
	codeGitFailed         errorCode = "git_failed"
	codeClaudeMissing     errorCode = "claude_missing"
	codeClaudeUntrusted   errorCode = "claude_untrusted"
	codeClaudeSignedOut   errorCode = "claude_signed_out"
	codeClaudeFailed      errorCode = "claude_failed"
	codeClaudeTooOld      errorCode = "claude_too_old"
	codeSessionDialogOpen errorCode = "session_dialog_open"
	codeInternal          errorCode = "internal"
	codeConfigInvalid     errorCode = "config_invalid"
	codeUsage             errorCode = "usage"
	codeSpecInvalid       errorCode = "spec_invalid"
	codeNameInvalid       errorCode = "name_invalid"
	codeRepoNotFound      errorCode = "repo_not_found"
	codeRepoAmbiguous     errorCode = "repo_ambiguous"
	codeRefNotFound       errorCode = "ref_not_found"
	codeWorkspaceNotFound errorCode = "workspace_not_found"
	codeWorkspaceExists   errorCode = "workspace_exists"
	codeShellRunning      errorCode = "shell_running"
	codeWorkspaceBusy     errorCode = "workspace_busy"
	codeSessionMismatch   errorCode = "session_mismatch"
	// Review codes from ADR 0039.
	codeReviewInvalid      errorCode = "review_invalid"
	codeReviewUnverifiable errorCode = "review_unverifiable"
	codeProfileUnknown     errorCode = "profile_unknown"
	codeReviewNotFound     errorCode = "review_not_found"
	codeReviewTimeout      errorCode = "review_timeout"
	codeGhMissing          errorCode = "gh_missing"
	codeGhAuth             errorCode = "gh_auth"
	codePRNotFound         errorCode = "pr_not_found"
	// From ADR 0098: a pull request URL that doesn't parse, and a host that
	// isn't in the configured hosts.
	codePRURLInvalid      errorCode = "pr_url_invalid"
	codeHostNotConfigured errorCode = "host_not_configured"
	// From ADR 0040.
	codeFindingNotFound errorCode = "finding_not_found"
	// From ADR 0042.
	codeProfileInvalid errorCode = "profile_invalid"
	codeProfileExists  errorCode = "profile_exists"
	codeProfileBuiltin errorCode = "profile_builtin"
	// From ADR 0044.
	codeChildKept errorCode = "child_kept"
	// From ADR 0046.
	codeOutsideWorkspace errorCode = "outside_workspace"
	codeNotDescendant    errorCode = "not_descendant"
	// From ADR 0048.
	codeLoopInvalid  errorCode = "loop_invalid"
	codeLoopNotFound errorCode = "loop_not_found"
	codeLoopExists   errorCode = "loop_exists"
	// From ADR 0049.
	codeLoopSkipped      errorCode = "loop_skipped"
	codeLoopScriptFailed errorCode = "loop_script_failed"
	// Machine codes from ADR 0050.
	codeResultInvalid errorCode = "result_invalid"
	// From the agent-comms design §5.2: result data that disagrees with the
	// verdict, or is over the limit.
	codeResultMismatch  errorCode = "result_mismatch"
	codeMessageTooLarge errorCode = "message_too_large"
	codeChildFailed     errorCode = "child_failed"
	codeWaitTimeout     errorCode = "wait_timeout"
	// codeChildInput is a child with an open question or approval request to
	// the caller, which ws machine wait returns on (design §6.3).
	codeChildInput  errorCode = "child_input"
	codeRoleInvalid errorCode = "role_invalid"
	codeRoleUnknown errorCode = "role_unknown"
	codeRoleExists  errorCode = "role_exists"
	codeRoleBuiltin errorCode = "role_builtin"
	// From ADR 0054.
	codeConfigKeyUnknown   errorCode = "config_key_unknown"
	codeConfigValueInvalid errorCode = "config_value_invalid"
	codeConfigUneditable   errorCode = "config_uneditable"
	// From ADR 0056.
	codeMemoryInvalid  errorCode = "memory_invalid"
	codeMemoryNotFound errorCode = "memory_not_found"
	codeMemoryConflict errorCode = "memory_conflict"
	codeMemoryFull     errorCode = "memory_full"
	codeNotLoopRun     errorCode = "not_loop_run"
	// From ADR 0077.
	codeProgressInvalid errorCode = "progress_invalid"
	// From ADR 0068.
	codeDaemonUnavailable errorCode = "daemon_unavailable"
	codeDaemonRunning     errorCode = "daemon_running"
	// From ADR 0064: a runner's preflight and start.
	codeEndpointUnknown     errorCode = "endpoint_unknown"
	codeEndpointUnreachable errorCode = "endpoint_unreachable"
	codeModelNotServed      errorCode = "model_not_served"
	codeModelWithoutTools   errorCode = "model_without_tools"
	codeRunnerFailed        errorCode = "runner_failed"
	codeRunnerStarting      errorCode = "runner_starting"
	codeRunnerStateUnknown  errorCode = "runner_state_unknown"
	// From ADRs 0072 and 0075.
	codeEnvironmentUnknown errorCode = "environment_unknown" // exit 3
	codeEnvironmentExists  errorCode = "environment_exists"  // exit 4
	codeEnrollmentFailed   errorCode = "enrollment_failed"   // exit 1
	codeEnrollmentUsed     errorCode = "enrollment_used"     // exit 4
	codeCAInUse            errorCode = "ca_in_use"           // exit 4
	// From ADR 0072 (PR 3).
	codeEnvironmentOffline    errorCode = "environment_offline"      // exit 1
	codeEnvironmentOutdated   errorCode = "environment_outdated"     // exit 1
	codeEnvironmentMismatch   errorCode = "environment_mismatch"     // exit 4
	codeEnvironmentOutOfScope errorCode = "environment_out_of_scope" // exit 4 (ADR 0082)
	// From PR 4 (ADR 0074).
	codeTerminalLimit errorCode = "terminal_limit" // exit 4
	// From ADR 0080.
	codeOperationLimited errorCode = "operation_limited" // exit 1
	// ADR 0078: artifacts.
	codeArtifactInvalid     errorCode = "artifact_invalid"     // exit 2
	codeArtifactUnknown     errorCode = "artifact_unknown"     // exit 3
	codeArtifactConflict    errorCode = "artifact_conflict"    // exit 4
	codeArtifactFull        errorCode = "artifact_full"        // exit 4
	codeArtifactForbidden   errorCode = "artifact_forbidden"   // exit 4
	codeArtifactUnreachable errorCode = "artifact_unreachable" // exit 1
	// ADR 0079: comment anchors.
	codeAnchorNotFound errorCode = "anchor_not_found" // exit 3
	// ADR 0081: the environment runs an OS the feature isn't built for yet.
	codePlatformUnsupported errorCode = "platform_unsupported" // exit 1
	// ADR 0088: the wiki.
	codeWikiInvalid     errorCode = "wiki_invalid"     // exit 2
	codeWikiUnknown     errorCode = "wiki_unknown"     // exit 3
	codeWikiForbidden   errorCode = "wiki_forbidden"   // exit 4
	codeWikiUnreachable errorCode = "wiki_unreachable" // exit 1
	codeWikiExists      errorCode = "wiki_exists"      // exit 4
	codeWikiConflict    errorCode = "wiki_conflict"    // exit 4
	codeWikiFull        errorCode = "wiki_full"        // exit 4
	// agent-comms design §8.1: the mailbox verbs.
	codeNotInTree       errorCode = "not_in_tree"      // exit 4
	codeNoParent        errorCode = "no_parent"        // exit 4
	codeCallerMismatch  errorCode = "caller_mismatch"  // exit 4
	codeRateLimited     errorCode = "rate_limited"     // exit 1
	codeTooManyOpen     errorCode = "too_many_open"    // exit 4
	codeMailboxFull     errorCode = "mailbox_full"     // exit 4
	codeNoMessage       errorCode = "no_message"       // exit 3
	codeAlreadyAnswered errorCode = "already_answered" // exit 4
	codeNotAQuestion    errorCode = "not_a_question"   // exit 4
	codeWrongDirection  errorCode = "wrong_direction"  // exit 2
	codePersonOnly      errorCode = "person_only"      // exit 4
	// Notifications design §7: messages to the person.
	codeUseParent         errorCode = "use_parent"         // exit 4
	codeLoopRun           errorCode = "loop_run"           // exit 4
	codePersonUnavailable errorCode = "person_unavailable" // exit 4
	// ADR 0099: a final review before its draft.
	codeDraftRequired errorCode = "draft_required" // exit 2
)

// shellExitError is ws shell's result once its shell has exited with a non-zero
// status: ws exits with that status, not an exit code from ADR 0016's
// table, and prints nothing more.
type shellExitError struct {
	status int
}

func (e *shellExitError) Error() string {
	return fmt.Sprintf("the shell exited with status %d", e.status)
}

// cliError is a failure that carries its error code and optional details
// for --json output.
type cliError struct {
	code    errorCode
	err     error
	details map[string]any
	// reported means the command already reported the failure in its
	// result, so only the exit code is left to set (ADR 0016).
	reported bool
}

func (e *cliError) Error() string {
	return e.err.Error()
}

func (e *cliError) Unwrap() error {
	return e.err
}

func (e *cliError) exitCode() int {
	return e.code.exitCode()
}

// exitCode lists every code, so the exhaustive linter flags a new code that
// hasn't been given an exit code.
func (c errorCode) exitCode() int {
	switch c {
	case codeFetchFailed, codeCloneFailed, codeGitFailed, codeClaudeMissing,
		codeClaudeUntrusted, codeClaudeSignedOut, codeClaudeFailed, codeClaudeTooOld, codeSessionDialogOpen, codeInternal, codeConfigInvalid,
		codeReviewInvalid, codeReviewUnverifiable, codeReviewTimeout, codeGhMissing, codeGhAuth,
		codeLoopScriptFailed, codeChildFailed, codeChildInput, codeWaitTimeout, codeConfigUneditable, codeDaemonUnavailable,
		codeEndpointUnreachable, codeModelWithoutTools, codeRunnerFailed, codeRunnerStarting, codeRunnerStateUnknown, codeEnrollmentFailed,
		codeEnvironmentOffline, codeEnvironmentOutdated, codeOperationLimited, codeArtifactUnreachable, codePlatformUnsupported, codeWikiUnreachable, codeRateLimited:
		return exitFailed
	case codeUsage, codeSpecInvalid, codeNameInvalid, codeProfileUnknown, codeProfileInvalid, codeOutsideWorkspace,
		codeLoopInvalid, codeResultInvalid, codeResultMismatch, codeMessageTooLarge, codeRoleInvalid, codeConfigKeyUnknown, codeConfigValueInvalid,
		codeMemoryInvalid, codeProgressInvalid, codeArtifactInvalid, codeWikiInvalid, codeWrongDirection, codeDraftRequired, codePRURLInvalid:
		return exitUsage
	case codeRepoNotFound, codeRepoAmbiguous, codeRefNotFound, codeWorkspaceNotFound,
		codeReviewNotFound, codePRNotFound, codeFindingNotFound, codeLoopNotFound, codeRoleUnknown,
		codeMemoryNotFound, codeEndpointUnknown, codeModelNotServed, codeEnvironmentUnknown, codeArtifactUnknown,
		codeAnchorNotFound, codeWikiUnknown, codeNoMessage, codeHostNotConfigured:
		return exitNotFound
	case codeWorkspaceExists, codeShellRunning, codeWorkspaceBusy, codeSessionMismatch,
		codeProfileExists, codeProfileBuiltin, codeChildKept, codeNotDescendant, codeLoopExists,
		codeLoopSkipped, codeRoleExists, codeRoleBuiltin, codeMemoryConflict, codeMemoryFull, codeNotLoopRun,
		codeDaemonRunning, codeEnvironmentExists, codeEnrollmentUsed, codeCAInUse, codeEnvironmentMismatch, codeTerminalLimit,
		codeArtifactConflict, codeArtifactFull, codeArtifactForbidden, codeEnvironmentOutOfScope, codeWikiForbidden,
		codeWikiExists, codeWikiConflict, codeWikiFull, codeNotInTree, codeNoParent, codeCallerMismatch, codeTooManyOpen,
		codeMailboxFull, codeAlreadyAnswered, codeNotAQuestion, codePersonOnly,
		codeUseParent, codeLoopRun, codePersonUnavailable:
		return exitRefused
	}
	return exitFailed
}

// known reports whether c is one of ws's error codes, as opposed to a code a
// newer remote ws answered with.
func (c errorCode) known() bool {
	switch c {
	case codeFetchFailed, codeCloneFailed, codeGitFailed, codeClaudeMissing, codeClaudeUntrusted, codeClaudeSignedOut,
		codeClaudeFailed, codeClaudeTooOld, codeSessionDialogOpen, codeInternal, codeConfigInvalid, codeUsage, codeSpecInvalid, codeNameInvalid,
		codeRepoNotFound, codeRepoAmbiguous, codeRefNotFound, codeWorkspaceNotFound, codeWorkspaceExists,
		codeShellRunning, codeWorkspaceBusy, codeSessionMismatch, codeReviewInvalid, codeReviewUnverifiable,
		codeProfileUnknown, codeReviewNotFound, codeReviewTimeout, codeGhMissing, codeGhAuth,
		codePRNotFound, codeFindingNotFound, codeProfileInvalid, codeProfileExists, codeProfileBuiltin,
		codeChildKept, codeOutsideWorkspace, codeNotDescendant, codeLoopInvalid, codeLoopNotFound,
		codeLoopExists, codeLoopSkipped, codeLoopScriptFailed, codeResultInvalid, codeResultMismatch, codeMessageTooLarge, codeChildFailed, codeChildInput,
		codeWaitTimeout, codeRoleInvalid, codeRoleUnknown, codeRoleExists, codeRoleBuiltin,
		codeConfigKeyUnknown, codeConfigValueInvalid, codeConfigUneditable, codeMemoryInvalid,
		codeMemoryNotFound, codeMemoryConflict, codeMemoryFull, codeNotLoopRun, codeDaemonUnavailable,
		codeDaemonRunning, codeEndpointUnknown, codeEndpointUnreachable, codeModelNotServed,
		codeModelWithoutTools, codeRunnerFailed, codeRunnerStarting, codeRunnerStateUnknown, codeEnvironmentUnknown, codeEnvironmentExists,
		codeEnrollmentFailed, codeEnrollmentUsed, codeCAInUse, codeEnvironmentOffline,
		codeEnvironmentOutdated, codeEnvironmentMismatch, codeTerminalLimit, codeProgressInvalid, codeOperationLimited,
		codeArtifactInvalid, codeArtifactUnknown, codeArtifactConflict, codeArtifactFull, codeArtifactForbidden,
		codeArtifactUnreachable, codeAnchorNotFound, codePlatformUnsupported, codeEnvironmentOutOfScope,
		codeWikiInvalid, codeWikiUnknown, codeWikiForbidden, codeWikiUnreachable,
		codeWikiExists, codeWikiConflict, codeWikiFull, codeNotInTree, codeNoParent, codeCallerMismatch, codeRateLimited,
		codeTooManyOpen, codeMailboxFull, codeNoMessage, codeAlreadyAnswered, codeNotAQuestion, codeWrongDirection, codePersonOnly, codeDraftRequired, codePRURLInvalid, codeHostNotConfigured,
		codeUseParent, codeLoopRun, codePersonUnavailable:
		return true
	}
	return false
}

func newError(code errorCode, err error) *cliError {
	return &cliError{code: code, err: err}
}

func usageErrorf(format string, args ...any) *cliError {
	return newError(codeUsage, fmt.Errorf(format, args...))
}

// asCLIError gives every error a code: errors that already have one keep
// it, anything else is internal.
func asCLIError(err error) *cliError {
	if ce, ok := errors.AsType[*cliError](err); ok {
		return ce
	}
	return newError(codeInternal, err)
}
