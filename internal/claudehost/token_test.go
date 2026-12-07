package claudehost

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// canary is a fake token. No error or warning may contain it.
const canary = "sk-ant-oat01-CANARY-never-print-me"

func writeTokenFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), mode))
	require.NoError(t, os.Chmod(path, mode))
}

func TestDefaultTokenFile(t *testing.T) {
	t.Run("sits under state with a dot name", func(t *testing.T) {
		assert.Equal(t, filepath.Join("cfg", "state", ".claude-oauth-token"), DefaultTokenFile("cfg"))
	})
}

func TestResolveToken(t *testing.T) {
	t.Run("API key in the env wins without reading files", func(t *testing.T) {
		r, err := ResolveToken(map[string]string{"ANTHROPIC_API_KEY": "k"}, t.TempDir(), &fileReaderMock{})
		require.NoError(t, err)
		assert.Equal(t, Resolved{Source: SourceEnv}, r)
	})
	t.Run("OAuth token in the env is used as is", func(t *testing.T) {
		r, err := ResolveToken(map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "t"}, t.TempDir(), &fileReaderMock{})
		require.NoError(t, err)
		assert.Equal(t, Resolved{Source: SourceEnv}, r)
	})
	t.Run("env token wins over a token file", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "tok")
		writeTokenFile(t, file, canary, 0o600)
		r, err := ResolveToken(map[string]string{"ANTHROPIC_API_KEY": "k", "WS_CLAUDE_TOKEN_FILE": file}, dir, osFiles{})
		require.NoError(t, err)
		assert.Equal(t, Resolved{Source: SourceEnv}, r)
	})
	t.Run("WS_CLAUDE_TOKEN_FILE readable by the owner only is read", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		file := filepath.Join(dir, "tok")
		writeTokenFile(t, file, "tok-1\n", 0o600)
		r, err := ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": file}, dir, osFiles{})
		require.NoError(t, err)
		assert.Equal(t, Resolved{Source: SourceFile, Name: "CLAUDE_CODE_OAUTH_TOKEN", Value: "tok-1"}, r)
	})
	t.Run("WS_CLAUDE_TOKEN_FILE that is missing is an error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		_, err := ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": filepath.Join(dir, "nope")}, dir, osFiles{})
		assert.ErrorIs(t, err, errTokenFileUnreadable)
	})
	t.Run("default file readable by the owner only is read", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTokenFile(t, DefaultTokenFile(dir), "tok-2", 0o600)
		r, err := ResolveToken(map[string]string{}, dir, osFiles{})
		require.NoError(t, err)
		assert.Equal(t, Resolved{Source: SourceFile, Name: "CLAUDE_CODE_OAUTH_TOKEN", Value: "tok-2"}, r)
	})
	t.Run("default file readable by others is refused", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTokenFile(t, DefaultTokenFile(dir), canary, 0o644)
		_, err := ResolveToken(map[string]string{}, dir, osFiles{})
		assert.ErrorIs(t, err, errTokenFileMode)
	})
	t.Run("default file readable by its group is refused", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTokenFile(t, DefaultTokenFile(dir), canary, 0o640)
		_, err := ResolveToken(map[string]string{}, dir, osFiles{})
		assert.ErrorIs(t, err, errTokenFileMode)
	})
	t.Run("WS_CLAUDE_TOKEN_FILE readable by others returns the value with a warning", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		file := filepath.Join(dir, "tok")
		writeTokenFile(t, file, "tok-3", 0o644)
		r, err := ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": file}, dir, osFiles{})
		require.NoError(t, err)
		assert.Equal(t, SourceFile, r.Source)
		assert.Equal(t, "tok-3", r.Value)
		assert.NotEmpty(t, r.Warning)
		assert.Contains(t, r.Warning, file)
	})
	t.Run("WS_CLAUDE_TOKEN_FILE writable by others is refused", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		file := filepath.Join(dir, "tok")
		writeTokenFile(t, file, canary, 0o666)
		_, err := ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": file}, dir, osFiles{})
		assert.ErrorIs(t, err, errTokenFileMode)
	})
	t.Run("WS_CLAUDE_TOKEN_FILE writable by its group is refused", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		file := filepath.Join(dir, "tok")
		writeTokenFile(t, file, canary, 0o660)
		_, err := ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": file}, dir, osFiles{})
		assert.ErrorIs(t, err, errTokenFileMode)
	})
	t.Run("a token file of exactly 4 KiB is read", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTokenFile(t, DefaultTokenFile(dir), strings.Repeat("a", 4*1024), 0o600)
		r, err := ResolveToken(map[string]string{}, dir, osFiles{})
		require.NoError(t, err)
		assert.Len(t, r.Value, 4*1024)
	})
	t.Run("a token file that is a directory is unreadable", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		sub := filepath.Join(dir, "tokdir")
		require.NoError(t, os.Mkdir(sub, 0o700))
		_, err := ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": sub}, dir, osFiles{})
		assert.ErrorIs(t, err, errTokenFileUnreadable)
	})
	t.Run("only the first line of a token file is the token", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTokenFile(t, DefaultTokenFile(dir), "tok-4\nignored\n", 0o600)
		r, err := ResolveToken(map[string]string{}, dir, osFiles{})
		require.NoError(t, err)
		assert.Equal(t, "tok-4", r.Value)
	})
	t.Run("empty token file is an error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTokenFile(t, DefaultTokenFile(dir), " \n\n", 0o600)
		_, err := ResolveToken(map[string]string{}, dir, osFiles{})
		assert.ErrorIs(t, err, errTokenFileEmpty)
	})
	t.Run("token file over 4 KiB is an error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTokenFile(t, DefaultTokenFile(dir), strings.Repeat("a", 5*1024), 0o600)
		_, err := ResolveToken(map[string]string{}, dir, osFiles{})
		assert.ErrorIs(t, err, errTokenFileTooBig)
	})
	t.Run("nothing set means the CLI's own login", func(t *testing.T) {
		t.Parallel()
		r, err := ResolveToken(map[string]string{}, t.TempDir(), osFiles{})
		require.NoError(t, err)
		assert.Equal(t, Resolved{Source: SourceCLILogin}, r)
	})
	t.Run("an open failure is reported as unreadable", func(t *testing.T) {
		files := &fileReaderMock{
			OpenFunc: func(string) (fs.File, error) { return nil, errors.New("boom") },
		}
		_, err := ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": "/x/tok"}, t.TempDir(), files)
		assert.ErrorIs(t, err, errTokenFileUnreadable)
	})
	t.Run("a default file that cannot be stat'd is an error, not the CLI login", func(t *testing.T) {
		files := &fileReaderMock{
			StatFunc: func(string) (fs.FileInfo, error) { return nil, fs.ErrPermission },
		}
		_, err := ResolveToken(map[string]string{}, "/cfg", files)
		assert.ErrorIs(t, err, errTokenFileUnreadable)
	})
	t.Run("an unsafe default file error never names the token", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTokenFile(t, DefaultTokenFile(dir), canary, 0o644)
		_, err := ResolveToken(map[string]string{}, dir, osFiles{})
		require.Error(t, err)
		assert.NotContains(t, err.Error(), canary)
	})
	t.Run("a writable token file error never names the token", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		file := filepath.Join(dir, "wide")
		writeTokenFile(t, file, canary, 0o666)
		_, err := ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": file}, dir, osFiles{})
		require.Error(t, err)
		assert.NotContains(t, err.Error(), canary)
	})
	t.Run("a warning never names the token", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		file := filepath.Join(dir, "open")
		writeTokenFile(t, file, canary, 0o644)
		r, err := ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": file}, dir, osFiles{})
		require.NoError(t, err)
		assert.NotContains(t, r.Warning, canary)
	})
}

// endless is a regular file's stat and a body that never ends.
type endless struct {
	info fs.FileInfo
	read int
}

func (e *endless) Stat() (fs.FileInfo, error) { return e.info, nil }
func (e *endless) Close() error               { return nil }
func (e *endless) Read(p []byte) (int, error) {
	e.read += len(p)
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

func TestReadTokenFile_singleOpen(t *testing.T) {
	t.Parallel()
	t.Run("the file is opened once and its checks use that handle", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "tok")
		writeTokenFile(t, path, "tok-5", 0o600)
		var opens, stats int
		files := &fileReaderMock{
			StatFunc: func(string) (fs.FileInfo, error) { stats++; return os.Stat(path) },
			OpenFunc: func(p string) (fs.File, error) { opens++; return os.Open(p) },
		}
		r, err := ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": path}, dir, files)
		require.NoError(t, err)
		assert.Equal(t, "tok-5", r.Value)
		assert.Equal(t, 1, opens)
		assert.Zero(t, stats, "no stat by path before or after the open")
	})
	t.Run("a body longer than its stat says is read only up to the limit", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "tok")
		writeTokenFile(t, path, "x", 0o600)
		info, err := os.Stat(path)
		require.NoError(t, err)
		body := &endless{info: info}
		files := &fileReaderMock{OpenFunc: func(string) (fs.File, error) { return body, nil }}
		_, err = ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": path}, dir, files)
		require.ErrorIs(t, err, errTokenFileTooBig)
		assert.LessOrEqual(t, body.read, 64<<10, "the read is bounded")
	})
	t.Run("an open failure is unreadable and does not name the token", func(t *testing.T) {
		t.Parallel()
		files := &fileReaderMock{OpenFunc: func(string) (fs.File, error) { return nil, fs.ErrPermission }}
		_, err := ResolveToken(map[string]string{"WS_CLAUDE_TOKEN_FILE": "/x/tok"}, t.TempDir(), files)
		require.ErrorIs(t, err, errTokenFileUnreadable)
		assert.NotContains(t, err.Error(), canary)
	})
}
