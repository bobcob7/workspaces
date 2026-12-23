package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// OverlayMarker is the file that marks an overlay; its first line is the
// base's absolute path. A second line, implicitBase, says the base was
// Claude Code's default and not set by $CLAUDE_CONFIG_DIR.
const OverlayMarker = ".ws-overlay"

// implicitBase is the marker's second line when the user never set
// $CLAUDE_CONFIG_DIR, so the base's global config is $HOME/.claude.json.
const implicitBase = "implicit"

// overlayKeys are the top-level .claude.json keys an overlay keeps (ADR 0085).
func overlayKeys() []string {
	return []string{"userID", "oauthAccount", "hasCompletedOnboarding", "lastOnboardingVersion", "installMethod", "autoUpdates", "mcpServers", "theme"}
}

// overlayCopies are the base's files an overlay copies, so its edits stay private.
func overlayCopies() []string {
	return []string{"settings.json", "CLAUDE.md", "keybindings.json"}
}

// overlayLinks are the base's entries an overlay symlinks, the user's sign-in and add-ons.
func overlayLinks() []string {
	return []string{".credentials.json", "hooks", "agents", "commands", "skills", "plugins", "output-styles"}
}

// overlayDirs are symlinked too, and made in the base first if it lacks them.
func overlayDirs() []string {
	return []string{"projects", "jobs"}
}

// BaseConfigDir is the user's Claude Code config directory: the marker's path
// when $CLAUDE_CONFIG_DIR is an overlay, else $CLAUDE_CONFIG_DIR, else
// $HOME/.claude, else "".
func BaseConfigDir(environ []string) string {
	dir := lookup(environ, "CLAUDE_CONFIG_DIR")
	if base, _, ok := overlayBase(dir); ok {
		return base
	}
	if dir != "" {
		return dir
	}
	if home := userHome(environ); home != "" {
		return filepath.Join(home, ".claude")
	}
	return ""
}

// BaseImplicit reports whether the user never set CLAUDE_CONFIG_DIR: it is
// unset, or an overlay's marker says its base was the default.
func BaseImplicit(environ []string) bool {
	dir := lookup(environ, "CLAUDE_CONFIG_DIR")
	if _, implicit, ok := overlayBase(dir); ok {
		return implicit
	}
	return dir == ""
}

// BaseEnviron is environ as the user's own would be when $CLAUDE_CONFIG_DIR
// is an overlay: CLAUDE_CONFIG_DIR set to the marker's base, or removed when
// the user never set it (so the global config is $HOME/.claude.json).
// Otherwise environ is unchanged (same slice contents).
func BaseEnviron(environ []string) []string {
	base, implicit, ok := overlayBase(lookup(environ, "CLAUDE_CONFIG_DIR"))
	if !ok {
		return environ
	}
	if implicit {
		return slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
			return strings.HasPrefix(kv, "CLAUDE_CONFIG_DIR=")
		})
	}
	return append(slices.Clone(environ), "CLAUDE_CONFIG_DIR="+base)
}

// GlobalConfigFile is Claude Code's global config for environ:
// configFile(environ) exported.
func GlobalConfigFile(environ []string) string {
	return configFile(environ)
}

// SeedOverlay makes dir (0700) an overlay of base for a workspace under
// workspacesRoot, as ADR 0085's table says, with a cut-down copy of
// globalConfig (the base's .claude.json). implicit records that the base is
// Claude Code's default, not set by the user (see BaseImplicit). It never writes under base,
// except to create empty projects/ and jobs/. An existing dir is removed
// and made again. keep are directories below workspacesRoot, such as the
// workspace's own recorded trust directory, whose trusted project entries
// the overlay keeps too (issue 166).
func SeedOverlay(dir, base string, implicit bool, globalConfig, workspacesRoot string, keep ...string) error {
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("clearing %s: %w", dir, err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("making %s: %w", dir, err)
	}
	marker := base + "\n"
	if implicit {
		marker += implicitBase + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, OverlayMarker), []byte(marker), 0o600); err != nil {
		return fmt.Errorf("marking %s: %w", dir, err)
	}
	if err := copyBaseFiles(dir, base); err != nil {
		return err
	}
	if err := linkBaseEntries(dir, base); err != nil {
		return err
	}
	return seedGlobalConfig(dir, globalConfig, workspacesRoot, keep)
}

// overlayBase is the base directory that dir's marker names, whether the
// marker says the base is implicit, and whether dir is an overlay. A marker
// whose path isn't absolute and cleaned is ignored, as the agent can edit the
// marker. Only the exact second line "implicit" means implicit; any other
// second line, padded or with a carriage return, means the base was explicit.
func overlayBase(dir string) (base string, implicit, ok bool) {
	if dir == "" {
		return "", false, false
	}
	data, err := os.ReadFile(filepath.Join(dir, OverlayMarker))
	if err != nil {
		return "", false, false
	}
	line, rest, _ := strings.Cut(string(data), "\n")
	base = strings.TrimSpace(line)
	if !filepath.IsAbs(base) || filepath.Clean(base) != base {
		return "", false, false
	}
	second, _, _ := strings.Cut(rest, "\n")
	return base, second == implicitBase, true
}

// copyBaseFiles copies overlayCopies that base has into dir.
func copyBaseFiles(dir, base string) error {
	for _, name := range overlayCopies() {
		data, err := os.ReadFile(filepath.Join(base, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("copying %s: %w", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil { //nolint:gosec // G703: name is from the fixed overlayCopies list.
			return fmt.Errorf("copying %s: %w", name, err)
		}
	}
	return nil
}

// linkBaseEntries makes base's overlayDirs, then symlinks every overlay
// link and directory that base has into dir.
func linkBaseEntries(dir, base string) error {
	for _, name := range overlayDirs() {
		if err := os.MkdirAll(filepath.Join(base, name), 0o700); err != nil {
			return fmt.Errorf("making %s in %s: %w", name, base, err)
		}
	}
	for _, name := range slices.Concat(overlayDirs(), overlayLinks()) {
		if err := linkIfPresent(dir, base, name); err != nil {
			return err
		}
	}
	return nil
}

// linkIfPresent symlinks dir/name to base/name, unless base lacks name.
func linkIfPresent(dir, base, name string) error {
	target := filepath.Join(base, name)
	_, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("checking %s: %w", target, err)
	}
	if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
		return fmt.Errorf("linking %s: %w", name, err)
	}
	return nil
}

// seedGlobalConfig writes dir/.claude.json: overlayConfig of globalConfig.
func seedGlobalConfig(dir, globalConfig, workspacesRoot string, keep []string) error {
	out, err := overlayConfig(globalConfig, workspacesRoot, keep)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding .claude.json: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude.json"), data, 0o600); err != nil {
		return fmt.Errorf("writing .claude.json: %w", err)
	}
	return nil
}

// overlayConfig is the global config an overlay keeps: overlayKeys, and the
// projects of workspacesRoot and its parents, and of the keep directories,
// that have accepted the trust dialog. A missing globalConfig gives an empty
// object.
func overlayConfig(globalConfig, workspacesRoot string, keep []string) (map[string]any, error) {
	out := map[string]any{}
	data, err := os.ReadFile(globalConfig)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", globalConfig, err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, fmt.Errorf("reading %s: %w", globalConfig, err)
	}
	for _, key := range overlayKeys() {
		if value, ok := top[key]; ok {
			out[key] = value
		}
	}
	if projects := keptProjects(top["projects"], workspacesRoot, keep); projects != nil {
		out["projects"] = projects
	}
	return out, nil
}

// keptProjects is the projects entries of root and its parents, and of the
// keep directories, that are trusted, or nil when there are none or raw
// isn't an object.
func keptProjects(raw json.RawMessage, root string, keep []string) map[string]map[string]json.RawMessage {
	var projects map[string]json.RawMessage
	if err := json.Unmarshal(raw, &projects); err != nil {
		return nil
	}
	root = resolved(root)
	extra := make(map[string]bool, len(keep))
	for _, dir := range keep {
		if dir != "" {
			extra[resolved(dir)] = true
		}
	}
	kept := map[string]map[string]json.RawMessage{}
	for key, value := range projects {
		var project map[string]json.RawMessage
		if err := json.Unmarshal(value, &project); err != nil || !trusted(project) {
			continue
		}
		if within(root, resolved(key)) || extra[resolved(key)] {
			kept[key] = project
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

// within is whether path is dir or lies under it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
