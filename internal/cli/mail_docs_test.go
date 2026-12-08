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
	"machine send":  "ws-machine.md",
	"machine ask":   "ws-machine.md",
	"machine reply": "ws-machine.md",
	"machine inbox": "ws-machine.md",
	"machine wait":  "ws-machine.md",
	"message":       "ws-message.md",
	"message send":  "ws-message.md",
	"message list":  "ws-message.md",
	"message reply": "ws-message.md",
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
