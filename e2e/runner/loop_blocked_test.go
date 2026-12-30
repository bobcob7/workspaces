//go:build e2e

package runner_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The loop-blocked scenario (notifications phase 2, design section 6): a loop
// run on the ws runner records BLOCKED, through its tool or ws machine result,
// and the person gets one item; a PASS asks for nothing. The script is
// testdata/loop-blocked.yaml.

// loopRunState is what the person sees of a loop's one run.
type loopRunState struct {
	Verdict   string
	Attention string
}

func testLoopBlocked(t *testing.T) {
	env, fake := startRunnerEnv(t, "loop-blocked.yaml")
	// The run that uses ws machine result finds ws by name, as on a real machine.
	require.NoError(t, os.Symlink(wsBinary(t), filepath.Join(env.bin, "ws")))
	cases := []struct {
		loop, marker, question, verdict, attention string
		chats                                      int
	}{
		{"by-tool", "BLOCKTOOL", "Which branch should I use?", "BLOCKED", "blocked", 1},
		{"by-run", "BLOCKRUN", "Which tag should I use?\n", "BLOCKED", "blocked", 2},
		{"passes", "PASSLOOP", "", "PASS", "", 1},
	}
	for _, tc := range cases {
		before := len(chatRequests(requests(t, fake.Control)))
		id := runLoopOnce(t, env, tc.loop, tc.marker+": do the scheduled task.")
		eventually(t, wsTimeout, env.runnerDir(id), "the loop run did not exit", func() bool {
			return statusExit(env.statusOrNil(id)) != ""
		})
		assert.Equal(t, "done", statusExit(env.readStatus(t, id)), tc.loop)
		assert.Len(t, chatRequests(requests(t, fake.Control)), before+tc.chats, "%s: the verdict ends the run", tc.loop)
		// A pass of the scheduler settles the history. Paused, the loop starts no other run.
		for _, args := range [][]string{{"loop", "pause", tc.loop}, {"loop", "tick"}} {
			res := runWSIn(t, env, env.home, args...)
			require.Zero(t, res.Code, "%v: %s %s", args, res.Stdout, res.Stderr)
		}
		assert.Equal(t, loopRunState{Verdict: tc.verdict, Attention: tc.attention}, loopState(t, env, tc.loop, id), tc.loop)
		items := blockedItems(t, env, tc.loop)
		if tc.question == "" {
			assert.Empty(t, items, tc.loop)
			continue
		}
		require.Len(t, items, 1, tc.loop)
		assert.Equal(t, tc.question, items[0], tc.loop)
	}
}

// runLoopOnce adds a ws loop with prompt, starts one run and returns the run's
// workspace id.
func runLoopOnce(t *testing.T, env *testEnv, name, prompt string) string {
	t.Helper()
	add := runWS(t, env, "loop", "add", "--json", "--every", "15m", "--prompt", prompt,
		"--runner", "ws", "--model", "qwen9b", "--show", name, "o/n")
	require.Zero(t, add.Code, add.Stderr)
	run := runWS(t, env, "loop", "run", "--json", name)
	require.Zero(t, run.Code, run.Stderr)
	var started struct {
		Workspace string `json:"workspace"`
	}
	require.NoError(t, json.Unmarshal([]byte(run.Stdout), &started), run.Stdout)
	require.NotEmpty(t, started.Workspace)
	return started.Workspace
}

// loopState is the verdict ws loop history has for the loop's run, and the
// attention ws list has for its workspace id.
func loopState(t *testing.T, env *testEnv, name, id string) loopRunState {
	t.Helper()
	res := runWSIn(t, env, env.home, "loop", "history", "--json", name)
	require.Zero(t, res.Code, "history: %s %s", res.Stdout, res.Stderr)
	var history struct {
		Runs []struct {
			Verdict *struct {
				Verdict string `json:"verdict"`
			} `json:"verdict"`
		} `json:"runs"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Stdout), &history), res.Stdout)
	var state loopRunState
	if len(history.Runs) == 1 && history.Runs[0].Verdict != nil {
		state.Verdict = history.Runs[0].Verdict.Verdict
	}
	res = runWSIn(t, env, env.home, "list", "--all", "--json")
	require.Zero(t, res.Code, "list: %s %s", res.Stdout, res.Stderr)
	var list struct {
		Workspaces []struct {
			ID      string `json:"id"`
			LoopRun *struct {
				Attention *string `json:"attention"`
			} `json:"loop_run"`
		} `json:"workspaces"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Stdout), &list), res.Stdout)
	for _, w := range list.Workspaces {
		if w.ID != id {
			continue
		}
		require.NotNil(t, w.LoopRun, "%s is listed as a loop run", id)
		if w.LoopRun.Attention != nil {
			state.Attention = *w.LoopRun.Attention
		}
		return state
	}
	require.Fail(t, "the run's workspace is not listed", id)
	return state
}

// blockedItems are the bodies of the person's loop_blocked items of loop name.
func blockedItems(t *testing.T, env *testEnv, name string) []string {
	t.Helper()
	res := runWSIn(t, env, env.home, "message", "feed", "--json")
	require.Zero(t, res.Code, "feed: %s %s", res.Stdout, res.Stderr)
	var feed struct {
		Items []struct {
			Type  string `json:"type"`
			Loop  string `json:"loop"`
			Title string `json:"title"`
			Body  string `json:"body"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Stdout), &feed), res.Stdout)
	var out []string
	for _, item := range feed.Items {
		if item.Type == "loop_blocked" && item.Loop == name {
			assert.True(t, strings.Contains(item.Title, name), "title %q", item.Title)
			out = append(out, item.Body)
		}
	}
	return out
}
