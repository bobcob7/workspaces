package mailsvc

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

func TestPollSet_acquire(t *testing.T) {
	t.Run("a key holds up to the limit it asks for, and no more", func(t *testing.T) {
		p := newPollSet()
		var releases []func()
		for range personPolls {
			release, err := p.acquire("person", personPolls)
			require.NoError(t, err)
			releases = append(releases, release)
		}
		_, err := p.acquire("person", personPolls)
		assertCode(t, err, mailapi.CodeRateLimited)
		for _, release := range releases {
			release()
		}
		assert.Empty(t, p.slots)
	})
}

func TestService_newPoll(t *testing.T) {
	t.Run("the person holds 64 long-polls and the 65th is rate limited", func(t *testing.T) {
		f := newFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		for range personPolls {
			go func() {
				_, _ = f.svc.Watch(ctx, person, mailapi.WatchRequest{Workspace: "kid", WaitMS: 30000})
			}()
		}
		require.Eventually(t, func() bool { return f.svc.polls.active("person") == 64 }, 5*time.Second, 5*time.Millisecond)
		_, err := f.svc.Watch(ctx, person, mailapi.WatchRequest{Workspace: "kid", WaitMS: 30000})
		assertCode(t, err, mailapi.CodeRateLimited)
	})
	t.Run("an agent waiting on 5 questions can still block in its inbox", func(t *testing.T) {
		f := newFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		for range mail.MaxOpenAsks {
			q := f.ask(t, "kid")
			go func() { _, _ = f.svc.Wait(ctx, agent("kid"), mailapi.WaitRequest{ID: q, WaitMS: 60000}) }()
		}
		require.Eventually(t, func() bool { return f.svc.polls.active("wait:kid") == mail.MaxOpenAsks }, 5*time.Second, 5*time.Millisecond)
		_, err := f.svc.Inbox(ctx, agent("kid"), mailapi.InboxRequest{WaitMS: 20, Kinds: []string{"cancel"}})
		require.NoError(t, err)
		_, err = f.svc.Wait(ctx, agent("kid"), mailapi.WaitRequest{ID: f.mem.entries[0].ID, WaitMS: 1000})
		assertCode(t, err, mailapi.CodeRateLimited)
	})
}
