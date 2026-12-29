package claude

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const headlessConversation = "22222222-3333-4444-8555-666666666666"

// headlessBase is the argv every headless start has, before the per-start
// options (design §6.2).
var headlessBase = []string{
	"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
	"--replay-user-messages", "--setting-sources=", "--strict-mcp-config", "--disable-slash-commands",
	"--tools=Bash,Read,Edit,Write,Glob,Grep", "--disallowedTools=AskUserQuestion",
	"--settings", "/state/ws1/runner/settings.json",
}

func TestHeadlessArgs(t *testing.T) {
	t.Parallel()
	t.Run("first start under the auto policy", func(t *testing.T) {
		t.Parallel()
		spec := &HeadlessSpec{
			Dir:            "/work/ws1/p1",
			Conversation:   headlessConversation,
			SettingsFile:   "/state/ws1/runner/settings.json",
			Instructions:   "you are unattended",
			PermissionMode: "auto",
			PromptsNone:    true,
		}
		assert.Equal(t, append(append([]string{}, headlessBase...),
			"--append-system-prompt", "you are unattended",
			"--permission-mode", "auto", "--permission-prompts", "none",
			"--session-id", headlessConversation,
		), HeadlessArgs(spec))
	})
	t.Run("resume uses --resume and no --append-system-prompt", func(t *testing.T) {
		t.Parallel()
		spec := &HeadlessSpec{
			Dir:            "/work/ws1/p1",
			Conversation:   headlessConversation,
			Resume:         true,
			SettingsFile:   "/state/ws1/runner/settings.json",
			Instructions:   "you are unattended",
			PermissionMode: "auto",
			PromptsNone:    true,
		}
		assert.Equal(t, append(append([]string{}, headlessBase...),
			"--permission-mode", "auto", "--permission-prompts", "none",
			"--resume", headlessConversation,
		), HeadlessArgs(spec))
	})
	t.Run("a first start without instructions has no --append-system-prompt", func(t *testing.T) {
		t.Parallel()
		spec := &HeadlessSpec{
			Conversation:   headlessConversation,
			SettingsFile:   "/state/ws1/runner/settings.json",
			PermissionMode: "auto",
			PromptsNone:    true,
		}
		assert.NotContains(t, HeadlessArgs(spec), "--append-system-prompt")
	})
	t.Run("the ask policy answers prompts on stdin", func(t *testing.T) {
		t.Parallel()
		spec := &HeadlessSpec{
			Conversation:   headlessConversation,
			SettingsFile:   "/state/ws1/runner/settings.json",
			PermissionMode: "default",
			PromptTool:     true,
		}
		assert.Equal(t, append(append([]string{}, headlessBase...),
			"--permission-mode", "default", "--permission-prompt-tool", "stdio",
			"--session-id", headlessConversation,
		), HeadlessArgs(spec))
	})
	t.Run("custom tools and a model", func(t *testing.T) {
		t.Parallel()
		spec := &HeadlessSpec{
			Conversation:   headlessConversation,
			Model:          "opus",
			Tools:          []string{"Bash", "Read"},
			SettingsFile:   "/state/ws1/runner/settings.json",
			Instructions:   "x",
			PermissionMode: "acceptEdits",
			PromptsNone:    true,
		}
		assert.Equal(t, []string{
			"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
			"--replay-user-messages", "--setting-sources=", "--strict-mcp-config", "--disable-slash-commands",
			"--tools=Bash,Read", "--disallowedTools=AskUserQuestion",
			"--settings", "/state/ws1/runner/settings.json",
			"--model", "opus",
			"--append-system-prompt", "x",
			"--permission-mode", "acceptEdits", "--permission-prompts", "none",
			"--session-id", headlessConversation,
		}, HeadlessArgs(spec))
	})
	t.Run("nil tools are the default profile's", func(t *testing.T) {
		t.Parallel()
		spec := &HeadlessSpec{Conversation: headlessConversation, SettingsFile: "/s", PermissionMode: "auto"}
		assert.Contains(t, HeadlessArgs(spec), "--tools=Bash,Read,Edit,Write,Glob,Grep")
	})
	t.Run("never a flag the profile forbids, and -p takes no prompt", func(t *testing.T) {
		t.Parallel()
		specs := []*HeadlessSpec{
			{Conversation: headlessConversation, SettingsFile: "/s", PermissionMode: "auto", PromptsNone: true, Instructions: "x"},
			{Conversation: headlessConversation, SettingsFile: "/s", Resume: true, PermissionMode: "default", PromptTool: true},
		}
		for _, spec := range specs {
			args := HeadlessArgs(spec)
			for _, forbidden := range []string{"--bare", "--system-prompt", "--dangerously-skip-permissions", "--no-session-persistence"} {
				assert.NotContains(t, args, forbidden)
			}
			idx := indexOf(args, "-p")
			require.GreaterOrEqual(t, idx, 0)
			assert.Equal(t, "--input-format", args[idx+1])
		}
	})
}

func TestDefaultHeadlessTools(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"Bash", "Read", "Edit", "Write", "Glob", "Grep"}, DefaultHeadlessTools)
}

func indexOf(args []string, want string) int {
	for i, arg := range args {
		if arg == want {
			return i
		}
	}
	return -1
}
