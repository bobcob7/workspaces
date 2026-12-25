package daemon

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/mailsvc"
)

// Request body bounds of the mail routes (design §4.9): a message may carry a
// 112 KiB payload in 128 KiB of JSON; every other request is small.
const (
	mailMessageBodyBytes = 128 << 10
	mailSmallBodyBytes   = 16 << 10
	// A report may carry a whole blocked command, which the service cuts.
	mailReportBodyBytes = 320 << 10
)

// MailIdentityFunc resolves who made a mail request from the request and the
// caller it claims (design §4.10).
type MailIdentityFunc func(r *http.Request, claim mailapi.Caller) (mailsvc.Identity, error)

// ServeOption customizes Serve.
type ServeOption func(*server)

// WithMail serves the mail routes with svc. Without it every /v1/mail request
// is answered 501.
func WithMail(svc MailService) ServeOption { return func(s *server) { s.mail = svc } }

// WithMailIdentity sets how a mail request's caller is resolved. The default
// binds the connection's peer process to a session the daemon started and
// checks the request's claim against it (design §4.10).
func WithMailIdentity(fn MailIdentityFunc) ServeOption {
	return func(s *server) { s.mailIdentity = fn }
}

// mailRoute is one mail operation: the request it decodes, how it finds the
// caller in it, and the service call it makes.
type mailRoute[Req, Resp any] struct {
	limit  int64
	caller func(*Req) mailapi.Caller
	call   func(context.Context, MailService, mailsvc.Identity, Req) (Resp, error)
}

// handler is the route as an http handler of s.
func (m mailRoute[Req, Resp]) handler(s *server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.mail == nil {
			writeError(w, http.StatusNotImplemented, "unavailable", "this daemon has no mail service", nil)
			return
		}
		release, ok := s.mailPeers.acquire(peerOf(r.Context()).pid)
		if !ok {
			w.Header().Set("Retry-After", "1")
			writeError(w, mailapi.Status(mailapi.CodeRateLimited), mailapi.CodeRateLimited,
				"this process has too many mail requests in flight", map[string]any{"retry_after_s": 1})
			return
		}
		defer release()
		s.mailInFlight.Add(1)
		defer s.mailInFlight.Add(-1)
		var req Req
		if !readMailBody(w, r, &req, m.limit) {
			return
		}
		id, err := s.resolveMailIdentity(r, m.caller(&req))
		if err != nil {
			writeMailFailure(w, err, s)
			return
		}
		ctx, cancel := s.mailContext(r.Context())
		defer cancel()
		resp, err := m.call(ctx, s.mail, id, req)
		if err != nil {
			writeMailFailure(w, err, s)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

func (s *server) resolveMailIdentity(r *http.Request, claim mailapi.Caller) (mailsvc.Identity, error) {
	if s.mailIdentity == nil {
		return mailsvc.Identity{}, mailapi.Errorf(mailapi.CodeInternal, "this daemon has no way to identify callers")
	}
	return s.mailIdentity(r, claim)
}

// mailContext is ctx, also ended when the daemon begins to shut down, so a
// blocked long-poll doesn't hold the shutdown.
func (s *server) mailContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	go func() {
		select {
		case <-s.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// readMailBody reads the request body (at most limit bytes) into v with the
// strict decoding of mailapi: an unknown member, such as a `from`, is `usage`.
// The body read is bounded in time, and the bound is lifted once it is read so
// a long-poll may wait.
func readMailBody(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	defer boundBodyRead(w)()
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			writeError(w, mailapi.Status(mailapi.CodeMessageTooLarge), mailapi.CodeMessageTooLarge, "the request body is too large", nil)
			return false
		}
		writeError(w, http.StatusBadRequest, mailapi.CodeUsage, "the request body could not be read", nil)
		return false
	}
	if err := mailapi.Decode(data, v); err != nil {
		writeError(w, http.StatusBadRequest, mailapi.CodeUsage, err.Error(), nil)
		return false
	}
	return true
}

// writeMailFailure answers a refusal of the mail service with its code, status
// and details. Anything that isn't a *mailapi.Error is `internal`, and says
// nothing of its cause.
func writeMailFailure(w http.ResponseWriter, err error, s *server) {
	if me, ok := errors.AsType[*mailapi.Error](err); ok {
		writeError(w, mailapi.Status(me.Code), me.Code, me.Message, me.Details)
		return
	}
	s.log.Error("mail request failed", "error", err)
	writeError(w, http.StatusInternalServerError, mailapi.CodeInternal, "the mail service failed", nil)
}

// mailRoutes registers POST /v1/mail/{op} on mux.
func (s *server) mailRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/mail/send", mailRoute[mailapi.SendRequest, mailapi.Sent]{
		limit:  mailMessageBodyBytes,
		caller: func(r *mailapi.SendRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.SendRequest) (mailapi.Sent, error) {
			return svc.Send(ctx, id, r)
		},
	}.handler(s))
	mux.HandleFunc("POST /v1/mail/ask", mailRoute[mailapi.AskRequest, mailapi.Sent]{
		limit:  mailMessageBodyBytes,
		caller: func(r *mailapi.AskRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.AskRequest) (mailapi.Sent, error) {
			return svc.Ask(ctx, id, r)
		},
	}.handler(s))
	mux.HandleFunc("POST /v1/mail/reply", mailRoute[mailapi.ReplyRequest, mailapi.Sent]{
		limit:  mailMessageBodyBytes,
		caller: func(r *mailapi.ReplyRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.ReplyRequest) (mailapi.Sent, error) {
			return svc.Reply(ctx, id, r)
		},
	}.handler(s))
	mux.HandleFunc("POST /v1/mail/cancel", mailRoute[mailapi.CancelRequest, mailapi.Sent]{
		limit:  mailSmallBodyBytes,
		caller: func(r *mailapi.CancelRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.CancelRequest) (mailapi.Sent, error) {
			return svc.Cancel(ctx, id, r)
		},
	}.handler(s))
	mux.HandleFunc("POST /v1/mail/inbox", s.handleMailInbox)
	mux.HandleFunc("POST /v1/mail/wait", mailRoute[mailapi.WaitRequest, mailapi.Waited]{
		limit:  mailSmallBodyBytes,
		caller: func(r *mailapi.WaitRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.WaitRequest) (mailapi.Waited, error) {
			return svc.Wait(ctx, id, r)
		},
	}.handler(s))
	mux.HandleFunc("POST /v1/mail/receipt", mailRoute[mailapi.ReceiptRequest, receiptAnswer]{
		limit:  mailSmallBodyBytes,
		caller: func(r *mailapi.ReceiptRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.ReceiptRequest) (receiptAnswer, error) {
			n, err := svc.Receipt(ctx, id, r)
			return receiptAnswer{Recorded: n}, err
		},
	}.handler(s))
	mux.HandleFunc("POST /v1/mail/watch", mailRoute[mailapi.WatchRequest, mailapi.Watched]{
		limit:  mailSmallBodyBytes,
		caller: func(r *mailapi.WatchRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.WatchRequest) (mailapi.Watched, error) {
			return svc.Watch(ctx, id, r)
		},
	}.handler(s))
	s.mailFeedRoutes(mux)
	s.mailReportRoute(mux)
	mux.HandleFunc("POST /v1/mail/remote", mailRoute[mailapi.RemoteRequest, mailapi.RemoteResult]{
		limit: mailMessageBodyBytes,
		// A remote append has no claim: it is resolved as the person, so a
		// process of a daemon-held session (bound) is refused person_only.
		caller: func(*mailapi.RemoteRequest) mailapi.Caller { return mailapi.Caller{Kind: mailapi.KindPerson} },
		call: func(ctx context.Context, svc MailService, _ mailsvc.Identity, r mailapi.RemoteRequest) (mailapi.RemoteResult, error) {
			// A remote append has no caller: the environment agent's own
			// connection is the person's, never bound to a session.
			return svc.AppendRemote(ctx, mailsvc.Identity{}, r)
		},
	}.handler(s))
}

// mailReportRoute registers the route that records what ws found out about the
// caller for the person, such as a loop run's block (design §7), and the one
// that approves a blocked action (design §10).
func (s *server) mailReportRoute(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/mail/report", mailRoute[mailapi.ReportRequest, mailapi.Sent]{
		limit:  mailReportBodyBytes,
		caller: func(r *mailapi.ReportRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.ReportRequest) (mailapi.Sent, error) {
			return svc.Report(ctx, id, r)
		},
	}.handler(s))
	mux.HandleFunc("POST /v1/mail/allow", mailRoute[mailapi.AllowRequest, mailapi.Sent]{
		limit:  mailSmallBodyBytes,
		caller: func(r *mailapi.AllowRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.AllowRequest) (mailapi.Sent, error) {
			return svc.Allow(ctx, id, r)
		},
	}.handler(s))
}

// mailFeedRoutes registers the person's feed and its item and withdraw
// routes on mux (design §8).
func (s *server) mailFeedRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/mail/feed", mailRoute[mailapi.FeedRequest, mailapi.Feed]{
		limit:  mailSmallBodyBytes,
		caller: func(r *mailapi.FeedRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.FeedRequest) (mailapi.Feed, error) {
			return svc.Feed(ctx, id, r)
		},
	}.handler(s))
	mux.HandleFunc("POST /v1/mail/item", mailRoute[mailapi.ItemRequest, mailapi.FeedItem]{
		limit:  mailSmallBodyBytes,
		caller: func(r *mailapi.ItemRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.ItemRequest) (mailapi.FeedItem, error) {
			return svc.Item(ctx, id, r)
		},
	}.handler(s))
	mux.HandleFunc("POST /v1/mail/withdraw", mailRoute[mailapi.WithdrawRequest, mailapi.Sent]{
		limit:  mailSmallBodyBytes,
		caller: func(r *mailapi.WithdrawRequest) mailapi.Caller { return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.WithdrawRequest) (mailapi.Sent, error) {
			return svc.Withdraw(ctx, id, r)
		},
	}.handler(s))
}

// handleMailInbox serves the inbox, or with count_only the counts.
func (s *server) handleMailInbox(w http.ResponseWriter, r *http.Request) {
	counting := false
	mailRoute[mailapi.InboxRequest, any]{
		limit:  mailSmallBodyBytes,
		caller: func(r *mailapi.InboxRequest) mailapi.Caller { counting = r.CountOnly; return r.Caller },
		call: func(ctx context.Context, svc MailService, id mailsvc.Identity, r mailapi.InboxRequest) (any, error) {
			if counting {
				return svc.Count(ctx, id, r)
			}
			return svc.Inbox(ctx, id, r)
		},
	}.handler(s)(w, r)
}
