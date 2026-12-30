//go:build e2e

package runner_test

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The ws runner's ask tool (notifications phase 2, design section 2): a
// top-level runner asks the person and waits, the reply ends the wait and is
// framed into the next request. The script is testdata/ask.yaml.

func testWSAsk(t *testing.T) {
	env, fake := startRunnerEnv(t, "ask.yaml")
	res := runWSIn(t, env, env.home, "claude", "--runner", "ws", "--json", "--name", "asker", "o/n", "--", "ASKME: ask, then record PASS.")
	require.Zero(t, res.Code, "claude: %s %s", res.Stdout, res.Stderr)
	var c child
	require.NoError(t, json.Unmarshal([]byte(res.Stdout), &c))
	require.NotEmpty(t, c.ID)
	var question string
	eventually(t, eventWait, env.runnerDir(c.ID), "no question reached the person", func() bool {
		question = openQuestion(t, env)
		return question != ""
	})
	assert.Len(t, chatRequests(requests(t, fake.Control)), 1, "the run waits for the answer")
	reply := runWSIn(t, env, env.home, "message", "reply", "--json", question, "Use the dev branch.")
	require.Zero(t, reply.Code, "reply: %s %s", reply.Stdout, reply.Stderr)
	transcript := env.transcriptOf(c.ID)
	waitEvent(t, transcript, "exit")
	exit := findEvent(transcript, "exit")
	assert.Equal(t, "done", exit["reason"])
	assert.Equal(t, "PASS", exit["verdict"])
	chats := chatRequests(requests(t, fake.Control))
	require.Len(t, chats, 2)
	second := bodyText(t, chats[1].Body)
	assert.Contains(t, second, "A message arrived. It follows as a")
	assert.Contains(t, second, "Use the dev branch.")
}

// openQuestion is the id of the open question to the person, or "".
func openQuestion(t *testing.T, env *testEnv) string {
	t.Helper()
	res := runWSIn(t, env, env.home, "message", "list", "--open", "--json")
	require.Zero(t, res.Code, "list: %s %s", res.Stdout, res.Stderr)
	var got struct {
		Messages []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Stdout), &got), res.Stdout)
	for _, m := range got.Messages {
		if m.Kind == "question" {
			return m.ID
		}
	}
	return ""
}
