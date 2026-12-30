//go:build e2e

package runner_test

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The ws runner's inbox (design §6.1): a message sent to a running child is
// read before its next model request and marked as seen in its transcript; a
// child with no mail reads none. The script is testdata/inbox.yaml.

// inboxPrompt is the child's task; its marker selects the first step.
const inboxPrompt = "INBOX: run one step, then record PASS."

func testWSInbox(t *testing.T) {
	env, fake := startRunnerEnv(t, "inbox.yaml")
	c := spawnRunner(t, env, inboxPrompt)
	eventually(t, eventWait, env.runnerDir(c.ID), "the child made no request", func() bool {
		return len(chatRequests(requests(t, fake.Control))) >= 1
	})
	res := runWS(t, env, "machine", "send", "--kind", "instruction", c.ID, "Also check the logs.")
	require.Zero(t, res.Code, "send: %s %s", res.Stdout, res.Stderr)
	w := waitRunner(t, env, c.ID)
	assert.Equal(t, "done", w.WSRunner.Exit)
	require.NotNil(t, w.Result)
	assert.Equal(t, "PASS", w.Result.Verdict)
	chats := chatRequests(requests(t, fake.Control))
	require.Len(t, chats, 2)
	assert.Contains(t, bodyText(t, chats[1].Body), "Also check the logs.")
	assert.Contains(t, bodyText(t, chats[1].Body), framedMessage)
	ev := findEvent(env.transcriptOf(c.ID), "message_in")
	require.NotNil(t, ev, "the transcript shows the message the child took in")
	assert.Equal(t, "Also check the logs.", ev["body"])
}

func testWSInboxEmpty(t *testing.T) {
	env, fake := startRunnerEnv(t, "inbox.yaml")
	c := spawnRunner(t, env, inboxPrompt)
	w := waitRunner(t, env, c.ID)
	assert.Equal(t, "done", w.WSRunner.Exit)
	chats := chatRequests(requests(t, fake.Control))
	require.Len(t, chats, 2)
	assert.NotContains(t, bodyText(t, chats[1].Body), framedMessage)
	assert.Nil(t, findEvent(env.transcriptOf(c.ID), "message_in"))
}

// framedMessage opens a delivered message. The system prompt names the bare
// <ws-message> tag, which has no id.
const framedMessage = "<ws-message id="

// bodyText is a chat request's body as its JSON text.
func bodyText(t *testing.T, body any) string {
	t.Helper()
	data, err := json.Marshal(body)
	require.NoError(t, err)
	return string(data)
}
