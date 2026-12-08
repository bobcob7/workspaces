package mailsvc

import (
	"context"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// target is who a send or ask goes to.
type target struct {
	party mail.Party
	// relation is the target's relation to the sender: parent, ancestor or child.
	relation string
	// up is whether the target is an ancestor of the sender.
	up bool
	// root is the root of the tree whose mailbox the message goes in.
	root string
}

// The relations of a workspace to a sender (design §4.5).
const (
	relationParent   = "parent"
	relationAncestor = "ancestor"
	relationChild    = "child"
)

// resolve is who arg names for f: parent, or an ancestor or descendant of the
// sender; a person may name any workspace of this machine. Anything else is
// not_in_tree (design §4.5).
func (s *Service) resolve(_ context.Context, f *sender, arg string) (target, error) {
	if !f.isAgent() {
		return s.resolveForPerson(arg)
	}
	id := f.party.Workspace
	granter, genv, granted := s.tree.Granter(f.root)
	ancestors := s.tree.Ancestors(id)
	if arg == relationParent {
		switch {
		case len(ancestors) > 0:
			arg = ancestors[0]
		case granted && f.root == id:
			return remoteTarget(granter, genv, relationParent, f.root), nil
		default:
			return target{}, mailapi.Errorf(mailapi.CodeNoParent, "%s has no parent: nothing started it", id)
		}
	}
	if rel, ok := s.tree.Relation(id, arg); ok {
		t := target{
			party:    mail.Party{Kind: mail.PartyAgent, Workspace: arg, Environment: s.tree.Environment(arg)},
			relation: rel, up: rel == relationParent || rel == relationAncestor, root: f.root,
		}
		return t, nil
	}
	if granted && f.root == id && arg == granter {
		return remoteTarget(granter, genv, relationAncestor, f.root), nil
	}
	return target{}, mailapi.Errorf(mailapi.CodeNotInTree, "%s is not your parent, an ancestor or a descendant of %s; only those can be messaged", arg, id)
}

func (s *Service) resolveForPerson(arg string) (target, error) {
	if arg == relationParent {
		return target{}, mailapi.Errorf(mailapi.CodeUsage, "a person has no parent: name a workspace")
	}
	root, ok := s.tree.Root(arg)
	if !ok {
		return target{}, mailapi.Errorf(mailapi.CodeNotInTree, "%s is not a workspace of this machine", arg)
	}
	return target{party: mail.Party{Kind: mail.PartyAgent, Workspace: arg, Environment: s.tree.Environment(arg)}, root: root}, nil
}

// remoteTarget is the workspace on another environment that started the tree.
func remoteTarget(ws, env, relation, root string) target {
	return target{party: mail.Party{Kind: mail.PartyAgent, Workspace: ws, Environment: env}, relation: relation, up: true, root: root}
}
