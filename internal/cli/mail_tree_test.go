package cli

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/loop"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
	"github.com/bobcob7/workspaces/internal/workspace"
)

func TestMailTree_person(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tree := mailTree{state: state, log: slog.New(slog.DiscardHandler), self: localRef, workspaces: &workspaceStoreMock{
		ListFunc: func() ([]workspace.Workspace, error) {
			return []workspace.Workspace{
				{ID: "boss", Name: "Fix login", Hidden: true},
				{ID: "kid", Parent: "boss"},
				{ID: "far", Environment: "box"},
				{ID: "run"},
				{ID: "bad"},
			}, nil
		},
		SessionFunc: func(string) (workspace.Session, error) { return workspace.Session{}, workspace.ErrNoSession },
	}}
	data := loop.NewDataStore(state)
	require.NoError(t, data.WriteRunMark("run", loop.RunMark{Loop: "deps"}))
	require.NoError(t, data.WriteRunMark("kid", loop.RunMark{Loop: "deps"}))
	require.NoError(t, os.MkdirAll(filepath.Join(state, "bad"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(state, "bad", "loop.toml"), []byte("version = 99\n"), 0o600))
	view, err := tree.Snapshot()
	require.NoError(t, err)
	t.Run("Roots are the roots on this machine", func(t *testing.T) {
		assert.Equal(t, []string{"boss", "run", "bad"}, view.Roots())
	})
	t.Run("Relation is the tree's", func(t *testing.T) {
		for _, c := range [][2]string{{"kid", "boss"}, {"boss", "kid"}, {"kid", "run"}, {"nobody", "boss"}} {
			want, wantOK := tree.Relation(c[0], c[1])
			got, ok := view.Relation(c[0], c[1])
			assert.Equal(t, want, got, c)
			assert.Equal(t, wantOK, ok, c)
		}
	})
	t.Run("LoopRun is a root with a run mark", func(t *testing.T) {
		assert.True(t, tree.LoopRun("run"))
		assert.False(t, tree.LoopRun("boss"), "no mark")
		assert.False(t, tree.LoopRun("kid"), "not a root")
		assert.False(t, tree.LoopRun("nobody"))
	})
	t.Run("LoopRun takes a root with an unreadable mark for a loop run", func(t *testing.T) {
		assert.True(t, tree.LoopRun("bad"))
	})
	t.Run("Describe reads the record", func(t *testing.T) {
		got, ok := view.Describe("boss")
		assert.True(t, ok)
		assert.Equal(t, mailsvc.WorkspaceInfo{Name: "Fix login", Hidden: true, Runner: "claude"}, got)
		got, ok = view.Describe("kid")
		assert.True(t, ok)
		assert.Equal(t, mailsvc.WorkspaceInfo{Parent: "boss", Runner: "claude"}, got)
		_, ok = view.Describe("nobody")
		assert.False(t, ok)
	})
}

func TestMailTreeView_Describe(t *testing.T) {
	t.Parallel()
	exited := "completed"
	sessions := map[string]workspace.Session{
		"shell":  {Kind: workspace.SessionShell},
		"claude": {Kind: workspace.SessionClaude},
		"head":   {Kind: workspace.SessionRunner, Runner: workspace.RunnerClaudeHeadless},
		"ws":     {Kind: workspace.SessionRunner, Runner: workspace.RunnerWS},
		"old":    {Kind: workspace.SessionRunner},
	}
	// describe is the view of one workspace with id's session record and, when
	// status isn't nil, that status.json.
	describe := func(t *testing.T, id string, status []byte) (mailsvc.WorkspaceInfo, *workspaceStoreMock) {
		t.Helper()
		state := t.TempDir()
		if status != nil {
			require.NoError(t, os.MkdirAll(filepath.Join(state, id, "runner"), 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(state, id, "runner", "status.json"), status, 0o600))
		}
		store := &workspaceStoreMock{
			ListFunc: func() ([]workspace.Workspace, error) { return []workspace.Workspace{{ID: id}}, nil },
			SessionFunc: func(id string) (workspace.Session, error) {
				sess, ok := sessions[id]
				if !ok {
					return workspace.Session{}, workspace.ErrNoSession
				}
				return sess, nil
			},
		}
		view, err := mailTree{workspaces: store, state: state, log: slog.New(slog.DiscardHandler), self: localRef}.Snapshot()
		require.NoError(t, err)
		got, ok := view.Describe(id)
		require.True(t, ok)
		again, _ := view.Describe(id)
		assert.Equal(t, got, again)
		return got, store
	}
	running, ended := []byte(`{"version":1,"exit":null}`), []byte(`{"version":1,"exit":"`+exited+`"}`)
	for id, runner := range map[string]string{"none": "claude", "shell": "claude", "claude": "claude", "head": "claude-headless", "ws": "ws", "old": "ws"} {
		t.Run(id+" runs "+runner, func(t *testing.T) {
			for name, c := range map[string]struct {
				status []byte
				ended  bool
			}{"no status": {}, "no exit": {status: running}, "exit": {status: ended, ended: true}, "unreadable": {status: []byte("{")}} {
				got, store := describe(t, id, c.status)
				assert.Equal(t, runner, got.Runner, name)
				assert.Equal(t, c.ended && runner != "claude", got.Ended, name)
				assert.Len(t, store.SessionCalls(), 1, "read once per view")
			}
		})
	}
}

func TestMailTreeView_Describe_unreadable(t *testing.T) {
	t.Parallel()
	// describe is the view of workspace ws-1, whose session read returns sess
	// and err, and what the tree logged.
	describe := func(t *testing.T, sess workspace.Session, err error, status []byte) (mailsvc.WorkspaceInfo, string) {
		t.Helper()
		state := t.TempDir()
		if status != nil {
			require.NoError(t, os.MkdirAll(filepath.Join(state, "ws-1", "runner"), 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(state, "ws-1", "runner", "status.json"), status, 0o600))
		}
		store := &workspaceStoreMock{
			ListFunc:    func() ([]workspace.Workspace, error) { return []workspace.Workspace{{ID: "ws-1"}}, nil },
			SessionFunc: func(string) (workspace.Session, error) { return sess, err },
		}
		var logged bytes.Buffer
		view, snapErr := mailTree{workspaces: store, state: state, log: slog.New(slog.NewTextHandler(&logged, nil)), self: localRef}.Snapshot()
		require.NoError(t, snapErr)
		got, ok := view.Describe("ws-1")
		require.True(t, ok)
		return got, logged.String()
	}
	t.Run("a session record that can't be read is marked and logged", func(t *testing.T) {
		t.Parallel()
		got, logged := describe(t, workspace.Session{}, errors.New("unknown key colour"), nil)
		assert.True(t, got.Unreadable)
		assert.Equal(t, mailsvc.RunnerClaude, got.Runner)
		assert.False(t, got.Ended)
		assert.Contains(t, logged, "unknown key colour")
		assert.Contains(t, logged, "ws-1")
	})
	t.Run("no session record is claude's, and says nothing", func(t *testing.T) {
		t.Parallel()
		got, logged := describe(t, workspace.Session{}, workspace.ErrNoSession, nil)
		assert.False(t, got.Unreadable)
		assert.Empty(t, logged)
	})
	t.Run("a status that can't be read is logged, and is not an end", func(t *testing.T) {
		t.Parallel()
		got, logged := describe(t, workspace.Session{Kind: workspace.SessionRunner}, nil, []byte("{"))
		assert.False(t, got.Ended)
		assert.False(t, got.Unreadable, "how it runs is known")
		assert.Contains(t, logged, "parsing status.json")
	})
	t.Run("a runner with no status yet says nothing", func(t *testing.T) {
		t.Parallel()
		_, logged := describe(t, workspace.Session{Kind: workspace.SessionRunner}, nil, nil)
		assert.Empty(t, logged)
	})
}

// recordedTree is a mailTree over a real workspace store with n workspaces in
// threes, a root and two children. Each root has notes to the person and each
// child asks its parent asks times.
func recordedTree(tb testing.TB, n, notes, asks int) (mailTree, *mailsvc.Service) {
	tb.Helper()
	dir := tb.TempDir()
	root, state := filepath.Join(dir, "workspaces"), filepath.Join(dir, "state")
	log := slog.New(slog.DiscardHandler)
	for i := range n {
		id, parent := fmt.Sprintf("ws-%04d", i), ""
		if i%3 != 0 {
			parent = fmt.Sprintf("parent = %q\n", fmt.Sprintf("ws-%04d", i-i%3))
		}
		path := filepath.Join(root, id)
		require.NoError(tb, os.MkdirAll(path, 0o700))
		require.NoError(tb, os.MkdirAll(filepath.Join(state, id), 0o700))
		record := fmt.Sprintf("version = 3\nid = %q\npath = %q\ncreated_at = 2026-12-01T00:00:00Z\n%s", id, path, parent)
		require.NoError(tb, os.WriteFile(filepath.Join(state, id, "workspace.toml"), []byte(record), 0o600))
	}
	asked := time.Now().Add(-time.Hour)
	for i := 0; i < n; i += 3 {
		boss := fmt.Sprintf("ws-%04d", i)
		var lines []byte
		seq := 0
		add := func(kind mail.Kind, from string, to mail.Party) {
			seq++
			line, err := json.Marshal(map[string]any{"message": mail.Message{
				V: mail.Version, ID: fmt.Sprintf("m-%s-%d", boss, seq), Seq: int64(seq), Kind: kind,
				From: mail.Party{Kind: mail.PartyAgent, Workspace: from}, To: to, Body: "some text", CreatedAt: asked,
			}})
			require.NoError(tb, err)
			lines = append(append(lines, line...), '\n')
		}
		for range notes {
			add(mail.KindNote, boss, mail.Party{Kind: mail.PartyPerson})
		}
		for kid := i + 1; kid < min(i+3, n); kid++ {
			for range asks {
				add(mail.KindQuestion, fmt.Sprintf("ws-%04d", kid), mail.Party{Kind: mail.PartyAgent, Workspace: boss})
			}
		}
		require.NoError(tb, os.MkdirAll(filepath.Join(state, boss, "mail"), 0o700))
		require.NoError(tb, os.WriteFile(filepath.Join(state, boss, "mail", "log.jsonl"), lines, 0o600))
	}
	tree := mailTree{workspaces: workspace.New(log, nil, nil, nil, root, state), state: state, log: log, self: localRef}
	svc := mailsvc.New(mail.NewFileStore(state, nil), tree, &mailNotifier{}, time.Now, mailsvc.WithPerson())
	return tree, svc
}

type mailNotifier struct{}

func (*mailNotifier) Notify(string) {}

func TestMailTree_feed(t *testing.T) {
	t.Parallel()
	person := mailsvc.Identity{Kind: mailapi.KindPerson}
	t.Run("a feed lists the workspaces once, child questions and all", func(t *testing.T) {
		tree, _ := recordedTree(t, 9, 2, 3)
		list, err := tree.workspaces.List()
		require.NoError(t, err)
		store := &workspaceStoreMock{
			ListFunc:    func() ([]workspace.Workspace, error) { return list, nil },
			SessionFunc: tree.workspaces.Session,
		}
		tree.workspaces = store
		svc := mailsvc.New(mail.NewFileStore(tree.state, nil), tree, &mailNotifier{}, time.Now, mailsvc.WithPerson())
		got, err := svc.Feed(t.Context(), person, mailapi.FeedRequest{})
		require.NoError(t, err)
		assert.Len(t, got.Items, 3*(2+2*3))
		assert.Len(t, store.ListCalls(), 1)
	})
	t.Run("a failed listing fails the feed", func(t *testing.T) {
		tree, _ := recordedTree(t, 3, 1, 0)
		tree.workspaces = &workspaceStoreMock{ListFunc: func() ([]workspace.Workspace, error) { return nil, errors.New("disk") }}
		svc := mailsvc.New(mail.NewFileStore(tree.state, nil), tree, &mailNotifier{}, time.Now, mailsvc.WithPerson())
		_, err := svc.Feed(t.Context(), person, mailapi.FeedRequest{})
		require.Error(t, err)
	})
}

// BenchmarkMailFeed reads real records and logs: 200 roots, each with two
// children and 50 notes to the person, and each child with 3 questions.
func BenchmarkMailFeed(b *testing.B) {
	_, svc := recordedTree(b, 600, 50, 3)
	person := mailsvc.Identity{Kind: mailapi.KindPerson}
	got, err := svc.Feed(b.Context(), person, mailapi.FeedRequest{})
	require.NoError(b, err)
	require.Len(b, got.Items, 200*(50+2*3))
	for b.Loop() {
		_, err = svc.Feed(b.Context(), person, mailapi.FeedRequest{})
		require.NoError(b, err)
	}
}
