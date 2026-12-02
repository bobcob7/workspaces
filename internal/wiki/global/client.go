// Package global is the client of the global wiki: the HTTP API that ws wiki
// serve speaks (protocol 1), the offline cache kept beside it, and the
// backend that hands both to the hub.
package global

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	json "encoding/json/v2"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/wikihttp"
)

// Reasons an UnreachableError carries (design: Degradation and offline cache).
const (
	reasonNotConfigured = "not_configured"
	reasonDial          = "dial"
	reasonTLS           = "tls"
	reasonTimeout       = "timeout"
	reasonAuth          = "auth"
	reasonProtocol      = "protocol"
	reasonServer        = "server"
)

const (
	defaultTimeout   = 15 * time.Second
	dialTimeout      = 10 * time.Second
	handshakeTimeout = 10 * time.Second
	headerTimeout    = 15 * time.Second
	maxJSONBytes     = 8 << 20
	maxPageBytes     = 2 << 20
	pagesRoute       = "/v1/wiki/pages/"
)

var (
	errPlainHTTP      = errors.New("plain http is allowed to a loopback host only")
	errNoPage         = errors.New("the answer has no page")
	errAnswerTooLarge = errors.New("the answer is over its limit")
	errNoErrorCode    = errors.New("the error answer has no known code")
)

// ClientOptions configures NewClient. HTTPClient replaces the transport the
// TLS fields build, for tests.
type ClientOptions struct {
	URL, CAFile, CertFile, KeyFile, Token string
	Timeout                               time.Duration
	HTTPClient                            *http.Client
}

// Client speaks protocol 1 to one global wiki server.
type Client struct {
	base    *url.URL
	token   string
	timeout time.Duration
	http    *http.Client
}

// NewClient returns the client for opts. It fails with an UnreachableError
// (reason not_configured or tls) when the URL or the TLS files are unusable.
func NewClient(opts ClientOptions) (*Client, error) { //nolint:gocritic // hugeParam: the design fixes this value parameter.
	base, err := endpointURL(opts.URL)
	if err != nil {
		return nil, err
	}
	hc := opts.HTTPClient
	if hc == nil {
		transport, err := newTransport(opts)
		if err != nil {
			return nil, &wiki.UnreachableError{Reason: reasonTLS, Endpoint: opts.URL, Err: err}
		}
		hc = &http.Client{Transport: transport}
	}
	return &Client{base: base, token: opts.Token, timeout: timeoutOf(opts.Timeout), http: hc}, nil
}

// IsLoopbackHost is true for localhost and for loopback IP addresses.
func IsLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// endpointURL parses the server URL: https, or http to a loopback host.
func endpointURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, &wiki.UnreachableError{Reason: reasonNotConfigured}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, &wiki.UnreachableError{Reason: reasonNotConfigured, Endpoint: raw, Err: err}
	}
	if u.Scheme == "https" || (u.Scheme == "http" && IsLoopbackHost(u.Hostname())) {
		return u, nil
	}
	return nil, &wiki.UnreachableError{Reason: reasonTLS, Endpoint: raw, Err: errPlainHTTP}
}

// newTransport is the TLS 1.3 transport for opts' CA and client certificate.
func newTransport(opts ClientOptions) (*http.Transport, error) { //nolint:gocritic // hugeParam: the design fixes this value parameter.
	conf := &tls.Config{MinVersion: tls.VersionTLS13}
	if opts.CAFile != "" {
		pool, err := caPool(opts.CAFile)
		if err != nil {
			return nil, err
		}
		conf.RootCAs = pool
	}
	if opts.CertFile != "" {
		pair, err := tls.LoadX509KeyPair(opts.CertFile, opts.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("loading the client certificate: %w", err)
		}
		conf.Certificates = []tls.Certificate{pair}
	}
	dialer := &net.Dialer{Timeout: dialTimeout}
	return &http.Transport{
		DialContext:           dialer.DialContext,
		TLSClientConfig:       conf,
		TLSHandshakeTimeout:   handshakeTimeout,
		ResponseHeaderTimeout: headerTimeout,
	}, nil
}

// caPool reads the PEM bundle at file.
func caPool(file string) (*x509.CertPool, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("reading the CA file: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		return nil, fmt.Errorf("the CA file %s has no certificates", file)
	}
	return pool, nil
}

func timeoutOf(d time.Duration) time.Duration {
	if d <= 0 {
		return defaultTimeout
	}
	return d
}

// Health is the server's health answer.
func (c *Client) Health(ctx context.Context) (wikihttp.HealthAnswer, error) {
	var out wikihttp.HealthAnswer
	err := c.call(ctx, http.MethodGet, "/v1/wiki/health", nil, nil, &out, maxJSONBytes)
	return out, err
}

// GetPage is the page with id, with its body.
func (c *Client) GetPage(ctx context.Context, id string) (wikihttp.Page, error) {
	if !wiki.ValidID(id) {
		return wikihttp.Page{}, fmt.Errorf("page id %q: %w", id, wiki.ErrInvalid)
	}
	var out wikihttp.PageAnswer
	if err := c.call(ctx, http.MethodGet, pagesRoute+id, nil, nil, &out, maxPageBytes); err != nil {
		return wikihttp.Page{}, err
	}
	if out.Page == nil {
		return wikihttp.Page{}, c.failure(reasonProtocol, errNoPage)
	}
	return *out.Page, nil
}

// ResolvePath is the summary of the page at path or alias.
func (c *Client) ResolvePath(ctx context.Context, path string) (wikihttp.Summary, error) {
	var out wikihttp.SummaryAnswer
	query := url.Values{"path": {path}}
	if err := c.call(ctx, http.MethodGet, "/v1/wiki/resolve", query, nil, &out, maxJSONBytes); err != nil {
		return wikihttp.Summary{}, err
	}
	return out.Page, nil
}

// ListPages is one page of the listing.
func (c *Client) ListPages(ctx context.Context, opts wiki.ListOptions) (wikihttp.PagesAnswer, error) {
	query := url.Values{}
	setIfSet(query, "prefix", opts.Prefix)
	setIfSet(query, "tag", opts.Tag)
	setIfSet(query, "cursor", opts.Cursor)
	if opts.Limit > 0 {
		query.Set("limit", strconv.Itoa(opts.Limit))
	}
	var out wikihttp.PagesAnswer
	err := c.call(ctx, http.MethodGet, "/v1/wiki/pages", query, nil, &out, maxJSONBytes)
	return out, err
}

// PutPage creates or replaces the page with id.
func (c *Client) PutPage(ctx context.Context, id string, write pageWrite) (wikihttp.PutAnswer, error) { //nolint:gocritic // hugeParam: the design fixes this value parameter.
	if !wiki.ValidID(id) {
		return wikihttp.PutAnswer{}, fmt.Errorf("page id %q: %w", id, wiki.ErrInvalid)
	}
	var out wikihttp.PutAnswer
	err := c.call(ctx, http.MethodPut, pagesRoute+id, nil, write, &out, maxPageBytes)
	return out, err
}

// MovePage moves the page with id to write.Path.
func (c *Client) MovePage(ctx context.Context, id string, write moveWrite) (wikihttp.MoveAnswer, error) {
	if !wiki.ValidID(id) {
		return wikihttp.MoveAnswer{}, fmt.Errorf("page id %q: %w", id, wiki.ErrInvalid)
	}
	var out wikihttp.MoveAnswer
	err := c.call(ctx, http.MethodPost, pagesRoute+id+"/move", nil, write, &out, maxPageBytes)
	return out, err
}

// DeletePage removes the page with id, unless baseETag is stale.
func (c *Client) DeletePage(ctx context.Context, id, baseETag string) (wikihttp.DeleteAnswer, error) {
	if !wiki.ValidID(id) {
		return wikihttp.DeleteAnswer{}, fmt.Errorf("page id %q: %w", id, wiki.ErrInvalid)
	}
	query := url.Values{}
	setIfSet(query, "base_etag", baseETag)
	var out wikihttp.DeleteAnswer
	err := c.call(ctx, http.MethodDelete, pagesRoute+id, query, nil, &out, maxJSONBytes)
	return out, err
}

// Search is the server's hits for the query text q.
func (c *Client) Search(ctx context.Context, q string, limit int, sortBy string) (wikihttp.SearchAnswer, error) {
	query := url.Values{"q": {q}}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	setIfSet(query, "sort", sortBy)
	var out wikihttp.SearchAnswer
	err := c.call(ctx, http.MethodGet, "/v1/wiki/search", query, nil, &out, maxJSONBytes)
	return out, err
}

// PageLinks is the outgoing links of the page with id, and its backlinks.
func (c *Client) PageLinks(ctx context.Context, id string) (wikihttp.LinksAnswer, error) {
	if !wiki.ValidID(id) {
		return wikihttp.LinksAnswer{}, fmt.Errorf("page id %q: %w", id, wiki.ErrInvalid)
	}
	var out wikihttp.LinksAnswer
	err := c.call(ctx, http.MethodGet, pagesRoute+id+"/links", nil, nil, &out, maxJSONBytes)
	return out, err
}

// Backlinks is the links on the server that point at target.
func (c *Client) Backlinks(ctx context.Context, target wiki.Summary) (wikihttp.BacklinksAnswer, error) { //nolint:gocritic // hugeParam: the design fixes this value parameter.
	query := url.Values{"scope": {target.Scope.String()}}
	setIfSet(query, "id", target.ID)
	setIfSet(query, "path", target.Path)
	setIfSet(query, "title", target.Title)
	var out wikihttp.BacklinksAnswer
	err := c.call(ctx, http.MethodGet, "/v1/wiki/backlinks", query, nil, &out, maxJSONBytes)
	return out, err
}

// Graph is the server's link graph for opts.
func (c *Client) Graph(ctx context.Context, opts links.GraphOptions) (wikihttp.Graph, error) {
	query := url.Values{"depth": {strconv.Itoa(opts.Depth)}}
	setIfSet(query, "root", opts.Root)
	if opts.Limit > 0 {
		query.Set("limit", strconv.Itoa(opts.Limit))
	}
	var out wikihttp.Graph
	err := c.call(ctx, http.MethodGet, "/v1/wiki/graph", query, nil, &out, maxJSONBytes)
	return out, err
}

// Changes is one page of the change feed after since (RFC 3339, "" for all).
func (c *Client) Changes(ctx context.Context, since string, limit int) (wikihttp.ChangesAnswer, error) {
	query := url.Values{"limit": {strconv.Itoa(limit)}}
	setIfSet(query, "since", since)
	var out wikihttp.ChangesAnswer
	err := c.call(ctx, http.MethodGet, "/v1/wiki/changes", query, nil, &out, maxJSONBytes)
	return out, err
}

// pageWrite is a PUT /v1/wiki/pages/{id} request.
type pageWrite struct {
	Path        string         `json:"path"`
	Title       string         `json:"title"`
	Tags        []string       `json:"tags"`
	Frontmatter map[string]any `json:"frontmatter"`
	Body        string         `json:"body"`
	BaseETag    *string        `json:"base_etag"`
	CreateOnly  bool           `json:"create_only"`
}

// moveWrite is a POST /v1/wiki/pages/{id}/move request.
type moveWrite struct {
	Path     string  `json:"path"`
	BaseETag *string `json:"base_etag"`
	Rewrite  bool    `json:"rewrite"`
}

// call is one request and its answer decoded into out.
func (c *Client) call(ctx context.Context, method, route string, query url.Values, body, out any, limit int64) error {
	payload, err := encodeBody(body)
	if err != nil {
		return err
	}
	data, err := c.roundTrip(ctx, method, route, query, payload, limit)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return c.failure(reasonProtocol, fmt.Errorf("decoding the answer: %w", err))
	}
	return nil
}

// encodeBody is body as JSON, or nil when there is no body.
func encodeBody(body any) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encoding the request: %w", err)
	}
	return data, nil
}

// roundTrip sends one request and returns the answer's body, or the failure.
func (c *Client) roundTrip(ctx context.Context, method, route string, query url.Values, payload []byte, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := c.request(ctx, method, route, query, payload)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.transportError(err)
	}
	defer resp.Body.Close()
	return c.answer(resp, limit)
}

func (c *Client) request(ctx context.Context, method, route string, query url.Values, payload []byte) (*http.Request, error) {
	u := c.base.JoinPath(route) //nolint:gosec // G125: route is a constant path and a validated page id.
	u.RawQuery = query.Encode()
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return nil, fmt.Errorf("building the request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return req, nil
}

// answer reads resp: the protocol header first, then the size limit, then the status.
func (c *Client) answer(resp *http.Response, limit int64) ([]byte, error) {
	if resp.Header.Get(wikihttp.HeaderProtocol) != strconv.Itoa(wikihttp.Protocol) {
		return nil, c.failure(reasonProtocol, fmt.Errorf("protocol %q, want %d", resp.Header.Get(wikihttp.HeaderProtocol), wikihttp.Protocol))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, c.transportError(err)
	}
	if int64(len(data)) > limit {
		return nil, c.failure(reasonProtocol, errAnswerTooLarge)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, c.statusError(resp.StatusCode, data)
	}
	return data, nil
}

// transportError is err as the reason it failed: timeout, tls or dial.
func (c *Client) transportError(err error) error {
	reason := reasonDial
	switch {
	case errors.Is(err, context.DeadlineExceeded), isNetTimeout(err):
		reason = reasonTimeout
	case isTLSFailure(err):
		reason = reasonTLS
	}
	return c.failure(reason, err)
}

func isNetTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// isTLSFailure is true for a certificate or handshake failure. crypto/tls
// reports a peer's alert only as text, so that is matched too.
func isTLSFailure(err error) bool {
	var verr *tls.CertificateVerificationError
	var header tls.RecordHeaderError
	if errors.As(err, &verr) || errors.As(err, &header) {
		return true
	}
	return strings.Contains(err.Error(), "tls: ")
}

// statusError is the failure an error answer stands for.
func (c *Client) statusError(status int, data []byte) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return c.failure(reasonAuth, nil)
	case status >= http.StatusInternalServerError:
		return c.failure(reasonServer, nil)
	}
	var envelope struct {
		Error wireError `json:"error"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return c.failure(reasonProtocol, fmt.Errorf("decoding the error answer: %w", err))
	}
	return c.apiError(envelope.Error)
}

// wireError is the {"error": …} envelope of an error answer.
type wireError struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details"`
}

// apiError maps an error answer's code to the wiki sentinel or typed error it means.
func (c *Client) apiError(e wireError) error {
	switch e.Code {
	case "wiki_invalid":
		return fmt.Errorf("%s: %w", e.Message, wiki.ErrInvalid)
	case "wiki_unknown":
		return fmt.Errorf("%s: %w", e.Message, wiki.ErrNotFound)
	case "wiki_full":
		return fmt.Errorf("%s: %w", e.Message, wiki.ErrFull)
	case "wiki_exists":
		return &wiki.ExistsError{ID: detailString(e.Details, "id")}
	case "wiki_conflict":
		return &wiki.ConflictError{ETag: detailString(e.Details, "etag"), Reason: "etag"}
	case "wiki_forbidden":
		return &wiki.ForbiddenError{Reason: detailString(e.Details, "reason")}
	}
	return c.failure(reasonProtocol, fmt.Errorf("%w: %q", errNoErrorCode, e.Code))
}

func detailString(details map[string]any, key string) string {
	value, _ := details[key].(string)
	return value
}

// failure is the UnreachableError for reason at this server.
func (c *Client) failure(reason string, err error) error {
	return &wiki.UnreachableError{Reason: reason, Endpoint: c.base.String(), Err: err}
}

func setIfSet(query url.Values, key, value string) {
	if value != "" {
		query.Set(key, value)
	}
}
