package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/workspace"
)

const (
	// untrustedFile marks, in a workspace's state directory, that ws told the
	// person its folder couldn't be trusted and hasn't taken it back.
	untrustedFile = "untrusted"
	// trustReportTimeout bounds the report: it must never slow a restart.
	trustReportTimeout = 3 * time.Second
)

// reportTrust tells the person how trusting ws's session directory went
// (notifications design §11): a failure is an item in their feed, and the next
// success closes it. A success with no failure before it calls nothing. It
// never fails its caller: what goes wrong here goes to warn. An interrupted
// write, or a config another process holds, says nothing about the folder.
func (a *App) reportTrust(ctx context.Context, ws *workspace.Workspace, trustErr error, warn func(...string)) {
	if errors.Is(trustErr, context.Canceled) || errors.Is(trustErr, context.DeadlineExceeded) || errors.Is(trustErr, claude.ErrConfigBusy) {
		return
	}
	marker := filepath.Join(a.paths.State, ws.ID, untrustedFile)
	report := mailapi.Untrusted{Workspace: ws.ID, Resolved: true}
	if trustErr != nil {
		report = mailapi.Untrusted{Workspace: ws.ID, Directory: ws.TrustDir(), Reason: trustErr.Error()}
		if err := os.WriteFile(marker, nil, 0o600); err != nil {
			warn(fmt.Sprintf("couldn't record that %s isn't trusted: %v", ws.TrustDir(), err))
		}
	} else if _, err := os.Stat(marker); errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err := a.sendTrustReport(ctx, &report); err != nil {
		warn(fmt.Sprintf("couldn't report whether %s is trusted: %v", ws.TrustDir(), err))
		return
	}
	if trustErr == nil {
		if err := os.Remove(marker); err != nil {
			warn(fmt.Sprintf("couldn't remove %s: %v", marker, err))
		}
	}
}

// sendTrustReport reports as the person, as the commands that restart sessions
// are theirs. The daemon refuses that from an agent's session.
func (a *App) sendTrustReport(ctx context.Context, u *mailapi.Untrusted) error {
	if a.dialMail == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), trustReportTimeout)
	defer cancel()
	client, err := a.dialMail(ctx, false)
	if err != nil {
		return err
	}
	_, err = client.MailReport(ctx, mailapi.ReportRequest{Caller: personCaller(), Type: mailapi.ItemUntrusted, Untrusted: u})
	return err
}
