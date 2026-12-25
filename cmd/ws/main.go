// Command ws creates disposable workspaces for AI agents and shells.
package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/bobcob7/workspaces/internal/cli"
	"github.com/bobcob7/workspaces/internal/config"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// secretVars names the variables that hold the web password. No child process may inherit them.
func secretVars() []string {
	return []string{"WS_ONLINE_PASSWORD", "WS_ONLINE_PASSWORD_HASH"}
}

// dropSecrets removes the web password variables from this process.
func dropSecrets() {
	for _, name := range secretVars() {
		// Unsetenv only fails for a name that can't be a variable's.
		_ = os.Unsetenv(name)
	}
}

func main() {
	os.Exit(start(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

// start is main without the exit: it drops the secrets before anything can
// start a child, then runs the command.
func start(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	dropSecrets()
	return run(ctx, args, stdout, stderr)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	configs := config.NewLoader(os.Getenv, config.UserBaseDir)
	return cli.New(buildVersion(version, debug.ReadBuildInfo), os.Stdin, stdout, stderr, configs, os.Environ()).Run(ctx, args)
}

// buildVersion is the -ldflags version, or for a binary built without one,
// such as by go install, the module version or commit the Go toolchain
// recorded, so ws --version can tell builds apart.
func buildVersion(set string, read func() (*debug.BuildInfo, bool)) string {
	if set != "dev" {
		return set
	}
	info, ok := read()
	if !ok {
		return set
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	var revision, dirty string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				dirty = "-dirty"
			}
		}
	}
	if len(revision) < 7 {
		return set
	}
	return "dev-" + revision[:7] + dirty
}
