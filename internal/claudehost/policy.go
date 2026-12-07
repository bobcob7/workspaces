package claudehost

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/bobcob7/workspaces/internal/config"
)

// The permission policies of a headless child (design 5.5, ADR 0093).
const (
	// PolicyStrict is the default: dontAsk with prompts off. Anything that is
	// not allow-listed is denied, never asked, never run.
	PolicyStrict = "strict"
	// PolicyAuto is Claude Code's classifier mode. It is not an enforcement
	// boundary: it ignores the allow list for file tools and lets whatever
	// its classifier approves run.
	PolicyAuto = "auto"
	// PolicyAcceptEdits approves edits and file-system commands in the
	// workspace on its own.
	PolicyAcceptEdits = "accept-edits"
	// PolicyBypass skips every check but the deny rules.
	PolicyBypass = "bypass"
	// PolicyAsk sends each request that no rule settles to ws.
	PolicyAsk = "ask"
)

// ErrPolicyInvalid is the error of a policy ws refuses to run: an unknown
// name, or rules it cannot show to be what it meant. Claude Code silently
// drops a settings file it cannot validate, so ws is the only place the
// error can surface, and it must stop before claude starts.
var ErrPolicyInvalid = errors.New("policy_invalid")

func policyInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrPolicyInvalid, fmt.Sprintf(format, args...))
}

// PolicyWarning is the warning ws machine spawn prints for a policy that
// does not enforce the allow list; "" for the ones that do.
func PolicyWarning(name string) string {
	switch name {
	case PolicyAuto:
		return `claude_policy "auto" does not enforce the allow list: file tools read and Claude's classifier approves commands such as curl; only the deny rules hold. The default is "strict".`
	case PolicyBypass:
		return `claude_policy "bypass" runs every tool without a check; only the deny rules hold. The default is "strict".`
	case PolicyAcceptEdits:
		return `claude_policy "accept-edits" approves edits and file-system commands (touch, mkdir, rm, mv, cp, sed) in the workspace without the allow list. The default is "strict".`
	}
	return ""
}

// fileToolNames are the tools whose rules name paths.
//
//nolint:gochecknoglobals // a read-only set
var fileToolNames = []string{"Read", "Edit", "Write", "Glob", "Grep"}

var toolNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.:-]*$`)

// parseRule splits "Tool" or "Tool(spec)".
func parseRule(rule string) (tool, spec string, hasSpec bool, err error) {
	depth := 0
	for _, r := range rule {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		}
		if depth < 0 {
			return "", "", false, policyInvalid("malformed rule %q: unbalanced parentheses", rule)
		}
	}
	if depth != 0 {
		return "", "", false, policyInvalid("malformed rule %q: unbalanced parentheses", rule)
	}
	name, rest, found := strings.Cut(rule, "(")
	if !toolNamePattern.MatchString(name) {
		return "", "", false, policyInvalid("malformed rule %q: no tool name", rule)
	}
	if !found {
		return name, "", false, nil
	}
	if !strings.HasSuffix(rest, ")") || strings.TrimSpace(rest[:len(rest)-1]) == "" {
		return "", "", false, policyInvalid("malformed rule %q: empty or unterminated specifier", rule)
	}
	return name, rest[:len(rest)-1], true, nil
}

// ValidatePermissions checks the rules ws is about to write for a child in
// workspace: every rule is well formed, no Bash rule allows every command,
// a file allow rule names a path inside the workspace in the // form, a
// file deny rule is in the // form with no pattern but a trailing /**, and
// at least one Read deny rule exists (the ws config dir). A rule form that
// Claude Code accepts but ignores is an error here, since ignoring would
// silently drop the protection.
func ValidatePermissions(p Permissions, workspace string) error {
	if err := validateAllow(p.Allow, spellings(workspace)); err != nil {
		return err
	}
	readDeny, err := validateDeny(p.Deny)
	if err != nil {
		return err
	}
	if !readDeny {
		return policyInvalid("no Read deny rule for the ws config dir: refusing to start without one")
	}
	return nil
}

func validateAllow(allow, wsDirs []string) error {
	for _, r := range allow {
		tool, spec, hasSpec, err := parseRule(r)
		if err != nil {
			return err
		}
		switch {
		case tool == "Bash" && (!hasSpec || slices.Contains([]string{"*", "**", ":*"}, strings.TrimSpace(spec))):
			return policyInvalid("allow rule %q allows every command", r)
		case slices.Contains(fileToolNames, tool):
			if err = validateFileAllow(r, spec, hasSpec, wsDirs); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateDeny checks the deny rules and reports whether one denies Read of
// an absolute path.
func validateDeny(deny []string) (readDeny bool, err error) {
	for _, r := range deny {
		tool, spec, hasSpec, err := parseRule(r)
		if err != nil {
			return false, err
		}
		if !slices.Contains(fileToolNames, tool) || !hasSpec { // a bare deny of a whole tool is the strictest rule there is
			continue
		}
		if !strings.HasPrefix(spec, "//") || strings.Contains(strings.TrimSuffix(spec, "/**"), "*") {
			return false, policyInvalid("deny rule %q must use the // form: // plus the absolute path, with at most a trailing /**; other forms are silently ignored by claude", r)
		}
		readDeny = readDeny || tool == "Read"
	}
	return readDeny, nil
}

func validateFileAllow(rule, spec string, hasSpec bool, wsDirs []string) error {
	if !hasSpec {
		return policyInvalid("allow rule %q must be scoped to the workspace: write %s(//<workspace>/**)", rule, rule)
	}
	if !strings.HasPrefix(spec, "//") {
		return policyInvalid("allow rule %q must use the // form (// plus the absolute path); claude does not match other forms", rule)
	}
	path := "/" + strings.TrimSuffix(strings.TrimSuffix(spec[1:], "/**"), "/*")
	if slices.Contains(strings.Split(path, "/"), "..") || strings.ContainsAny(path, "*?[{") {
		return policyInvalid("allow rule %q reaches outside the workspace", rule)
	}
	for _, w := range wsDirs {
		if within(w, filepath.Clean(path)) {
			return nil
		}
	}
	return policyInvalid("allow rule %q is outside the workspace", rule)
}

// spellings are p as given and with symlinks resolved (macOS /var is
// /private/var), without duplicates.
func spellings(p string) []string {
	if p == "" {
		return nil
	}
	out := []string{filepath.Clean(p)}
	if r := resolvePath("/", p); r != "" && r != out[0] {
		out = append(out, r)
	}
	return out
}

// ScopeFileAllow replaces each bare file tool in allow with a rule for the
// workspace only, in the // form, for each spelling of the workspace.
func ScopeFileAllow(allow []string, workspace string) []string {
	out := make([]string, 0, len(allow))
	for _, r := range allow {
		if !slices.Contains(fileToolNames, r) {
			out = append(out, r)
			continue
		}
		for _, w := range spellings(workspace) {
			out = append(out, r+"("+ruleGlob(w)+")")
		}
	}
	return out
}

// ruleGlob is a directory as a rule path: "//abs/**".
func ruleGlob(dir string) string { return "/" + filepath.ToSlash(dir) + "/**" }

// ConfigDenyRules are deny rules for every path in protected: Read, Edit,
// Write, Glob and Grep, in the // form, as given and symlink-resolved. A
// directory is denied with /**, a file exactly, and a path that does not exist yet both ways.
//
// Deny wins over allow, and ws keeps the workspace inside its config dir, so
// a protected dir that holds the workspace cannot be one rule: its entries
// are denied one by one, except the one on the way to the workspace, which is
// entered the same way. Entries created after this call are not listed; the
// strict policy's allow list, scoped to the workspace, covers them.
func ConfigDenyRules(workspace string, protected ...string) []string {
	b := &denyBuilder{wsDirs: spellings(workspace), seen: map[string]bool{}}
	for _, p := range protected {
		if p == "" {
			continue
		}
		for _, sp := range spellings(p) {
			b.add(sp)
		}
	}
	return b.rules
}

// denyBuilder collects the rules of ConfigDenyRules.
type denyBuilder struct {
	wsDirs []string
	seen   map[string]bool
	rules  []string
}

// emit denies p for every file tool, once.
func (b *denyBuilder) emit(p string) {
	exact, glob := "/"+filepath.ToSlash(p), ruleGlob(p)
	specs := []string{exact, glob} // a path that is not there yet may become either
	if fi, err := os.Stat(p); err == nil {
		specs = []string{exact}
		if fi.IsDir() {
			specs = []string{glob}
		}
	}
	for _, tool := range fileToolNames {
		for _, spec := range specs {
			if r := tool + "(" + spec + ")"; !b.seen[r] {
				b.seen[r] = true
				b.rules = append(b.rules, r)
			}
		}
	}
}

// add denies p, or, when p holds the workspace, every entry of p but the way
// to the workspace.
func (b *denyBuilder) add(p string) {
	if !slices.ContainsFunc(b.wsDirs, func(w string) bool { return within(p, w) }) {
		b.emit(p)
		return
	}
	if slices.Contains(b.wsDirs, p) {
		return
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		return // nothing to list: the dir is not there to read
	}
	for _, e := range entries {
		b.add(filepath.Join(p, e.Name()))
	}
}

// VerifySettings reads the settings file back and checks it holds the
// permission rules that were meant: Claude Code ignores a file or a key it
// does not understand without a word, which would drop the deny list.
func VerifySettings(path string, want *Settings) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return policyInvalid("reading the settings back: %v", err)
	}
	var got struct {
		Permissions map[string]jsontext.Value `json:"permissions"`
	}
	if err = json.Unmarshal(raw, &got); err != nil {
		return policyInvalid("the settings file is not valid JSON: %v", err)
	}
	if got.Permissions == nil {
		return policyInvalid("the settings file has no permissions object")
	}
	for key := range got.Permissions {
		if key != "allow" && key != "deny" {
			return policyInvalid("unexpected key %s in permissions", key)
		}
	}
	for _, list := range []struct {
		name string
		want []string
	}{{"allow", want.Permissions.Allow}, {"deny", want.Permissions.Deny}} {
		var have []string
		if err = json.Unmarshal(got.Permissions[list.name], &have); err != nil {
			return policyInvalid("the %s list in the settings file is not a list of strings: %v", list.name, err)
		}
		if !slices.Equal(have, list.want) && (len(have) != 0 || len(list.want) != 0) {
			return policyInvalid("the %s list in the settings file differs from the rules ws meant to write", list.name)
		}
	}
	return nil
}

// writeAndVerify writes the settings with write and reads them back. A file
// that does not hold what was meant is removed, so claude never starts on it.
func writeAndVerify(path string, s *Settings, write func(string, Settings) error) error {
	if err := write(path, *s); err != nil {
		return err
	}
	if err := VerifySettings(path, s); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

// alwaysDangerous are commands that run or read anything the OS user can,
// whatever their arguments (permissions-research.md 2.5 and 3.6).
//
//nolint:gochecknoglobals // a read-only set
var alwaysDangerous = []string{
	"env", "xargs", "find", "sh", "bash", "zsh", "dash", "python", "python3", "node", "perl", "ruby", "php",
	"curl", "wget", "jq", "gh", "sed", "awk", "tar", "timeout", "ssh", "nc", "eval", "exec", "sudo", "su",
	"nohup", "watch", "docker", "kubectl", "npx", "npm", "yarn", "pip", "cargo",
}

// DangerousAllow lists the Bash allow rules that let a child run or read
// beyond what the rule seems to say: an interpreter, a wrapper, git without a
// subcommand (its -c and -C), go run, make with a free target, curl, gh.
func DangerousAllow(allow []string) []string {
	var out []string
	for _, r := range allow {
		tool, spec, hasSpec, err := parseRule(r)
		if err == nil && tool == "Bash" && hasSpec && dangerousBash(spec) {
			out = append(out, r)
		}
	}
	return out
}

// dangerousBash reports whether a Bash rule's command prefix runs or reads
// beyond what it seems to say.
func dangerousBash(spec string) bool {
	word, rest, _ := strings.Cut(strings.TrimSpace(spec), " ")
	next, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
	free := strings.HasPrefix(next, "*") || strings.HasPrefix(next, "-")
	switch {
	case slices.Contains(alwaysDangerous, word) || strings.HasPrefix(word, "python"):
		return true
	case word == "git" || word == "make":
		return free
	case word == "go":
		return strings.HasPrefix(next, "*") || slices.Contains([]string{"run", "generate", "install", "get", "work", "env"}, next)
	}
	return false
}

// RunPermissions are the rules ws writes into a headless child's settings:
// allow with its file tools scoped to the workspace, deny plus every ws file
// (the config dir, config.toml, secrets.env, the token file, the run's state
// dir; tokenFile is the WS_CLAUDE_TOKEN_FILE path, or ""). They are
// validated; an error is ErrPolicyInvalid and nothing should start.
func RunPermissions(allow, deny []string, workspace, configDir, stateDir, tokenFile string) (Permissions, error) {
	if configDir == "" {
		return Permissions{}, policyInvalid("no ws config dir is known, so it cannot be denied")
	}
	paths := []string{
		configDir, config.NewPaths(configDir).ConfigFile, filepath.Join(configDir, config.SecretsFile),
		filepath.Dir(DefaultTokenFile(configDir)), DefaultTokenFile(configDir),
		stateDir, tokenFile,
	}
	p := Permissions{
		Allow: ScopeFileAllow(allow, workspace),
		Deny:  slices.Concat(deny, ConfigDenyRules(workspace, paths...)),
	}
	if err := ValidatePermissions(p, workspace); err != nil {
		return Permissions{}, err
	}
	return p, nil
}
