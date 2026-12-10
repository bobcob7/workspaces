package mail

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// attrPattern is what an attribute value must match (design §4.6). Values come
// from the stored message, never from the sender's text.
var attrPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,80}$`)

// wsTag is a ws tag opening or closing, in any case.
var wsTag = regexp.MustCompile(`(?i)</?ws-`)

// Frame is the user-turn text for m delivered to a recipient whose relation to
// the sender is rel ("parent", "ancestor", "child", "person", "ws"). It is at
// most MaxFrameBytes long; a longer body is cut with a pointer to the inbox.
func Frame(m *Message, rel string) (string, error) {
	if !isRelation(rel) {
		return "", fmt.Errorf("framing message %s: relation %q is not parent, ancestor, child, person or ws", m.ID, rel)
	}
	from, err := frameFrom(&m.From)
	if err != nil {
		return "", fmt.Errorf("framing message %s: %w", m.ID, err)
	}
	attrs := [][2]string{{"id", m.ID}, {"kind", string(m.Kind)}, {"from", from}, {"relation", rel}}
	if m.Thread != "" {
		attrs = append(attrs, [2]string{"thread", m.Thread})
	}
	if m.ReplyTo != "" {
		attrs = append(attrs, [2]string{"reply-to", m.ReplyTo})
	}
	var open strings.Builder
	open.WriteString("<ws-message")
	for _, a := range attrs {
		if !attrPattern.MatchString(a[1]) {
			return "", fmt.Errorf("framing message %s: %s %q does not match %s", m.ID, a[0], a[1], attrPattern)
		}
		fmt.Fprintf(&open, ` %s="%s"`, a[0], a[1])
	}
	open.WriteString(">\n")
	text := escapeTags(m.Body)
	if m.Subject != "" {
		subject := strings.NewReplacer("\r", " ", "\n", " ").Replace(m.Subject)
		text = "subject: " + escapeTags(subject) + "\n" + text
	}
	const closeTag = "\n</ws-message>"
	room := MaxFrameBytes - open.Len() - len(closeTag)
	if len(text) > room {
		note := "\n[body cut: read the rest with `ws machine inbox --id " + m.ID + "`]"
		text = cutAt(text, max(room-len(note), 0)) + note
	}
	return open.String() + text + closeTag, nil
}

// isRelation reports whether rel is a relation a frame may name (design §4.6).
func isRelation(rel string) bool {
	switch rel {
	case "parent", "ancestor", "child", "person", "ws":
		return true
	}
	return false
}

// frameFrom is the from attribute of a frame: person, ws, or agent:<workspace>.
func frameFrom(p *Party) (string, error) {
	switch p.Kind {
	case PartyPerson:
		return "person", nil
	case PartyWS:
		return "ws", nil
	case PartyAgent:
		if p.Workspace == "" {
			return "", errors.New("agent sender has no workspace")
		}
		return "agent:" + p.Workspace, nil
	}
	return "", fmt.Errorf("sender kind %q is unknown", p.Kind)
}

// Notice is a ws-written notice to a parent: about names the subject, ids the
// messages it is about, and text what happened. Nothing in it comes from a
// child. An about or an id that does not match the attribute pattern is left
// out rather than written, so the tag stays well formed; the ids are joined by
// commas.
func Notice(about string, ids []string, text string) string {
	var b strings.Builder
	b.WriteString("<ws-notice")
	if attrPattern.MatchString(about) {
		fmt.Fprintf(&b, ` about="%s"`, about)
	}
	var valid []string
	for _, id := range ids {
		if attrPattern.MatchString(id) {
			valid = append(valid, id)
		}
	}
	if len(valid) > 0 {
		fmt.Fprintf(&b, ` ids="%s"`, strings.Join(valid, ","))
	}
	b.WriteString(">")
	b.WriteString(escapeTags(text))
	b.WriteString("</ws-notice>")
	return b.String()
}

// escapeTags writes every "<ws-" and "</ws-", in any case, as "&lt;ws-" and
// "&lt;/ws-", so text cannot open or close a ws frame (C10).
func escapeTags(s string) string {
	return wsTag.ReplaceAllStringFunc(s, func(tag string) string {
		return "&lt;" + strings.ToLower(tag[1:])
	})
}

// cutAt returns the first n bytes of s, or fewer so that it ends on a whole
// character.
func cutAt(s string, n int) string {
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
