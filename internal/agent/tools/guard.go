package tools

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// CheckPath resolves p against dir, following symlinks of the existing
// part, and fails unless the result is inside root and not under any .git.
func CheckPath(root, dir, p string) (string, error) {
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	resolved, err := resolveExisting(filepath.Clean(p))
	if err != nil {
		return "", err
	}
	rootResolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("resolving workspace: %w", err)
	}
	rel, err := filepath.Rel(rootResolved, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %s is outside the workspace", p)
	}
	if slices.Contains(strings.Split(rel, string(filepath.Separator)), ".git") {
		return "", fmt.Errorf("path %s is under .git", p)
	}
	return resolved, nil
}

// resolveExisting resolves the symlinks of the longest existing prefix of
// p and appends the rest. A dangling symlink is an error, since writing
// through it would leave the directory it points from.
func resolveExisting(p string) (string, error) {
	existing, rest := p, ""
	for {
		_, err := os.Lstat(existing)
		if err == nil {
			resolved, evalErr := filepath.EvalSymlinks(existing)
			if evalErr != nil {
				return "", fmt.Errorf("resolving %s: %w", existing, evalErr)
			}
			return filepath.Join(resolved, rest), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", err
		}
		rest = filepath.Join(filepath.Base(existing), rest)
		existing = parent
	}
}

// errWSRefused is CheckCommand's refusal of a ws command.
var errWSRefused = errors.New(`command refused: ws may only run "ws machine result", "ws machine progress set|step|show", "ws machine artifact" or "ws machine wiki"`)

// CheckCommand refuses: a word "ws" not followed by an allowed ws command;
// "claude"; "sudo"; "git push" with -f/--force/--force-with-lease to a ref
// other than branch; "git push" to main or master. Words: strings.Fields
// after replacing ;&|() with spaces.
func CheckCommand(command, branch string) error {
	words := strings.Fields(commandSeparators(command))
	if err := checkWS(words); err != nil {
		return err
	}
	for _, word := range words {
		if word == "claude" || word == "sudo" {
			return fmt.Errorf("command refused: %s", word)
		}
	}
	for _, segment := range strings.FieldsFunc(command, isSegmentEnd) {
		if err := checkPush(strings.Fields(segment), branch); err != nil {
			return err
		}
	}
	return nil
}

// commandSeparators replaces the shell operators with spaces.
func commandSeparators(command string) string {
	return strings.NewReplacer(";", " ", "&", " ", "|", " ", "(", " ", ")", " ").Replace(command)
}

func isSegmentEnd(r rune) bool {
	return strings.ContainsRune(";&|()\n", r)
}

func checkWS(words []string) error {
	for i, word := range words {
		if word != "ws" {
			continue
		}
		if !isAllowedWS(words[i+1:]) {
			return errWSRefused
		}
	}
	return nil
}

// isAllowedWS reports whether args, the words after "ws", start with a ws
// command a run may use.
func isAllowedWS(args []string) bool {
	if len(args) < 2 || args[0] != "machine" {
		return false
	}
	if args[1] == "result" {
		return true
	}
	if args[1] == "artifact" {
		return isAllowedArtifact(args[2:])
	}
	if args[1] == "wiki" {
		return isAllowedWiki(args[2:])
	}
	if args[1] != "progress" || len(args) < 3 {
		return false
	}
	switch args[2] {
	case "set", "step", "show":
		return true
	}
	return false
}

// isAllowedArtifact reports whether args, the words after "ws machine
// artifact", name one of its commands: the file commands, and comment
// list, add or resolve (ADR 0079).
func isAllowedArtifact(args []string) bool {
	switch {
	case len(args) == 0:
		return false
	case args[0] == "comment":
		return len(args) > 1 && slices.Contains([]string{"list", "add", "resolve"}, args[1])
	}
	return slices.Contains([]string{"add", "list", "show", "get", "put", "rm"}, args[0])
}

// isAllowedWiki reports whether args, the words after "ws machine wiki", name
// one of its commands (ADR 0088). Bare "ws machine wiki" and serve are refused.
// import-outline is allowed too (ADR 0066, amended 2026-12-01): it reads files
// from a path the agent gives.
func isAllowedWiki(args []string) bool {
	if len(args) == 0 {
		return false
	}
	return slices.Contains([]string{"get", "search", "list", "scopes", "project", "create", "update", "mv", "rm", "links", "graph", "check", "import-outline"}, args[0])
}

// checkPush applies the push rules to the words of one command segment,
// if they are a git push.
func checkPush(words []string, branch string) error {
	args, ok := gitPushArgs(words)
	if !ok {
		return nil
	}
	return checkPushArgs(args, branch)
}

// gitPushArgs returns the arguments of a git push among words: those after
// git's global options and the subcommand push.
func gitPushArgs(words []string) ([]string, bool) {
	for i, word := range words {
		if word != "git" {
			continue
		}
		rest := skipGitOptions(words[i+1:])
		if len(rest) > 0 && rest[0] == "push" {
			return rest[1:], true
		}
	}
	return nil, false
}

// skipGitOptions drops git's global options from the front of words. The
// options that take their value as the next word are skipped with it.
func skipGitOptions(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") {
		takesValue := isGitValueOption(words[0])
		words = words[1:]
		if takesValue && len(words) > 0 {
			words = words[1:]
		}
	}
	return words
}

func isGitValueOption(option string) bool {
	switch option {
	case "-C", "-c", "--git-dir", "--work-tree", "--namespace":
		return true
	}
	return false
}

// checkPushArgs refuses pushes to main or master, pushes that update every
// ref, and forced pushes to anything but branch. The first target is the
// remote.
func checkPushArgs(args []string, branch string) error {
	var targets []string
	force := false
	for _, arg := range args {
		switch {
		case arg == "--all" || arg == "--mirror":
			return fmt.Errorf("command refused: git push %s updates every ref", arg)
		case isForceFlag(arg):
			force = true
		case !strings.HasPrefix(arg, "-"):
			targets = append(targets, arg)
		}
	}
	for _, target := range targets {
		destination := pushDestination(target)
		if destination == "main" || destination == "master" {
			return fmt.Errorf("command refused: git push to %s", destination)
		}
		force = force || strings.HasPrefix(target, "+")
	}
	if !force {
		return nil
	}
	if len(targets) < 2 {
		return errors.New("command refused: a force push needs an explicit branch")
	}
	return checkForcePush(targets[1:], branch)
}

// checkForcePush allows a forced push only to branch.
func checkForcePush(refs []string, branch string) error {
	for _, ref := range refs {
		destination := pushDestination(ref)
		if branch == "" || destination != branch {
			return fmt.Errorf("command refused: force push to %s; only %q is allowed", destination, branch)
		}
	}
	return nil
}

// pushDestination returns the ref a push target names: the part after the
// refspec's colon, without a leading + or refs/heads/.
func pushDestination(target string) string {
	destination := strings.TrimPrefix(target, "+")
	destination = destination[strings.LastIndex(destination, ":")+1:]
	return strings.TrimPrefix(destination, "refs/heads/")
}

// isForceFlag reports whether a push argument forces the update. Short
// flags may be bundled, as in -uf.
func isForceFlag(arg string) bool {
	if strings.HasPrefix(arg, "--") {
		return arg == "--force" || arg == "--force-if-includes" || strings.HasPrefix(arg, "--force-with-lease")
	}
	return strings.HasPrefix(arg, "-") && strings.ContainsRune(arg, 'f')
}
