//go:build unix

package claude

import (
	"bufio"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClient_StartHeadless(t *testing.T) {
	t.Parallel()
	t.Run("runs claude in the directory with the argv and env, and talks over stdin and stdout", func(t *testing.T) {
		t.Parallel()
		dir := resolved(t.TempDir())
		out := filepath.Join(t.TempDir(), "args")
		body := `printf '%s\n' "$@" > "$ARGS"; printf 'cwd=%s\n' "$(pwd)" >> "$ARGS"; read line; printf 'echo:%s\n' "$line"; exit 3`
		c := New(discardLogger(), fakeClaude(t, body), nil)
		spec := &HeadlessSpec{
			Dir:            dir,
			Conversation:   headlessConversation,
			SettingsFile:   "/state/ws1/runner/settings.json",
			PermissionMode: "auto",
			PromptsNone:    true,
			Env:            []string{"ARGS=" + out, "PATH=" + os.Getenv("PATH")},
		}
		p, err := c.StartHeadless(t.Context(), spec)
		require.NoError(t, err)
		assert.Positive(t, p.PID())
		_, err = p.Stdin().Write([]byte("hi\n"))
		require.NoError(t, err)
		line, err := bufio.NewReader(p.Stdout()).ReadString('\n')
		require.NoError(t, err)
		assert.Equal(t, "echo:hi\n", line)
		require.NoError(t, p.Stdin().Close())
		code, err := p.Wait()
		require.NoError(t, err)
		assert.Equal(t, 3, code)
		data, err := os.ReadFile(out)
		require.NoError(t, err)
		assert.Equal(t, strings.Join(append(HeadlessArgs(spec), "cwd="+dir), "\n")+"\n", string(data))
	})
	t.Run("cancelling the context leaves claude running", func(t *testing.T) {
		t.Parallel()
		body := `read line; printf 'echo:%s\n' "$line"; read line; printf 'echo:%s\n' "$line"`
		c := New(discardLogger(), fakeClaude(t, body), nil)
		ctx, cancel := context.WithCancel(t.Context())
		spec := &HeadlessSpec{Dir: t.TempDir(), Conversation: headlessConversation, PermissionMode: "auto", PromptsNone: true}
		p, err := c.StartHeadless(ctx, spec)
		require.NoError(t, err)
		cancel()
		time.Sleep(200 * time.Millisecond)
		reader := bufio.NewReader(p.Stdout())
		_, err = p.Stdin().Write([]byte("first\n"))
		require.NoError(t, err)
		line, err := reader.ReadString('\n')
		require.NoError(t, err)
		assert.Equal(t, "echo:first\n", line)
		_, err = p.Stdin().Write([]byte("second\n"))
		require.NoError(t, err)
		line, err = reader.ReadString('\n')
		require.NoError(t, err)
		assert.Equal(t, "echo:second\n", line)
		require.NoError(t, p.Stdin().Close())
		code, err := p.Wait()
		require.NoError(t, err)
		assert.Equal(t, 0, code)
	})
	t.Run("a missing binary is an error", func(t *testing.T) {
		t.Parallel()
		c := New(discardLogger(), filepath.Join(t.TempDir(), "no-claude"), nil)
		_, err := c.StartHeadless(t.Context(), &HeadlessSpec{Dir: t.TempDir(), Conversation: headlessConversation})
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}
