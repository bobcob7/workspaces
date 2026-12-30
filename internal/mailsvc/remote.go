package mailsvc

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// AppendRemote is mail.append (design §4.4): it stores a message that crossed
// environments. Down, a workspace elsewhere that granted the target's tree
// sent it to a workspace here; up, a remote child sent it to a workspace here.
// The checks are those of a local send: the ends are workspaces of the tree,
// the kind fits the direction, an answer closes an open question.
func (s *Service) AppendRemote(ctx context.Context, c Identity, r mailapi.RemoteRequest) (mailapi.RemoteResult, error) {
	if c.Bound {
		return mailapi.RemoteResult{}, mailapi.Errorf(mailapi.CodeCallerMismatch, "a message between environments does not come from an agent session")
	}
	var msg mail.Message
	if err := mailapi.Decode(r.Message, &msg); err != nil {
		return mailapi.RemoteResult{}, mailapi.Errorf(mailapi.CodeUsage, "the message isn't a mail message")
	}
	if err := checkRemoteEnds(&msg); err != nil {
		return mailapi.RemoteResult{}, err
	}
	root, err := s.remoteRoot(&msg, &r)
	if err != nil {
		return mailapi.RemoteResult{}, err
	}
	if err = s.checkRemoteMail(ctx, root, &msg, r.Up); err != nil {
		return mailapi.RemoteResult{}, err
	}
	got, err := s.store.Append(ctx, root, msg)
	duplicate := errors.Is(err, mail.ErrDuplicate)
	if err != nil && !duplicate {
		return mailapi.RemoteResult{}, s.storeError(err)
	}
	if !duplicate {
		s.wake(&got.To)
	}
	return mailapi.RemoteResult{ID: got.ID, Duplicate: duplicate}, nil
}

// remoteRoot checks the ends of msg against the tree and sets their
// environments. It returns the root of the mailbox the message goes in.
func (s *Service) remoteRoot(msg *mail.Message, r *mailapi.RemoteRequest) (string, error) {
	root, ok := s.tree.Root(msg.To.Workspace)
	if !ok {
		return "", mailapi.Errorf(mailapi.CodeWorkspaceNotFound, "no workspace %q on this environment", msg.To.Workspace)
	}
	msg.To.Environment = ""
	if r.Up {
		if r.Environment == "" {
			return "", mailapi.Errorf(mailapi.CodeUsage, "a message from another environment names it")
		}
		if !mail.ValidID(r.Environment) {
			return "", mailapi.Errorf(mailapi.CodeUsage, "the environment name is not a plain id")
		}
		if err := s.checkRemoteSender(msg.From.Workspace, r.Environment); err != nil {
			return "", err
		}
		msg.From.Environment = r.Environment
		return root, nil
	}
	chain := append([]string{msg.To.Workspace}, s.tree.Ancestors(msg.To.Workspace)...)
	if !slices.Contains(chain, r.Root) {
		return "", mailapi.Errorf(mailapi.CodeNotInTree, "workspace %s isn't below the root the message names", msg.To.Workspace)
	}
	granter, env, ok := s.tree.Granter(root)
	if !ok || granter != msg.From.Workspace {
		return "", mailapi.Errorf(mailapi.CodeNotInTree, "workspace %s isn't below %s: it didn't start this tree", msg.To.Workspace, msg.From.Workspace)
	}
	if env == "" {
		// An empty environment would make the sender read as local, and its
		// message would be framed into the agent's input as a parent's.
		return "", mailapi.Errorf(mailapi.CodeNotInTree, "workspace %s: the environment that started this tree is not recorded", msg.To.Workspace)
	}
	msg.From.Environment = env
	return root, nil
}

// checkRemoteSender refuses a message from another environment that claims to
// be from workspace id, unless id is a workspace of that environment. A
// workspace this machine runs (one a session here may hold) is never one: the
// local send path refuses to speak as those, and a remote append must not be a
// way round that. A remote workspace the ledger records must be on the
// environment the request names.
func (s *Service) checkRemoteSender(id, environment string) error {
	if _, known := s.tree.Root(id); !known {
		return nil
	}
	if env := s.tree.Environment(id); env == "" || env != environment {
		return mailapi.Errorf(mailapi.CodeCallerMismatch, "workspace %s is not a workspace of environment %s: a message from another environment can't be sent as it", id, environment)
	}
	return nil
}

// checkRemoteEnds refuses a message that is not from one agent workspace to
// another, or whose workspace ids are not plain tokens: an id from another
// environment reaches a model's input in frames and notices.
func checkRemoteEnds(msg *mail.Message) error {
	if msg.From.Kind != mail.PartyAgent || msg.From.Workspace == "" || msg.To.Kind != mail.PartyAgent || msg.To.Workspace == "" {
		return mailapi.Errorf(mailapi.CodeUsage, "a message between environments goes from one workspace to another")
	}
	if !mail.ValidID(msg.From.Workspace) || !mail.ValidID(msg.To.Workspace) {
		return mailapi.Errorf(mailapi.CodeUsage, "a workspace id in a message must be 1 to 80 letters, digits, or . _ : -")
	}
	return nil
}

// remoteKinds is the kinds a message between environments may be going up or down.
func remoteKinds(up bool) []mail.Kind {
	if up {
		return []mail.Kind{mail.KindNote, mail.KindAnswer, mail.KindQuestion, mail.KindApprovalRequest}
	}
	return []mail.Kind{mail.KindInstruction, mail.KindNote, mail.KindCancel, mail.KindAnswer, mail.KindQuestion, mail.KindDecision}
}

// checkRemoteMail applies to a message from another environment the rules a
// local send goes through: the kind must be one its direction carries, the id
// a plain token, an answer or decision must close an open question or approval
// request that msg.From was asked by msg.To, and the thread comes from the
// message it follows. Fields ws owns are cleared. A message already stored (a
// retry) passes untouched, so Append reports it as a duplicate.
func (s *Service) checkRemoteMail(ctx context.Context, root string, msg *mail.Message, up bool) error {
	if !slices.Contains(remoteKinds(up), msg.Kind) {
		way := "down"
		if up {
			way = "up"
		}
		return mailapi.Errorf(mailapi.CodeWrongDirection, "a %q message can't go %s between environments", msg.Kind, way)
	}
	if msg.ID != "" && !mail.ValidID(msg.ID) {
		return mailapi.Errorf(mailapi.CodeUsage, "the message id must be 1 to 80 letters, digits, or . _ : -")
	}
	msg.Seq, msg.Thread = 0, ""
	if msg.ID != "" {
		stored, err := s.store.Query(ctx, root, mail.Query{ID: msg.ID, Limit: 1})
		if err != nil {
			return s.readError(err)
		}
		if len(stored) > 0 {
			return nil
		}
	}
	return s.checkReplyTo(ctx, root, msg)
}

// checkReplyTo links msg to the message it follows and, for an answer or
// decision, checks it closes that message.
func (s *Service) checkReplyTo(ctx context.Context, root string, msg *mail.Message) error {
	closing := msg.Kind == mail.KindAnswer || msg.Kind == mail.KindDecision
	if msg.ReplyTo == "" {
		if closing {
			return mailapi.Errorf(mailapi.CodeUsage, "an %s needs reply_to", msg.Kind)
		}
		return nil
	}
	prior, err := s.entryByID(ctx, root, msg.ReplyTo)
	if err != nil {
		return err
	}
	if prior.From.Workspace != msg.To.Workspace || prior.To.Workspace != msg.From.Workspace {
		return mailapi.Errorf(mailapi.CodeUsage, "message %s wasn't sent between these two workspaces", prior.ID)
	}
	msg.Thread = prior.Thread
	if !closing {
		return nil
	}
	return checkOpenRequest(msg, &prior)
}

// checkOpenRequest is whether reply closes prior: an answer closes a question,
// a decision an approval request, once.
func checkOpenRequest(reply *mail.Message, prior *mail.Entry) error {
	want := mail.KindQuestion
	if reply.Kind == mail.KindDecision {
		want = mail.KindApprovalRequest
		if reply.Decision == nil || reply.Decision.RequestID != prior.ID {
			return mailapi.Errorf(mailapi.CodeUsage, "a decision names the request it decides")
		}
	}
	if prior.Kind != want || prior.To.Kind != mail.PartyAgent {
		return mailapi.Errorf(mailapi.CodeNotAQuestion, "%s is a %s, not a %s", prior.ID, prior.Kind, want)
	}
	if prior.State == mail.StateAnswered {
		return mailapi.Wrap(mailapi.CodeAlreadyAnswered, fmt.Errorf("%s is already answered: %w", prior.ID, mail.ErrAlreadyAnswered))
	}
	if reply.Kind == mail.KindDecision && reply.Decision.Allow && inputClipped(prior) {
		return clippedError(prior.ID)
	}
	if prior.State == mail.StateExpired || prior.State == mail.StateCancelled {
		return mailapi.Errorf(mailapi.CodeNotAQuestion, "%s is %s: it no longer takes an answer", prior.ID, closedWord(prior))
	}
	return nil
}
