package mail

import "slices"

// downKinds are the kinds ws frames into an agent's input; the up kinds
// (result, approval_request) never are (design §4.2, §4.6).
var downKinds = []Kind{ //nolint:gochecknoglobals // a read-only table.
	KindInstruction, KindQuestion, KindAnswer, KindNote, KindDecision, KindCancel,
}

// DownKinds returns the kinds that may be framed into an agent's input. The
// slice is a copy.
func DownKinds() []Kind { return slices.Clone(downKinds) }

// Relation is how sender from stands to a workspace whose ancestors are
// ancestors (nearest first), as a frame names it: "person", "ws", "parent" or
// "ancestor". ok is false for anyone else: a descendant, a sibling, or a
// workspace of another environment. This is the one rule for who may be framed
// into an agent's input (design §4.6, security check 2); runner, claudehost
// and the CLI all call it.
func Relation(from *Party, ancestors []string) (rel string, ok bool) {
	switch from.Kind {
	case PartyPerson:
		return PartyPerson, true
	case PartyWS:
		return PartyWS, true
	case PartyAgent:
		if from.Environment != "" {
			return "", false
		}
		if len(ancestors) > 0 && from.Workspace == ancestors[0] {
			return "parent", true
		}
		if slices.Contains(ancestors, from.Workspace) {
			return "ancestor", true
		}
	}
	return "", false
}

// FramedDown is the relation to frame m with when it is delivered to a
// workspace whose ancestors are ancestors, and whether it is to be framed at
// all: it must go to an agent on this machine, be a down kind, and come from
// the person, ws or an ancestor.
func FramedDown(m *Message, ancestors []string) (rel string, ok bool) {
	if m.To.Kind != PartyAgent || m.To.Environment != "" || !slices.Contains(downKinds, m.Kind) {
		return "", false
	}
	return Relation(&m.From, ancestors)
}

// ValidID reports whether s is fit to name a workspace or message in a frame
// or notice: the same pattern as a frame attribute (design §4.6).
func ValidID(s string) bool { return attrPattern.MatchString(s) }
