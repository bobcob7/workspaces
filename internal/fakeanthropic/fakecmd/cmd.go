// Package fakecmd implements the fake-anthropic command. See internal/fakeanthropic.
package fakecmd

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/fakeanthropic"
)

const (
	readHeaderTimeout = 10 * time.Second
	shutdownTimeout   = 5 * time.Second
)

// readyFile is the content of --ready-file: the base URLs of the two APIs.
type readyFile struct {
	API     string `json:"api"`
	Control string `json:"control"`
}

// options are the command's flags.
type options struct {
	config    string
	addr      string
	control   string
	readyFile string
}

// NewCommand returns the fake-anthropic command. It serves until its context is
// cancelled, then shuts down.
func NewCommand(logger *slog.Logger) *cobra.Command {
	var opts options
	cmd := &cobra.Command{
		Use:           "fake-anthropic",
		Short:         "Serve a deterministic, fault-injectable imitation of the Anthropic Messages API",
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			return run(cmd.Context(), cmd.OutOrStdout(), opts, logger)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.config, "config", "", "YAML config file; empty serves the default models and rules")
	f.StringVar(&opts.addr, "addr", "127.0.0.1:0", "API address; port 0 picks a free port")
	f.StringVar(&opts.control, "control", "127.0.0.1:0", "control API address; port 0 picks a free port")
	f.StringVar(&opts.readyFile, "ready-file", "", "file to write {\"api\",\"control\"} URLs to once both APIs listen")
	return cmd
}

func run(ctx context.Context, out io.Writer, opts options, logger *slog.Logger) error {
	cfg, err := loadConfig(opts.config)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	srv, err := fakeanthropic.New(cfg, logger)
	if err != nil {
		return fmt.Errorf("configuring server: %w", err)
	}
	api, err := listen(ctx, opts.addr)
	if err != nil {
		return err
	}
	control, err := listen(ctx, opts.control)
	if err != nil {
		return errors.Join(err, api.Close())
	}
	apiSrv := &http.Server{Handler: srv.API(), ReadHeaderTimeout: readHeaderTimeout}
	controlSrv := &http.Server{Handler: srv.Control(), ReadHeaderTimeout: readHeaderTimeout}
	go serve(logger, apiSrv, api)
	go serve(logger, controlSrv, control)
	urls := readyFile{API: urlOf(api.Addr()), Control: urlOf(control.Addr())}
	if opts.readyFile != "" {
		if err := writeReady(opts.readyFile, urls); err != nil {
			return errors.Join(err, stop(ctx, apiSrv, controlSrv))
		}
	}
	if _, err := fmt.Fprintf(out, "API listening on %s\ncontrol API listening on %s\n", urls.API, urls.Control); err != nil {
		return errors.Join(err, stop(ctx, apiSrv, controlSrv))
	}
	<-ctx.Done()
	return stop(ctx, apiSrv, controlSrv)
}

func loadConfig(path string) (fakeanthropic.Config, error) {
	if path == "" {
		return fakeanthropic.DefaultConfig()
	}
	return fakeanthropic.LoadConfig(path)
}

func listen(ctx context.Context, addr string) (net.Listener, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listening on %s: %w", addr, err)
	}
	return ln, nil
}

func serve(logger *slog.Logger, srv *http.Server, ln net.Listener) {
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("serving", "addr", ln.Addr().String(), "error", err)
	}
}

// stop shuts the servers down, letting requests finish for a short while.
// Requests that still run after that, such as a hang fault, are closed.
func stop(ctx context.Context, servers ...*http.Server) error {
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	var errs []error
	for _, s := range servers {
		if err := s.Shutdown(sctx); err != nil {
			errs = append(errs, s.Close())
		}
	}
	return errors.Join(errs...)
}

// writeReady writes the ready file in one step: it is written under a
// temporary name and renamed, so a reader never sees half of it.
func writeReady(path string, urls readyFile) error {
	data, err := json.Marshal(urls)
	if err != nil {
		return fmt.Errorf("encoding ready file: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("writing ready file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("writing ready file: %w", err)
	}
	return nil
}

// urlOf is the base URL clients reach a listener at. Unspecified hosts become
// loopback.
func urlOf(addr net.Addr) string {
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return "http://" + addr.String()
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}
