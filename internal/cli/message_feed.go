package cli

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// maxReadIDs is how many messages one ws message read may mark (notifications design §8).
const maxReadIDs = 100

// csiSeq is a terminal control sequence that starts with ESC and a bracket,
// such as ESC[2J, which clears the screen.
var csiSeq = regexp.MustCompile(`\x1b\[[\x30-\x3f]*[\x20-\x2f]*[\x40-\x7e]`)

// ---- feed ----

type messageFeedOptions struct {
	wait    time.Duration
	version string
}

// feedJSON is the output of ws message feed --json (notifications design §8).
type feedJSON struct {
	Version  string             `json:"version"`
	Items    []mailapi.FeedItem `json:"items"`
	Warnings []string           `json:"warnings"`
}

func (a *App) newMessageFeedCmd() *cobra.Command {
	var opts messageFeedOptions
	cmd := &cobra.Command{
		Use:   "feed [--wait DUR] [--version V]",
		Short: "List what the person is told or asked, and wait for it to change",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 {
				return usageErrorf("%s takes no arguments, got %d", commandName(cmd), len(args))
			}
			return nil
		},
		RunE: runE(a.withConfig(func(cmd *cobra.Command, _ []string) error {
			return a.runMessageFeed(cmd.Context(), &opts)
		})),
	}
	f := cmd.Flags()
	f.DurationVar(&opts.wait, "wait", 0, "block up to this long for the feed to change, at most 30s")
	f.StringVar(&opts.version, "version", "", "the version of the feed you have; the answer waits while it is unchanged")
	return cmd
}

// runMessageFeed is one Mail.Feed call: the items the person is told or asked,
// at once, or after --wait when the feed is the same as --version.
func (a *App) runMessageFeed(ctx context.Context, opts *messageFeedOptions) error {
	if err := a.checkPerson(ctx); err != nil {
		return err
	}
	if opts.wait < 0 || opts.wait > maxMessageWait {
		return usageErrorf("--wait must be from 0 to %s, got %s", maxMessageWait, opts.wait)
	}
	req := mailapi.FeedRequest{Caller: personCaller(), Version: opts.version, WaitMS: opts.wait.Milliseconds()}
	feed, err := callMail(ctx, a, mailCall{}, func(c mailClient) (mailapi.Feed, error) { return c.MailFeed(ctx, req) })
	if err != nil {
		return err
	}
	if !a.global.json {
		return a.printFeedLines(feed.Items, feed.Warnings)
	}
	return a.writeJSON(feedJSON{Version: feed.Version, Items: feedItemsJSON(feed.Items), Warnings: a.warningsWith(feed.Warnings)})
}

// printFeedLines prints one line of text per item: its id, type, whether it is
// open or how it closed, the workspace, and the title.
func (a *App) printFeedLines(items []mailapi.FeedItem, warnings []string) error {
	for i := range items {
		it := &items[i]
		if _, err := fmt.Fprintf(a.stdout, "%s\t%s\t%s\t%s\t%s\n", it.ID, it.Type, feedStatus(it), oneLine(plainBody(it.Workspace)), plainText(it.Title)); err != nil {
			return fmt.Errorf("writing the feed: %w", err)
		}
	}
	for _, w := range warnings {
		fmt.Fprintf(a.stderr, "ws: warning: %s\n", w)
	}
	a.printWarnings()
	return nil
}

// feedStatus is "open", or how the item closed.
func feedStatus(it *mailapi.FeedItem) string {
	if it.Open {
		return "open"
	}
	if it.Closed == nil {
		return "closed"
	}
	return *it.Closed
}

// feedItemsJSON is items with every options list an array, never null, so the
// JSON keeps the keys of notifications design §8 for an item with no options.
func feedItemsJSON(items []mailapi.FeedItem) []mailapi.FeedItem {
	out := make([]mailapi.FeedItem, 0, len(items))
	for i := range items {
		it := items[i]
		if it.Options == nil {
			it.Options = []string{}
		}
		out = append(out, it)
	}
	return out
}

// warningsWith is the App's warnings and extra, never null.
func (a *App) warningsWith(extra []string) []string {
	w := slices.Concat(extra, a.warnings())
	if w == nil {
		return []string{}
	}
	return w
}

// plainBody is s as a terminal shows it: escape sequences are removed, a new
// line is kept, and other white space or control characters are a space or
// nothing. A title or body can't move the cursor or clear the screen.
func plainBody(s string) string {
	s = csiSeq.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

// plainText is s on one line, as a terminal shows it.
func plainText(s string) string {
	return oneLine(plainBody(s))
}

// ---- item ----

func (a *App) newMessageItemCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "item <ID>",
		Short: "Show one item of the feed, with its whole body",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usageErrorf("%s takes one message id, got %d arguments", commandName(cmd), len(args))
			}
			return nil
		},
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.runMessageItem(cmd.Context(), args[0])
		})),
	}
	return cmd
}

// runMessageItem prints one item of the feed. Unlike the feed, its body is
// whole.
func (a *App) runMessageItem(ctx context.Context, id string) error {
	if err := a.checkPerson(ctx); err != nil {
		return err
	}
	item, err := a.feedItem(ctx, id)
	if err != nil {
		return err
	}
	if !a.global.json {
		if err := a.printFeedLines([]mailapi.FeedItem{item}, nil); err != nil {
			return err
		}
		_, err := fmt.Fprintln(a.stdout, itemText(&item))
		if err != nil {
			return fmt.Errorf("writing the item: %w", err)
		}
		return nil
	}
	return a.writeJSON(feedItemsJSON([]mailapi.FeedItem{item})[0])
}

// itemText is what item prints under its line: its body, or for a blocked
// action the command an allow approves, with its hash.
func itemText(item *mailapi.FeedItem) string {
	b := item.Blocked
	if b == nil {
		return plainBody(item.Body)
	}
	text := plainBody(b.Command) + "\nsha256: " + b.CommandSHA256 + "\nreason: " + plainBody(b.Reason)
	if !b.Allow {
		text += "\ncan't be allowed: " + b.AllowRefused
	}
	return text
}

// feedItem is the item with id. It may have been closed too long to be listed
// any more; an id that never was an item, or whose workspace is gone, is
// no_message.
func (a *App) feedItem(ctx context.Context, id string) (mailapi.FeedItem, error) {
	req := mailapi.ItemRequest{Caller: personCaller(), ID: id}
	return callMail(ctx, a, mailCall{}, func(c mailClient) (mailapi.FeedItem, error) { return c.MailItem(ctx, req) })
}

// ---- read ----

func (a *App) newMessageReadCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "read <ID>...",
		Short: "Mark feed items as read, so they leave the open feed",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) < 1 {
				return usageErrorf("%s takes at least one message id", commandName(cmd))
			}
			return nil
		},
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			return a.runMessageRead(cmd.Context(), args)
		})),
	}
	return cmd
}

// runMessageRead marks the items as read. Every id is found and checked before
// any is marked, so an unknown id, or a child's question, which isn't
// addressed to the person, marks nothing; the feed's workspace of each item is
// the one its receipt goes to.
func (a *App) runMessageRead(ctx context.Context, ids []string) error {
	if err := a.checkPerson(ctx); err != nil {
		return err
	}
	if len(ids) > maxReadIDs {
		return usageErrorf("at most %d ids at once, got %d", maxReadIDs, len(ids))
	}
	var workspaces []string
	byWorkspace := map[string][]string{}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		item, err := a.feedItem(ctx, id)
		if err != nil {
			return err
		}
		if item.Via == mailapi.ViaChild {
			return newError(errorCode(mailapi.CodeNotInTree), fmt.Errorf("%s is a child's question to its parent, not addressed to you: answer it with ws message reply", id))
		}
		if _, ok := byWorkspace[item.Workspace]; !ok {
			workspaces = append(workspaces, item.Workspace)
		}
		byWorkspace[item.Workspace] = append(byWorkspace[item.Workspace], id)
	}
	marked := 0
	for _, ws := range workspaces {
		req := mailapi.ReceiptRequest{Caller: personCaller(), IDs: byWorkspace[ws], State: string(mail.StateRead), Workspace: ws}
		n, err := callMail(ctx, a, mailCall{}, func(c mailClient) (int, error) { return c.MailReceipt(ctx, req) })
		if err != nil {
			return err
		}
		marked += n
	}
	if a.global.json {
		return a.writeJSON(struct {
			Marked   int      `json:"marked"`
			Warnings []string `json:"warnings"`
		}{Marked: marked, Warnings: a.warnings()})
	}
	if _, err := fmt.Fprintf(a.stdout, "marked %d as read\n", marked); err != nil {
		return fmt.Errorf("writing the result: %w", err)
	}
	a.printWarnings()
	return nil
}
