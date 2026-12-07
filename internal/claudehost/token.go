// Package claudehost picks the credential and the environment for a headless
// claude start, and writes the settings file that goes with it.
package claudehost

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Source says where a credential came from; never the value.
type Source string

// The sources of a credential.
const (
	SourceEnv      Source = "env"       // ANTHROPIC_API_KEY or CLAUDE_CODE_OAUTH_TOKEN in the daemon's env
	SourceFile     Source = "file"      // WS_CLAUDE_TOKEN_FILE or the default file
	SourceCLILogin Source = "cli-login" // none: the CLI's own login
)

//nolint:gosec // G101: names of an env var and a file, not credentials.
const (
	tokenEnvName     = "CLAUDE_CODE_OAUTH_TOKEN"
	tokenFileName    = ".claude-oauth-token"
	maxTokenFileSize = 4 << 10
)

var (
	errTokenFileUnreadable = errors.New("the token file cannot be read as a regular file")
	errTokenFileMode       = errors.New("the token file is writable by group or others, or the default file is readable by them")
	errTokenFileEmpty      = errors.New("the token file is empty")
	errTokenFileTooBig     = errors.New("the token file is larger than 4 KiB")
)

// DefaultTokenFile is CONFIG_DIR/state/.claude-oauth-token (a dot name can
// never be a workspace id).
func DefaultTokenFile(configDir string) string {
	return filepath.Join(configDir, "state", tokenFileName)
}

// Resolved is the credential for one claude start. Name and Value are ""
// when the env already holds one, or there is none.
type Resolved struct {
	Source  Source
	Name    string // "CLAUDE_CODE_OAUTH_TOKEN" when read from a file
	Value   string
	Warning string // e.g. a group-readable WS_CLAUDE_TOKEN_FILE; never the value
}

// ResolveToken picks the credential for one claude start. env is the
// daemon's environment.
func ResolveToken(env map[string]string, configDir string, files fileReader) (Resolved, error) {
	if env["ANTHROPIC_API_KEY"] != "" || env[tokenEnvName] != "" {
		return Resolved{Source: SourceEnv}, nil
	}
	if path := env["WS_CLAUDE_TOKEN_FILE"]; path != "" {
		return readTokenFile(files, path, false)
	}
	def := DefaultTokenFile(configDir)
	if _, err := files.Stat(def); err == nil {
		return readTokenFile(files, def, true)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Resolved{}, fmt.Errorf("token file %s: %w: %w", def, errTokenFileUnreadable, err)
	}
	return Resolved{Source: SourceCLILogin}, nil
}

// readTokenFile reads one token file. The default file must be private
// (0600); an explicit WS_CLAUDE_TOKEN_FILE may be group- or other-readable,
// with a warning. Neither may be writable by group or others.
func readTokenFile(files fileReader, path string, isDefault bool) (Resolved, error) {
	info, err := files.Stat(path)
	if err != nil {
		return Resolved{}, fmt.Errorf("token file %s: %w: %w", path, errTokenFileUnreadable, err)
	}
	if !info.Mode().IsRegular() {
		return Resolved{}, fmt.Errorf("token file %s: %w", path, errTokenFileUnreadable)
	}
	perm := info.Mode().Perm()
	if perm&0o022 != 0 || (isDefault && perm&0o077 != 0) {
		return Resolved{}, fmt.Errorf("token file %s (mode %04o): %w; chmod 0600 it", path, perm, errTokenFileMode)
	}
	if info.Size() > maxTokenFileSize {
		return Resolved{}, fmt.Errorf("token file %s: %w", path, errTokenFileTooBig)
	}
	data, err := files.ReadFile(path)
	if err != nil {
		return Resolved{}, fmt.Errorf("token file %s: %w: %w", path, errTokenFileUnreadable, err)
	}
	if len(data) > maxTokenFileSize {
		return Resolved{}, fmt.Errorf("token file %s: %w", path, errTokenFileTooBig)
	}
	value, _, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
	value = strings.TrimSpace(value)
	if value == "" {
		return Resolved{}, fmt.Errorf("token file %s: %w", path, errTokenFileEmpty)
	}
	r := Resolved{Source: SourceFile, Name: tokenEnvName, Value: value}
	if !isDefault && perm&0o044 != 0 {
		r.Warning = fmt.Sprintf("token file %s is readable by group or others (mode %04o); chmod 0600 it", path, perm)
	}
	return r, nil
}

// osFiles is the real fileReader.
type osFiles struct{}

func (osFiles) Stat(path string) (fs.FileInfo, error) { return os.Stat(path) }

func (osFiles) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

func (osFiles) Glob(pattern string) ([]string, error) { return filepath.Glob(pattern) }
