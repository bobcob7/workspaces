package cli

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/fsstore"
	"github.com/bobcob7/workspaces/internal/wiki/global"
	"github.com/bobcob7/workspaces/internal/wiki/wikihttp"
)

const (
	defaultWikiListen     = "127.0.0.1:8890"
	wikiReadHeaderTimeout = 10 * time.Second
	wikiShutdownTimeout   = 10 * time.Second
	wikiTokenMaxPerm      = 0o600
	wikiPagesDirName      = "pages"
)

// wikiServeOptions are ws wiki serve's flags.
type wikiServeOptions struct {
	dir, listen, tlsCert, tlsKey, clientCA, tokenFile string
}

// wikiListeningJSON is the line ws wiki serve prints once it listens.
type wikiListeningJSON struct {
	Listening string `json:"listening"`
	TLS       bool   `json:"tls"`
	MutualTLS bool   `json:"mutual_tls"`
}

// newWikiServeCmd is ws wiki serve, the reference server of the global wiki
// (ADR 0088). Hidden, like ws wiki.
func (a *App) newWikiServeCmd() *cobra.Command {
	var opts wikiServeOptions
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve a wiki directory as the global wiki, for tests and self-hosting",
		Args:  noArgs,
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			return a.runWikiServe(cmd.Context(), opts)
		}),
	}
	cmd.Flags().StringVar(&opts.dir, "dir", "", "directory of the wiki (required)")
	cmd.Flags().StringVar(&opts.listen, "listen", defaultWikiListen, "address to listen on")
	cmd.Flags().StringVar(&opts.tlsCert, "tls-cert", "", "PEM certificate, for TLS")
	cmd.Flags().StringVar(&opts.tlsKey, "tls-key", "", "PEM key of --tls-cert")
	cmd.Flags().StringVar(&opts.clientCA, "client-ca", "", "PEM bundle of the clients whose certificates are required")
	cmd.Flags().StringVar(&opts.tokenFile, "token-file", "", "file holding the bearer token (mode 0600 or tighter)")
	return cmd
}

// runWikiServe serves opts.dir until ctx ends or a signal stops it.
func (a *App) runWikiServe(ctx context.Context, opts wikiServeOptions) error { //nolint:gocritic // hugeParam: the flags are copied once per command.
	if opts.dir == "" {
		return usageErrorf("--dir is required")
	}
	var tlsConf *tls.Config
	if opts.usesTLS() {
		conf, err := buildServeTLS(opts)
		if err != nil {
			return err
		}
		tlsConf = conf
	}
	if err := checkServeListen(opts.listen, tlsConf != nil, opts.hasAuth()); err != nil {
		return err
	}
	token, err := readWikiToken(opts.tokenFile)
	if err != nil {
		return err
	}
	store, err := fsstore.Open(wiki.Scope{Kind: wiki.KindGlobal}, filepath.Join(opts.dir, wikiPagesDirName), opts.dir, fsstore.Options{Log: a.log, Now: a.now})
	if err != nil {
		return fmt.Errorf("opening the wiki at %s: %w", opts.dir, err)
	}
	handler := wikihttp.NewHandler(store, wikihttp.HandlerOptions{
		Token:   token,
		Log:     a.log,
		Version: a.version,
		Changes: wikihttp.NewFileChangeLog(opts.dir, a.now),
	})
	return a.serveWiki(ctx, handler, opts.listen, tlsConf)
}

// usesTLS is true when any TLS flag is set.
func (o *wikiServeOptions) usesTLS() bool {
	return o.tlsCert != "" || o.tlsKey != "" || o.clientCA != ""
}

// buildServeTLS is the server's TLS configuration from opts.
func buildServeTLS(opts wikiServeOptions) (*tls.Config, error) { //nolint:gocritic // hugeParam: the flags are copied once per command.
	if opts.tlsCert == "" || opts.tlsKey == "" {
		return nil, usageErrorf("--tls-cert and --tls-key go together")
	}
	pair, err := tls.LoadX509KeyPair(opts.tlsCert, opts.tlsKey)
	if err != nil {
		return nil, usageErrorf("loading the TLS certificate: %v", err)
	}
	conf := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair}}
	if opts.clientCA == "" {
		return conf, nil
	}
	pool, err := clientCAPool(opts.clientCA)
	if err != nil {
		return nil, err
	}
	conf.ClientCAs = pool
	conf.ClientAuth = tls.RequireAndVerifyClientCert
	return conf, nil
}

// clientCAPool reads the client CA bundle at file.
func clientCAPool(file string) (*x509.CertPool, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, usageErrorf("reading --client-ca: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		return nil, usageErrorf("--client-ca %s has no certificates", file)
	}
	return pool, nil
}

// hasAuth is true when clients must present a token or a client certificate.
func (o *wikiServeOptions) hasAuth() bool {
	return o.tokenFile != "" || o.clientCA != ""
}

// checkServeListen refuses a listener off loopback that is plain http, or that
// has neither a token nor a client CA, since the protocol's writes would be open.
func checkServeListen(listen string, useTLS, hasAuth bool) error {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return usageErrorf("--listen %q: %v", listen, err)
	}
	if global.IsLoopbackHost(host) {
		return nil
	}
	if !useTLS {
		return usageErrorf("refusing to serve plain http on %s: listen on a loopback address, or pass --tls-cert", listen)
	}
	if !hasAuth {
		return usageErrorf("refusing to serve %s without auth: pass --token-file or --client-ca", listen)
	}
	return nil
}

// readWikiToken is the bearer token in file: its first line. An empty name means no token.
func readWikiToken(file string) (string, error) {
	if file == "" {
		return "", nil
	}
	info, err := os.Stat(file)
	if err != nil {
		return "", usageErrorf("reading --token-file: %v", err)
	}
	if info.Mode().Perm()&^wikiTokenMaxPerm != 0 {
		return "", usageErrorf("--token-file %s is readable by others; chmod 600 it", file)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", usageErrorf("reading --token-file: %v", err)
	}
	first, _, _ := strings.Cut(string(data), "\n")
	token := strings.TrimSpace(first)
	if token == "" {
		return "", usageErrorf("--token-file %s is empty", file)
	}
	return token, nil
}

// serveWiki listens on addr and serves handler, printing the listening line,
// until ctx ends or a signal arrives; then it shuts down gracefully.
func (a *App) serveWiki(ctx context.Context, handler http.Handler, addr string, tlsConf *tls.Config) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", addr, err)
	}
	if tlsConf != nil {
		listener = tls.NewListener(listener, tlsConf)
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: wikiReadHeaderTimeout}
	announced := wikiListeningJSON{Listening: listener.Addr().String(), TLS: tlsConf != nil, MutualTLS: tlsConf != nil && tlsConf.ClientAuth == tls.RequireAndVerifyClientCert}
	if err := a.writeJSON(announced); err != nil {
		return closeAfter(listener, err)
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	select {
	case err := <-served:
		return fmt.Errorf("serving the wiki: %w", err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wikiShutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// closeAfter closes l and returns err.
func closeAfter(l net.Listener, err error) error {
	if closeErr := l.Close(); closeErr != nil {
		return fmt.Errorf("%w (and closing the listener: %w)", err, closeErr)
	}
	return err
}

// wikiSyncJSON is ws wiki sync's output.
type wikiSyncJSON struct {
	Fetched  int      `json:"fetched"`
	Removed  int      `json:"removed"`
	Pages    int      `json:"pages"`
	Bytes    int64    `json:"bytes"`
	Since    *string  `json:"since"`
	Warnings []string `json:"warnings"`
}

// newWikiSyncCmd is ws wiki sync: it pulls the global wiki's changes into the
// offline cache (ADR 0088). Hidden, like ws wiki.
func (a *App) newWikiSyncCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "sync",
		Short: "Pull the global wiki's changes into the offline cache",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			if !a.config.Wiki.Global.Enabled() {
				return wikiError(&wiki.UnreachableError{Reason: "not_configured"})
			}
			backend, err := a.globalBackend()
			if err != nil {
				return wikiError(err)
			}
			res, err := backend.Sync(cmd.Context())
			if err != nil {
				return wikiError(err)
			}
			return a.writeJSON(wikiSyncJSON{
				Fetched:  res.Fetched,
				Removed:  res.Removed,
				Pages:    res.Pages,
				Bytes:    res.Bytes,
				Since:    stringOrNil(res.Since),
				Warnings: emptySlice(slices.Concat(res.Warnings, a.warnings())),
			})
		})),
	}
}
