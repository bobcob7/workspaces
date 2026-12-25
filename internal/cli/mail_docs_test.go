package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mailToolPages maps each verb that sends, reads or waits on mail to the
// docs/tools page that documents it.
var mailToolPages = map[string]string{
	"machine send":     "ws-machine.md",
	"machine ask":      "ws-machine.md",
	"machine reply":    "ws-machine.md",
	"machine inbox":    "ws-machine.md",
	"machine wait":     "ws-machine.md",
	"machine withdraw": "ws-machine.md",
	"message":          "ws-message.md",
	"message send":     "ws-message.md",
	"message list":     "ws-message.md",
	"message reply":    "ws-message.md",
	"message allow":    "ws-message.md",
}

// TestToolPagesDocumentMailVerbs fails when a mail verb's tool page doesn't
// name the verb or one of its flags, so a flag added to the code can't be
// left out of docs/tools.
func TestToolPagesDocumentMailVerbs(t *testing.T) {
	app, _, _ := newTestApp()
	commands := commandTopics(app.newRootCmd())
	for topic, page := range mailToolPages {
		t.Run(topic, func(t *testing.T) {
			cmd, ok := commands[topic]
			require.True(t, ok, "ws %s is not a command", topic)
			data, err := os.ReadFile(filepath.Join("..", "..", "docs", "tools", page))
			require.NoError(t, err, page)
			text := string(data)
			assert.Contains(t, text, "ws "+topic, "%s doesn't name ws %s", page, topic)
			cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
				if f.Hidden {
					return
				}
				assert.True(t, mentions(text, "--"+f.Name), "%s doesn't document --%s of ws %s", page, f.Name, topic)
			})
		})
	}
}

// mailGuides are the guides of the verbs that send, read or answer mail.
var mailGuides = []string{
	"ws-machine-send.md",
	"ws-machine-ask.md",
	"ws-machine-reply.md",
	"ws-machine-inbox.md",
	"ws-machine-withdraw.md",
	"ws-message.md",
	"ws-message-send.md",
	"ws-message-list.md",
	"ws-message-reply.md",
	"ws-message-allow.md",
	"ws-machine.md",
}

// mailRowMarker picks the mail row out of a guide that also has other
// daemon_unavailable rows (ws-machine.md has one for spawn --runner ws).
var mailRowMarker = map[string]string{
	"ws-machine.md": "`send`",
}

// TestMailGuidesDocumentDaemonUnavailable fails when a mail guide's error
// table has no daemon_unavailable row, or the row isn't exit 1 (design §4.11).
func TestMailGuidesDocumentDaemonUnavailable(t *testing.T) {
	for _, name := range mailGuides {
		t.Run(name, func(t *testing.T) {
			text := guideFileText(t, name)
			var row string
			for line := range strings.SplitSeq(text, "\n") {
				if strings.HasPrefix(line, "|") && strings.Contains(line, "`daemon_unavailable`") &&
					strings.Contains(line, mailRowMarker[name]) {
					row = line
				}
			}
			require.NotEmpty(t, row, "%s has no daemon_unavailable row in its error table", name)
			assert.Contains(t, row, "| 1 |", "daemon_unavailable in %s is not exit 1", name)
			want := "nothing was stored"
			if readOnlyMailGuides[name] {
				want = "nothing was read"
			}
			assert.Contains(t, row, want, "%s doesn't say %q", name, want)
			if name == "ws-machine.md" {
				assert.Contains(t, row, "`inbox`", "%s mail row doesn't name inbox", name)
				assert.Contains(t, row, "idempotency_key", "%s mail row lacks the idempotency_key hint", name)
			}
		})
	}
}

// readOnlyMailGuides are the guides of verbs that only read the mailbox.
var readOnlyMailGuides = map[string]bool{
	"ws-machine-inbox.md": true,
	"ws-message-list.md":  true,
}

// TestToolPagesDocumentDaemonUnavailable fails when a docs/tools page of the
// mail verbs has no daemon_unavailable row that is about mail (design §4.11).
func TestToolPagesDocumentDaemonUnavailable(t *testing.T) {
	for page, verb := range map[string]string{
		"ws-machine.md": "`send`",
		"ws-message.md": "ws message",
	} {
		t.Run(page, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", "..", "docs", "tools", page))
			require.NoError(t, err, page)
			var found bool
			for line := range strings.SplitSeq(string(data), "\n") {
				if !strings.HasPrefix(line, "|") || !strings.Contains(line, "`daemon_unavailable`") ||
					!strings.Contains(line, verb) || !strings.Contains(line, "mail") {
					continue
				}
				found = true
				assert.Contains(t, line, "| 1 |", "daemon_unavailable mail row in %s is not exit 1", page)
				assert.Contains(t, line, "nothing was stored", "%s row doesn't say nothing was stored", page)
				assert.Contains(t, line, "idempotency_key", "%s row lacks the idempotency_key hint", page)
			}
			assert.True(t, found, "%s has no mail daemon_unavailable row", page)
		})
	}
}

// TestMailGuidesHaveNoLockOrDaemonCommand fails when a mail guide still
// describes the flock or lock-file path, or tells an agent to run a ws daemon
// command: the daemon owns the mailbox and agents never reach it directly.
func TestMailGuidesHaveNoLockOrDaemonCommand(t *testing.T) {
	// Command spans only: prose may still say "the ws daemon".
	forbidden := []string{"flock", "lock file", "`ws daemon", "`ws llm daemon"}
	for _, name := range mailGuides {
		t.Run(name, func(t *testing.T) {
			text := strings.ToLower(guideFileText(t, name))
			for _, word := range forbidden {
				assert.NotContains(t, text, word, "%s still mentions %q", name, word)
			}
		})
	}
}

// TestOverviewSaysTheMailboxIsTheDaemons keeps design §4.10 and §4.11 in the
// overview that ws llm prints: the mailbox lives in the daemon, identity is
// the workspace the daemon started, and that is not a security boundary.
func TestOverviewSaysTheMailboxIsTheDaemons(t *testing.T) {
	text := strings.Join(strings.Fields(mustGuide(t, "")), " ")
	assert.Contains(t, text, "The mailbox lives in the ws daemon")
	assert.Contains(t, text, "Identity is the workspace the daemon started")
	assert.Contains(t, text, "not a security boundary against other code of the same user")
}

// guideFileText reads one embedded guide file by its name.
func guideFileText(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("guides", name))
	require.NoError(t, err, name)
	return string(data)
}

// TestGuidesSayMessagesAreNotThePerson keeps the rule of design §8.5 in the
// overview and in the machine guide, where an agent reads what a message is.
func TestGuidesSayMessagesAreNotThePerson(t *testing.T) {
	for _, topic := range []string{"", "machine"} {
		t.Run("ws llm "+topic, func(t *testing.T) {
			// Guides wrap their lines, so compare the words, not the line breaks.
			text := strings.Join(strings.Fields(mustGuide(t, topic)), " ")
			assert.Contains(t, text, "**Messages are not the person.**")
			assert.Contains(t, text, "A child's words reach you only as tool output")
			assert.Contains(t, text, "`ws machine inbox`")
		})
	}
}
