package mailsvc

import (
	"context"
	"encoding/json/v2"
	"strings"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// Report stores what ws found out about the caller for the person: a loop run
// that ended BLOCKED with its question (design §7). The item is keyed by the
// workspace, so a second report of the same block is the stored one.
func (s *Service) Report(ctx context.Context, c Identity, r mailapi.ReportRequest) (mailapi.Sent, error) { //nolint:gocritic // hugeParam: the request is passed by value, as the other calls do (design §4.9).
	f, err := s.resolveSender(c)
	if err != nil {
		return mailapi.Sent{}, err
	}
	if !f.isAgent() {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "only a workspace reports; the person has nothing to report to")
	}
	ws := f.party.Workspace
	if r.Type != mailapi.ItemLoopBlocked {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "report type %q: only %s is made here", r.Type, mailapi.ItemLoopBlocked)
	}
	if !s.tree.LoopRun(ws) {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "%s is not a scheduled loop run's root: only one reports a blocked loop", ws)
	}
	if strings.TrimSpace(r.Loop) == "" {
		return mailapi.Sent{}, mailapi.Errorf(mailapi.CodeUsage, "name the loop that is blocked")
	}
	if err = needText(r.Body); err != nil {
		return mailapi.Sent{}, err
	}
	data, err := loopBlockedData(r.Loop)
	if err != nil {
		return mailapi.Sent{}, err
	}
	msg := mail.Message{
		Kind: mail.KindNote, From: mail.Party{Kind: mail.PartyWS, Workspace: ws}, To: mail.Party{Kind: mail.PartyPerson},
		Subject: r.Title, Body: r.Body, Data: data, IdempotencyKey: "loop_blocked:" + ws,
	}
	entry, dup, err := s.put(ctx, f.root, &msg)
	if err != nil {
		return mailapi.Sent{}, err
	}
	return s.sentOf(&f, &entry, dup, ""), nil
}

// loopBlockedData is the data of a loop_blocked item: the loop's name (design §7).
func loopBlockedData(loop string) ([]byte, error) {
	data, err := json.Marshal(struct {
		Type string `json:"type"`
		Loop string `json:"loop"`
	}{Type: mailapi.ItemLoopBlocked, Loop: loop})
	if err != nil {
		return nil, mailapi.Wrap(mailapi.CodeInternal, err)
	}
	return data, nil
}
