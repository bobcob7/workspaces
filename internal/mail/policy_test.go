package mail

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelation(t *testing.T) {
	ancestors := []string{"parent-1", "grand-1", "root-1"}
	tests := []struct {
		name string
		from Party
		want string
		ok   bool
	}{
		{"a person", Party{Kind: PartyPerson}, PartyPerson, true},
		{"ws", Party{Kind: PartyWS}, PartyWS, true},
		{"the parent", Party{Kind: PartyAgent, Workspace: "parent-1"}, "parent", true},
		{"a grandparent", Party{Kind: PartyAgent, Workspace: "grand-1"}, "ancestor", true},
		{"the root", Party{Kind: PartyAgent, Workspace: "root-1"}, "ancestor", true},
		{"a descendant", Party{Kind: PartyAgent, Workspace: "kid-1"}, "", false},
		{"a sibling", Party{Kind: PartyAgent, Workspace: "sib-1"}, "", false},
		{"an ancestor's id on another environment", Party{Kind: PartyAgent, Workspace: "parent-1", Environment: "env"}, "", false},
		{"an unknown kind", Party{Kind: "robot", Workspace: "parent-1"}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Relation(&tt.from, ancestors)
			assert.Equal(t, tt.ok, ok)
			assert.Equal(t, tt.want, got)
		})
	}
	t.Run("no ancestors admits only a person or ws", func(t *testing.T) {
		_, ok := Relation(&Party{Kind: PartyAgent, Workspace: "parent-1"}, nil)
		assert.False(t, ok)
	})
}

func TestDownKinds(t *testing.T) {
	assert.ElementsMatch(t,
		[]Kind{KindInstruction, KindQuestion, KindAnswer, KindNote, KindDecision, KindCancel},
		DownKinds())
	t.Run("a caller can't change the table", func(t *testing.T) {
		DownKinds()[0] = KindResult
		assert.NotContains(t, DownKinds(), KindResult)
	})
}

func TestFramedDown(t *testing.T) {
	ancestors := []string{"p"}
	msg := func(from Party, kind Kind, toEnv string) *Message {
		return &Message{Kind: kind, From: from, To: Party{Kind: PartyAgent, Workspace: "me", Environment: toEnv}}
	}
	parent := Party{Kind: PartyAgent, Workspace: "p"}
	t.Run("a down kind from the parent", func(t *testing.T) {
		rel, ok := FramedDown(msg(parent, KindInstruction, ""), ancestors)
		assert.True(t, ok)
		assert.Equal(t, "parent", rel)
	})
	for _, k := range []Kind{KindResult, KindApprovalRequest} {
		t.Run("an up kind "+string(k)+" is never framed", func(t *testing.T) {
			_, ok := FramedDown(msg(parent, k, ""), ancestors)
			assert.False(t, ok)
			_, ok = FramedDown(msg(Party{Kind: PartyPerson}, k, ""), ancestors)
			assert.False(t, ok)
		})
	}
	t.Run("a message for another environment is not framed here", func(t *testing.T) {
		_, ok := FramedDown(msg(parent, KindNote, "other"), ancestors)
		assert.False(t, ok)
	})
	t.Run("a message to a person is not framed", func(t *testing.T) {
		m := msg(parent, KindNote, "")
		m.To = Party{Kind: PartyPerson}
		_, ok := FramedDown(m, ancestors)
		assert.False(t, ok)
	})
}

func TestValidID(t *testing.T) {
	assert.True(t, ValidID("ws-abc_1.2:x"))
	assert.False(t, ValidID(""))
	assert.False(t, ValidID("a\nb"))
	assert.False(t, ValidID("a b"))
	assert.False(t, ValidID(strings.Repeat("a", 81)))
	assert.True(t, ValidID(strings.Repeat("a", 80)))
}

func TestCheckShare(t *testing.T) {
	child := Party{Kind: PartyAgent, Workspace: "kid"}
	fill := func(from Party, n int) []Entry {
		return sentBy(from, n, t0, 0, KindNote, StateQueued)
	}
	msg := func(from Party) *Message {
		m := limitMsg()
		m.From = from
		return m
	}
	t.Run("a child stops at its share of the messages", func(t *testing.T) {
		share := MaxLogMessages / 4
		require.NoError(t, checkShare(root, msg(child), fill(child, share-1)))
		require.ErrorIs(t, checkShare(root, msg(child), fill(child, share)), ErrFull)
	})
	t.Run("a child stops at its share of the bytes", func(t *testing.T) {
		big := fill(child, 1)
		big[0].Body = strings.Repeat("x", MaxLogBytes/4)
		require.ErrorIs(t, checkShare(root, msg(child), big), ErrFull)
	})
	t.Run("children together leave a quarter of the messages free", func(t *testing.T) {
		var log []Entry
		for _, w := range []string{"k1", "k2", "k3"} {
			log = append(log, fill(Party{Kind: PartyAgent, Workspace: w}, MaxLogMessages/4)...)
		}
		fresh := Party{Kind: PartyAgent, Workspace: "k4"}
		require.ErrorIs(t, checkShare(root, msg(fresh), log), ErrFull)
	})
	t.Run("a person, ws and the root keep room when children fill their share", func(t *testing.T) {
		var log []Entry
		for _, w := range []string{"k1", "k2", "k3"} {
			log = append(log, fill(Party{Kind: PartyAgent, Workspace: w}, MaxLogMessages/4)...)
		}
		for _, p := range []Party{{Kind: PartyPerson}, {Kind: PartyWS}, {Kind: PartyAgent, Workspace: root}} {
			require.NoError(t, checkShare(root, msg(p), log), p.Kind)
		}
	})
	t.Run("a workspace on another environment with the root's id is not exempt", func(t *testing.T) {
		twin := Party{Kind: PartyAgent, Workspace: root, Environment: "other"}
		require.ErrorIs(t, checkShare(root, msg(twin), fill(twin, MaxLogMessages/4)), ErrFull)
	})
}
