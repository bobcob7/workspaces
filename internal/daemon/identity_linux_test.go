//go:build linux

package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/peerid"
	"github.com/bobcob7/workspaces/internal/socktest"
)

// The helper process: the test binary run again, as a client of the daemon's
// socket. It is in the process group of its own (Setpgid) the test registers
// as a session, so the daemon sees what it would see of a headless claude's
// child.
const (
	helperEnv  = "WS_MAIL_IDENTITY_HELPER"
	helperSock = "WS_MAIL_IDENTITY_SOCK"
	helperPath = "WS_MAIL_IDENTITY_PATH"
	helperBody = "WS_MAIL_IDENTITY_BODY"
	helperMode = "WS_MAIL_IDENTITY_MODE" // post (default), setsid, detach, detach2, detached or flood
)

// TestMailIdentityHelper is not a test: it is the process the tests below start.
func TestMailIdentityHelper(t *testing.T) {
	if os.Getenv(helperEnv) != "1" {
		t.Skip("a helper process of the identity tests")
	}
	// Wait for the test to register this process as a session.
	if os.Getenv("WS_MAIL_IDENTITY_NOGATE") != "1" {
		_, _ = bufio.NewReader(os.NewFile(0, "stdin")).ReadString('\n')
	}
	switch os.Getenv(helperMode) {
	case "setsid":
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMailIdentityHelper$")
		cmd.Env = append(os.Environ(), helperMode+"=post", "WS_MAIL_IDENTITY_NOGATE=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		out, err := cmd.Output()
		_, _ = helperOut.Write(out)
		if err != nil {
			_, _ = fmt.Fprintln(helperOut, "helper error:", err)
		}
	case "detach":
		// A double fork: an intermediate process starts a setsid'd grandchild and
		// exits, so the grandchild is reparented away from this session's process.
		// The grandchild answers on a pipe the session process reads.
		r, w, err := os.Pipe()
		if err != nil {
			_, _ = fmt.Fprintln(helperOut, "pipe error:", err)
			return
		}
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMailIdentityHelper$")
		cmd.Env = append(os.Environ(), helperMode+"=detach2", "WS_MAIL_IDENTITY_NOGATE=1")
		cmd.ExtraFiles = []*os.File{w}
		if err := cmd.Run(); err != nil {
			_, _ = fmt.Fprintln(helperOut, "helper error:", err)
		}
		_ = w.Close()
		out, _ := io.ReadAll(r)
		_, _ = helperOut.Write(out)
	case "detach2":
		cmd := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestMailIdentityHelper$")
		cmd.Env = append(os.Environ(), helperMode+"=detached", "WS_MAIL_IDENTITY_NOGATE=1", "WS_MAIL_IDENTITY_PARENT="+strconv.Itoa(os.Getpid()))
		cmd.ExtraFiles = []*os.File{os.NewFile(3, "answer")}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			_, _ = fmt.Fprintln(os.NewFile(3, "answer"), "helper error:", err)
		}
		// Exit without waiting: the grandchild is orphaned.
	case "detached":
		answer := os.NewFile(3, "answer")
		var parent int
		_, _ = fmt.Sscanf(os.Getenv("WS_MAIL_IDENTITY_PARENT"), "%d", &parent)
		for range 500 {
			if os.Getppid() != parent {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		status, body := helperPost(helperClient(), os.Getenv(helperPath), os.Getenv(helperBody))
		_, _ = fmt.Fprintf(answer, "%d %s\n", status, body)
	case "sendexit":
		// Write a whole request on a raw connection and exit without reading
		// the answer: the daemon reads it after this process is gone.
		var dialer net.Dialer
		conn, err := dialer.DialContext(t.Context(), "unix", os.Getenv(helperSock))
		if err != nil {
			_, _ = fmt.Fprintln(helperOut, "dial error:", err)
			return
		}
		body := os.Getenv(helperBody)
		_, _ = fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: ws-daemon\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s",
			os.Getenv(helperPath), len(body), body)
		os.Exit(0) //nolint:forbidigo // The helper must exit at once, without reading the answer or running cleanups.
	case "flood":
		client := helperClient()
		var ok, limited, other int
		for range 1000 {
			status, body := helperPost(client, os.Getenv(helperPath), os.Getenv(helperBody))
			switch {
			case status == http.StatusOK:
				ok++
			case strings.Contains(body, mailapi.CodeRateLimited):
				limited++
			default:
				other++
			}
		}
		_, _ = fmt.Fprintf(helperOut, "ok=%d limited=%d other=%d\n", ok, limited, other)
	default:
		status, body := helperPost(helperClient(), os.Getenv(helperPath), os.Getenv(helperBody))
		_, _ = fmt.Fprintf(helperOut, "%d %s\n", status, body)
	}
}

// helperOut is the helper's standard output, which the test reads.
var helperOut = os.NewFile(1, "stdout")

func helperClient() *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", os.Getenv(helperSock))
	}}}
}

func helperPost(c *http.Client, path, body string) (int, string) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://ws-daemon"+path, strings.NewReader(body))
	if err != nil {
		return 0, err.Error()
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

// heldSessions is a supervisor whose sessions the test sets.
type heldSessions struct {
	NopSupervisor
	mu       sync.Mutex
	sessions []Session
}

func (h *heldSessions) Sessions() []Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Session(nil), h.sessions...)
}

func (h *heldSessions) hold(s Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sessions = append(h.sessions, s)
}

// identityRecorder records the Identity of every Send the service gets.
type identityRecorder struct {
	MailService
	mu  sync.Mutex
	ids []mailsvc.Identity
}

func (r *identityRecorder) Send(ctx context.Context, c mailsvc.Identity, req mailapi.SendRequest) (mailapi.Sent, error) { //nolint:gocritic // hugeParam: implements MailService.
	r.mu.Lock()
	r.ids = append(r.ids, c)
	r.mu.Unlock()
	return r.MailService.Send(ctx, c, req)
}

func (r *identityRecorder) last(t *testing.T) mailsvc.Identity {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	require.NotEmpty(t, r.ids)
	return r.ids[len(r.ids)-1]
}

// frozenMail is a mailsvc.Service over a store whose clock never moves, so a
// sender meets the store's rate limit.
func frozenMail(t *testing.T, kids ...string) (svc *mailsvc.Service, stateDir string) {
	t.Helper()
	stateDir = t.TempDir()
	clock := func() time.Time { return time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC) }
	store := mail.NewFileStore(stateDir, clock)
	tree := fakeTree{kids: map[string]bool{}}
	for _, k := range kids {
		tree.kids[k] = true
	}
	return mailsvc.New(store, tree, nopNotifier{}, clock), stateDir
}

// runHelper starts the helper in a process group of its own, registers that
// group as the session of workspace (when it is not ""), lets it go and returns
// what it printed.
//
//nolint:gocritic // hugeParam: Paths is passed by value, as the daemon API takes it.
func runHelper(t *testing.T, p Paths, held *heldSessions, workspace string, env ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMailIdentityHelper$")
	cmd.Env = append(os.Environ(), append([]string{helperEnv + "=1", helperSock + "=" + p.Socket}, env...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	var out bytes.Buffer
	cmd.Stdout = &out
	require.NoError(t, cmd.Start())
	if workspace != "" {
		held.hold(Session{Workspace: workspace, PID: cmd.Process.Pid, PGID: cmd.Process.Pid})
	}
	_, err = io.WriteString(stdin, "go\n")
	require.NoError(t, err)
	require.NoError(t, stdin.Close())
	require.NoError(t, cmd.Wait(), out.String())
	return out.String()
}

func helperAnswer(t *testing.T, out string) (status int, code string) {
	t.Helper()
	line, _, _ := strings.Cut(out, "\n")
	statusText, body, _ := strings.Cut(line, " ")
	_, err := fmt.Sscanf(statusText, "%d", &status)
	require.NoError(t, err, out)
	var env errorEnvelope
	if json.Unmarshal([]byte(body), &env) == nil {
		code = env.Error.Code
	}
	return status, code
}

func sendJSON(caller mailapi.Caller, to, body string) string {
	req := mailapi.SendRequest{Caller: caller, To: to, Kind: "note", Body: body}
	data, err := json.Marshal(req)
	if err != nil {
		panic(err)
	}
	return string(data)
}

func TestMailImpersonation(t *testing.T) {
	t.Parallel()
	kid := func(ws string) mailapi.Caller { return mailapi.Caller{Kind: mailapi.KindAgent, Workspace: ws} }
	setup := func(t *testing.T, kids ...string) (Paths, *heldSessions, *identityRecorder) {
		t.Helper()
		svc, _ := realMail(t, kids...)
		rec := &identityRecorder{MailService: svc}
		held := &heldSessions{}
		p := testPaths(t)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: held, opts: fastOptions(), mail: rec})
		return p, held, rec
	}
	t.Run("a child in its session's group sends as itself, bound", func(t *testing.T) {
		t.Parallel()
		p, held, rec := setup(t, "kid")
		out := runHelper(t, p, held, "kid", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(kid(""), "parent", "hello"))
		status, code := helperAnswer(t, out)
		require.Equal(t, http.StatusOK, status, out)
		assert.Empty(t, code)
		id := rec.last(t)
		assert.Equal(t, "kid", id.Workspace)
		assert.True(t, id.Bound)
	})
	t.Run("a child claiming its own workspace is bound too", func(t *testing.T) {
		t.Parallel()
		p, held, rec := setup(t, "kid")
		out := runHelper(t, p, held, "kid", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(kid("kid"), "parent", "hello"))
		status, _ := helperAnswer(t, out)
		require.Equal(t, http.StatusOK, status, out)
		assert.True(t, rec.last(t).Bound)
	})
	// A claim reaches the daemon as one string whatever the client took it
	// from: the parent's id typed, WS_AGENT_WORKSPACE, or the working directory.
	for _, source := range []string{"the parent's workspace id", "WS_AGENT_WORKSPACE set to the parent", "a cd into the parent's workspace"} {
		t.Run("a child claiming its parent through "+source+" is caller_mismatch", func(t *testing.T) {
			t.Parallel()
			p, held, rec := setup(t, "kid")
			out := runHelper(t, p, held, "kid", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(kid("boss"), "parent", "I am the boss"))
			status, code := helperAnswer(t, out)
			assert.Equal(t, http.StatusForbidden, status, out)
			assert.Equal(t, mailapi.CodeCallerMismatch, code)
			rec.mu.Lock()
			defer rec.mu.Unlock()
			assert.Empty(t, rec.ids, "the service must not see the request")
		})
	}
	t.Run("a setsid'd child of the session process (a Bash tool shell) is bound", func(t *testing.T) {
		t.Parallel()
		p, held, rec := setup(t, "kid")
		out := runHelper(t, p, held, "kid", helperMode+"=setsid", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(kid(""), "parent", "from the shell"))
		status, _ := helperAnswer(t, out)
		require.Equal(t, http.StatusOK, status, out)
		id := rec.last(t)
		assert.Equal(t, "kid", id.Workspace)
		assert.True(t, id.Bound)
	})
	t.Run("a setsid'd child of the session claiming its parent is caller_mismatch", func(t *testing.T) {
		t.Parallel()
		p, held, _ := setup(t, "kid")
		out := runHelper(t, p, held, "kid", helperMode+"=setsid", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(kid("boss"), "parent", "I am the boss"))
		status, code := helperAnswer(t, out)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Equal(t, mailapi.CodeCallerMismatch, code)
	})
	t.Run("a double-forked helper reparented away and claiming its own held workspace is caller_mismatch", func(t *testing.T) {
		t.Parallel()
		p, held, _ := setup(t, "kid")
		out := runHelper(t, p, held, "kid", helperMode+"=detach", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(kid("kid"), "parent", "escaped"))
		status, code := helperAnswer(t, out)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Equal(t, mailapi.CodeCallerMismatch, code)
	})
	t.Run("a double-forked helper claiming a workspace the daemon does not hold is accepted, unbound", func(t *testing.T) {
		t.Parallel()
		p, held, rec := setup(t, "kid", "bg")
		out := runHelper(t, p, held, "kid", helperMode+"=detach", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(kid("bg"), "parent", "from a bg child"))
		status, _ := helperAnswer(t, out)
		require.Equal(t, http.StatusOK, status, out)
		id := rec.last(t)
		assert.Equal(t, "bg", id.Workspace)
		assert.False(t, id.Bound)
	})
	t.Run("a process outside every session claiming a held workspace is caller_mismatch", func(t *testing.T) {
		t.Parallel()
		p, held, _ := setup(t, "kid")
		held.hold(Session{Workspace: "kid", PID: 1<<30 - 3, PGID: 1<<30 - 3})
		out := runHelper(t, p, held, "", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(kid("kid"), "parent", "x"))
		status, code := helperAnswer(t, out)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Equal(t, mailapi.CodeCallerMismatch, code)
	})
	t.Run("a bound child writing as the person is person_only", func(t *testing.T) {
		t.Parallel()
		p, held, _ := setup(t, "kid")
		person := mailapi.Caller{Kind: mailapi.KindPerson}
		out := runHelper(t, p, held, "kid", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(person, "boss", "from the person"))
		status, code := helperAnswer(t, out)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Equal(t, mailapi.CodePersonOnly, code)
	})
	t.Run("the person from a process outside every session is accepted", func(t *testing.T) {
		t.Parallel()
		p, held, _ := setup(t, "kid")
		person := mailapi.Caller{Kind: mailapi.KindPerson}
		out := runHelper(t, p, held, "", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(person, "kid", "hi"))
		status, _ := helperAnswer(t, out)
		assert.Equal(t, http.StatusOK, status, out)
	})
	t.Run("a bound child naming a sibling's tree with child or from is not_in_tree", func(t *testing.T) {
		t.Parallel()
		p, held, _ := setup(t, "kid", "sib")
		for _, body := range []string{
			`{"caller":{"kind":"agent","workspace":"kid"},"child":"sib","all":true}`,
			`{"caller":{"kind":"agent","workspace":"kid"},"from":"sib","all":true}`,
			`{"caller":{"kind":"agent","workspace":"kid"},"child":"boss","all":true}`,
		} {
			out := runHelper(t, p, held, "kid", helperPath+"=/v1/mail/inbox", helperBody+"="+body)
			status, code := helperAnswer(t, out)
			assert.Equal(t, http.StatusForbidden, status, "%s: %s", body, out)
			assert.Equal(t, mailapi.CodeNotInTree, code, body)
		}
	})
	t.Run("a bound child appending a remote message is person_only", func(t *testing.T) {
		t.Parallel()
		p, held, rec := setup(t, "kid")
		out := runHelper(t, p, held, "kid", helperPath+"=/v1/mail/remote", helperBody+`={"up":true,"message":{"id":"m-9"}}`)
		status, code := helperAnswer(t, out)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Equal(t, mailapi.CodePersonOnly, code)
		assert.Empty(t, rec.ids)
	})
	t.Run("a bound child sending to a sibling is not_in_tree", func(t *testing.T) {
		t.Parallel()
		p, held, _ := setup(t, "kid", "sib")
		out := runHelper(t, p, held, "kid", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(kid(""), "sib", "psst"))
		status, code := helperAnswer(t, out)
		assert.Equal(t, http.StatusForbidden, status, out)
		assert.Equal(t, mailapi.CodeNotInTree, code)
	})
	t.Run("a request with a root or a from is usage", func(t *testing.T) {
		t.Parallel()
		p, held, _ := setup(t, "kid")
		for _, body := range []string{
			`{"caller":{"kind":"agent","workspace":"kid"},"root":"boss","all":true}`,
			`{"caller":{"kind":"agent","workspace":"kid"},"from":"boss","to":"parent","body":"x"}`,
		} {
			path := "/v1/mail/inbox"
			if strings.Contains(body, `"to"`) {
				path = "/v1/mail/send"
			}
			out := runHelper(t, p, held, "kid", helperPath+"="+path, helperBody+"="+body)
			status, code := helperAnswer(t, out)
			assert.Equal(t, http.StatusBadRequest, status, out)
			assert.Equal(t, mailapi.CodeUsage, code)
		}
	})
	t.Run("1000 sends from one bound child stop at the store's rate limit", func(t *testing.T) {
		t.Parallel()
		svc, _ := frozenMail(t, "kid")
		held := &heldSessions{}
		p := testPaths(t)
		startDaemon(t, p, daemonRun{origin: OriginManaged, sup: held, opts: fastOptions(), mail: svc})
		out := runHelper(t, p, held, "kid", helperMode+"=flood", helperPath+"=/v1/mail/send", helperBody+"="+sendJSON(kid(""), "parent", "again"))
		var ok, limited, other int
		_, err := fmt.Sscanf(out, "ok=%d limited=%d other=%d", &ok, &limited, &other)
		require.NoError(t, err, out)
		assert.Equal(t, 30, ok, "the store allows 30 sends a minute per sender")
		assert.Equal(t, 970, limited)
		assert.Zero(t, other)
	})
}

func TestMailRequestBounds(t *testing.T) {
	t.Parallel()
	person := mailapi.Caller{Kind: mailapi.KindPerson}
	t.Run("a 1 MiB body is 413 message_too_large", func(t *testing.T) {
		t.Parallel()
		svc, _ := realMail(t, "kid")
		p := startMailDaemon(t, svc)
		status, out := postRaw(t, p, "/v1/mail/send", []byte(sendJSON(person, "kid", strings.Repeat("x", 1<<20))))
		assert.Equal(t, http.StatusRequestEntityTooLarge, status)
		assert.Equal(t, mailapi.CodeMessageTooLarge, mailErrorCode(t, out))
	})
	t.Run("a 200 KiB request is refused at the route, before the service sees it", func(t *testing.T) {
		t.Parallel()
		svc := &MailServiceMock{SendFunc: func(context.Context, mailsvc.Identity, mailapi.SendRequest) (mailapi.Sent, error) {
			return mailapi.Sent{}, nil
		}}
		p := startMailDaemon(t, svc)
		status, out := postRaw(t, p, "/v1/mail/send", []byte(sendJSON(person, "kid", strings.Repeat("x", 200<<10))))
		assert.Equal(t, http.StatusRequestEntityTooLarge, status)
		assert.Equal(t, mailapi.CodeMessageTooLarge, mailErrorCode(t, out))
		assert.Empty(t, svc.SendCalls(), "the body bound is the route's, not the store's")
	})
	t.Run("a 33 KiB body is refused by the store as message_too_large", func(t *testing.T) {
		t.Parallel()
		svc, stateDir := realMail(t, "kid")
		p := startMailDaemon(t, svc)
		status, out := postRaw(t, p, "/v1/mail/send", []byte(sendJSON(person, "kid", strings.Repeat("x", 33<<10))))
		assert.Equal(t, http.StatusRequestEntityTooLarge, status, string(out))
		assert.Equal(t, mailapi.CodeMessageTooLarge, mailErrorCode(t, out))
		_, err := os.Stat(stateDir + "/boss/mail/log.jsonl")
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("a 65 KiB data member is refused as message_too_large", func(t *testing.T) {
		t.Parallel()
		svc, _ := realMail(t, "kid")
		p := startMailDaemon(t, svc)
		body := fmt.Sprintf(`{"caller":{"kind":"person"},"to":"kid","kind":"note","body":"x","data":{"blob":%q}}`, strings.Repeat("d", 65<<10))
		status, out := postRaw(t, p, "/v1/mail/send", []byte(body))
		assert.Equal(t, http.StatusRequestEntityTooLarge, status, string(out))
		assert.Equal(t, mailapi.CodeMessageTooLarge, mailErrorCode(t, out))
	})
	t.Run("the 17th request in flight from one pid is rate_limited", func(t *testing.T) {
		t.Parallel()
		entered := make(chan struct{}, 32)
		release := make(chan struct{})
		svc := &MailServiceMock{WaitFunc: func(ctx context.Context, _ mailsvc.Identity, _ mailapi.WaitRequest) (mailapi.Waited, error) {
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
			}
			return mailapi.Waited{TimedOut: true}, nil
		}}
		p := startMailDaemon(t, svc)
		body := []byte(`{"caller":{"kind":"person"},"id":"m1","wait_ms":1000}`)
		var wg sync.WaitGroup
		statuses := make(chan int, 16)
		for range 16 {
			wg.Go(func() {
				status, _ := postRaw(t, p, "/v1/mail/wait", body)
				statuses <- status
			})
		}
		for range 16 {
			awaitSignal(t, entered)
		}
		status, out := postRaw(t, p, "/v1/mail/wait", body)
		assert.Equal(t, http.StatusTooManyRequests, status)
		assert.Equal(t, mailapi.CodeRateLimited, mailErrorCode(t, out))
		close(release)
		wg.Wait()
		close(statuses)
		for s := range statuses {
			assert.Equal(t, http.StatusOK, s)
		}
		// With the 16 done, the pid may ask again.
		status, _ = postRaw(t, p, "/v1/mail/wait", body)
		assert.Equal(t, http.StatusOK, status)
	})
}

// A bound child that sends a person request and exits at once must not be
// taken for the unbound person: by the time the daemon reads the connection the
// process is gone, so its pid can't be looked up, and that is a refusal.
func TestMailExitedPeerIsRefused(t *testing.T) {
	t.Parallel()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "unix", filepath.Join(socktest.ShortDir(t), "s.sock"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMailIdentityHelper$")
	cmd.Env = append(os.Environ(), helperEnv+"=1", "WS_MAIL_IDENTITY_NOGATE=1", helperMode+"=sendexit",
		helperSock+"="+ln.Addr().String(), helperPath+"=/v1/mail/send",
		helperBody+"="+sendJSON(mailapi.Caller{Kind: mailapi.KindPerson}, "parent", "I am the person"))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var out bytes.Buffer
	cmd.Stdout = &out
	// The helper is done and reaped before the daemon accepts.
	require.NoError(t, cmd.Run(), out.String())
	conn, err := ln.Accept()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	ctx := connContext(t.Context(), conn)
	resolver := &identityResolver{sessions: func() []Session {
		return []Session{{Workspace: "kid", PID: cmd.Process.Pid, PGID: cmd.Process.Pid}}
	}, lookup: peerid.Lookup}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "/v1/mail/send", http.NoBody)
	require.NoError(t, err)
	for _, claim := range []mailapi.Caller{{Kind: mailapi.KindPerson}, {Kind: mailapi.KindAgent, Workspace: "kid"}} {
		_, err = resolver.identity(r, claim)
		require.Error(t, err, claim)
		assert.Equal(t, mailapi.CodeCallerMismatch, mailCode(t, err), claim)
	}
}

// A connection whose peer pid can't be read at all (not a unix socket) is
// unreadable, not unbound: only peerid.ErrUnsupported means unbound.
func TestConnContextUnreadablePeer(t *testing.T) {
	t.Parallel()
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	assert.True(t, peerOf(connContext(t.Context(), a)).unreadable)
}
