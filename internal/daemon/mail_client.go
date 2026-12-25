package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bobcob7/workspaces/internal/mailapi"
)

// mailFeedCallSlack is how much longer than its wait a feed call may take
// before the client gives up. The daemon answers within the wait, so only a
// daemon that has stopped answering runs past it.
const mailFeedCallSlack = 10 * time.Second

// ErrUnresponsive is a daemon that took a call and stopped answering it.
var ErrUnresponsive = errors.New("the ws daemon stopped answering")

// receiptAnswer is the answer to Mail.Receipt.
type receiptAnswer struct {
	Recorded int `json:"recorded"`
}

// MailSend stores an instruction, note or answer (POST /v1/mail/send). Errors
// the service refuses with are *RemoteError carrying the mail error code;
// ErrNotRunning when nothing listens.
func (c *Client) MailSend(ctx context.Context, r mailapi.SendRequest) (mailapi.Sent, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	var out mailapi.Sent
	err := c.do(ctx, "POST", "/v1/mail/send", r, &out)
	return out, err
}

// MailAsk stores a question (POST /v1/mail/ask).
func (c *Client) MailAsk(ctx context.Context, r mailapi.AskRequest) (mailapi.Sent, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	var out mailapi.Sent
	err := c.do(ctx, "POST", "/v1/mail/ask", r, &out)
	return out, err
}

// MailReply stores the answer or decision for a message (POST /v1/mail/reply).
func (c *Client) MailReply(ctx context.Context, r mailapi.ReplyRequest) (mailapi.Sent, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	var out mailapi.Sent
	err := c.do(ctx, "POST", "/v1/mail/reply", r, &out)
	return out, err
}

// MailCancel stores a cancel (POST /v1/mail/cancel).
func (c *Client) MailCancel(ctx context.Context, r mailapi.CancelRequest) (mailapi.Sent, error) {
	var out mailapi.Sent
	err := c.do(ctx, "POST", "/v1/mail/cancel", r, &out)
	return out, err
}

// MailInbox lists the caller's messages (POST /v1/mail/inbox); it clears
// count_only, which has its own method.
func (c *Client) MailInbox(ctx context.Context, r mailapi.InboxRequest) (mailapi.Inbox, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	r.CountOnly = false
	var out mailapi.Inbox
	err := c.do(ctx, "POST", "/v1/mail/inbox", r, &out)
	return out, err
}

// MailCount is the inbox with count_only: the unread and question counts.
func (c *Client) MailCount(ctx context.Context, r mailapi.InboxRequest) (mailapi.Counts, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	r.CountOnly = true
	var out mailapi.Counts
	err := c.do(ctx, "POST", "/v1/mail/inbox", r, &out)
	return out, err
}

// MailWait blocks until a question has an answer or wait_ms passes
// (POST /v1/mail/wait).
func (c *Client) MailWait(ctx context.Context, r mailapi.WaitRequest) (mailapi.Waited, error) {
	var out mailapi.Waited
	err := c.do(ctx, "POST", "/v1/mail/wait", r, &out)
	return out, err
}

// MailReceipt records that the caller took or read messages and returns how
// many receipts it stored (POST /v1/mail/receipt).
func (c *Client) MailReceipt(ctx context.Context, r mailapi.ReceiptRequest) (int, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	var out receiptAnswer
	err := c.do(ctx, "POST", "/v1/mail/receipt", r, &out)
	return out.Recorded, err
}

// MailWatch long-polls for the mail rows of a workspace after a seq
// (POST /v1/mail/watch).
func (c *Client) MailWatch(ctx context.Context, r mailapi.WatchRequest) (mailapi.Watched, error) {
	var out mailapi.Watched
	err := c.do(ctx, "POST", "/v1/mail/watch", r, &out)
	return out, err
}

// MailRemote appends a message that crossed environments (POST /v1/mail/remote).
func (c *Client) MailRemote(ctx context.Context, r mailapi.RemoteRequest) (mailapi.RemoteResult, error) {
	var out mailapi.RemoteResult
	err := c.do(ctx, "POST", "/v1/mail/remote", r, &out)
	return out, err
}

// MailFeed lists the person's feed, and with wait_ms blocks until it changes
// (POST /v1/mail/feed). The call gives up mailFeedCallSlack after its wait,
// with ErrUnresponsive.
func (c *Client) MailFeed(ctx context.Context, r mailapi.FeedRequest) (mailapi.Feed, error) {
	limit := time.Duration(r.WaitMS)*time.Millisecond + c.feedSlack
	bounded, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var out mailapi.Feed
	err := c.do(bounded, "POST", "/v1/mail/feed", r, &out)
	// Our deadline, not the caller's: the daemon's fault. The cause isn't
	// wrapped, or it would read as the caller giving up.
	if err != nil && ctx.Err() == nil && errors.Is(bounded.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("%w: no answer within %s: %s", ErrUnresponsive, limit, err.Error())
	}
	return out, err
}

// MailItem is one feed item with its whole body (POST /v1/mail/item).
func (c *Client) MailItem(ctx context.Context, r mailapi.ItemRequest) (mailapi.FeedItem, error) {
	var out mailapi.FeedItem
	err := c.do(ctx, "POST", "/v1/mail/item", r, &out)
	return out, err
}

// MailWithdraw cancels an open question the caller asked (POST /v1/mail/withdraw).
func (c *Client) MailWithdraw(ctx context.Context, r mailapi.WithdrawRequest) (mailapi.Sent, error) {
	var out mailapi.Sent
	err := c.do(ctx, "POST", "/v1/mail/withdraw", r, &out)
	return out, err
}

// MailReport records what ws found out about the caller for the person, such
// as a loop run's block (POST /v1/mail/report).
func (c *Client) MailReport(ctx context.Context, r mailapi.ReportRequest) (mailapi.Sent, error) { //nolint:gocritic // hugeParam: the request is passed by value (design §4.9).
	var out mailapi.Sent
	err := c.do(ctx, "POST", "/v1/mail/report", r, &out)
	return out, err
}

// MailAllow approves a blocked action (POST /v1/mail/allow).
func (c *Client) MailAllow(ctx context.Context, r mailapi.AllowRequest) (mailapi.Sent, error) {
	var out mailapi.Sent
	err := c.do(ctx, "POST", "/v1/mail/allow", r, &out)
	return out, err
}
