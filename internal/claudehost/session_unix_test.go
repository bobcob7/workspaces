//go:build unix

package claudehost

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/runner"
)

// TestSession_StopKillsGroup needs syscall.Kill on the claude process group, which
// Windows does not have, so it lives behind the unix build tag.
func TestSession_StopKillsGroup(t *testing.T) {
	t.Run("a claude that ignores stdin and SIGTERM dies with its tool, group and all", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, "auto")
		r.cfg.RunnerEnv["FAKECLAUDE_TERM_MS"] = "60000"
		toolPID := filepath.Join(t.TempDir(), "toolpid")
		r.cfg.RunnerEnv["FAKECLAUDE_TOOLPID"] = toolPID
		r.cfg.Grace = 100 * time.Millisecond
		r.cfg.KillWait = 200 * time.Millisecond
		r.cfg.Run.Prompt = "tool"
		s := r.open(t)
		r.awaitStatus(t, "working with a child", func(st *runner.Status) bool { return st.State == "working" && st.ChildPID != 0 })
		tool := awaitPID(t, toolPID)
		group := r.status(t).ChildPID
		begin := time.Now()
		require.NoError(t, s.Stop(t.Context()))
		assert.Less(t, time.Since(begin), waitFor, "SIGKILL ended it before the 60 s SIGTERM wait")
		// the tool is init's to reap once claude is gone, which can come after Stop returns.
		require.Eventually(t, func() bool { return !processAlive(tool) }, waitFor, 10*time.Millisecond, "the tool was killed with claude")
		require.Eventually(t, func() bool { return errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) }, waitFor, 10*time.Millisecond, "no process is left in claude's group")
		st := r.status(t)
		require.NotNil(t, st.Exit)
		assert.Equal(t, "stopped", *st.Exit)
	})
}
