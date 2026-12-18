package bundle

import (
	"strings"
	"time"
)

// Fence wraps body in a ```text fence. The fence is one backtick longer than
// the longest run in body, and at least three, so body can't close it. A body
// line that starts with an item marker gets a leading backslash, so it can't
// open or close an item.
func Fence(body string) string {
	fence := strings.Repeat("`", max(3, longestBacktickRun(body)+1))
	var b strings.Builder
	b.WriteString(fence + "text\n")
	if body != "" {
		for line := range strings.SplitSeq(strings.TrimSuffix(body, "\n"), "\n") {
			b.WriteString(escapeMarker(line) + "\n")
		}
	}
	b.WriteString(fence)
	return b.String()
}

// longestBacktickRun returns the length of the longest run of backticks in s.
func longestBacktickRun(s string) int {
	longest, run := 0, 0
	for _, r := range s {
		if r != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return longest
}

// escapeMarker puts a backslash in front of a line that starts like an item marker.
func escapeMarker(line string) string {
	if strings.HasPrefix(line, "<<<ws-item") || strings.HasPrefix(line, "<<<end ws-item") {
		return `\` + line
	}
	return line
}

// itemText writes one item: its header line, its fenced body and its end line.
// The body is already sanitised, redacted and capped; Fence adds the fence.
func itemText(nonce string, it Item, body string) string {
	var b strings.Builder
	b.WriteString("<<<ws-item " + nonce + " kind=" + cleanKind(it.Kind) + " author=@" + cleanAuthor(it.Author) + " id=" + cleanID(it.ID))
	if !it.At.IsZero() {
		b.WriteString(" at=" + it.At.UTC().Format(time.RFC3339))
	}
	if label := cleanLabel(it.Label); label != "" {
		b.WriteString(` label="` + label + `"`)
	}
	b.WriteString(">>>\n" + Fence(body) + "\n<<<end ws-item " + nonce + ">>>")
	return b.String()
}
