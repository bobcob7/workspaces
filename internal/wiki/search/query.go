package search

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/bobcob7/workspaces/internal/wiki"
)

// Limits on a query. Parse enforces each one and reports it as a ParseError.
const (
	MaxQueryBytes = 1024
	MaxAtoms      = 64
	MaxDepth      = 16
)

// fmField is the Filter.Field of a front matter filter; its key is in Filter.Key.
const fmField = "fm"

// maxRelativeHours is the largest n for which n hours fits in a time.Duration.
const maxRelativeHours = math.MaxInt64 / int64(time.Hour)

var (
	extraKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	relativePattern = regexp.MustCompile(`^(\d+)([hdw])$`)
)

// Node is a parsed query: an And, an Or, a Not, a Word, a Phrase or a Filter.
// String writes it in a form that Parse reads back as the same Node.
type Node interface {
	String() string
	node()
}

// And matches when every child matches.
type And struct{ Children []Node }

// Or matches when any child matches.
type Or struct{ Children []Node }

// Not matches when its child does not.
type Not struct{ Child Node }

// Word matches a token of the text. Prefix matches tokens that start with Text.
type Word struct {
	Text   string
	Prefix bool
}

// Phrase matches when its words appear in order in the text.
type Phrase struct{ Words []string }

// Filter matches a field against a value. Key is set for fm.<key> filters, and
// Op for the date filters (updated, created): "", ">", "<", ">=" or "<=".
type Filter struct {
	Field string
	Key   string
	Op    string
	Value string
}

func (And) node()    {}
func (Or) node()     {}
func (Not) node()    {}
func (Word) node()   {}
func (Phrase) node() {}
func (Filter) node() {}

// ParseError is a query that breaks the grammar or a limit. Column is the
// 1-based character position where the problem starts.
type ParseError struct {
	Column int
	Msg    string
}

// Error describes the problem and its column.
func (e *ParseError) Error() string {
	return fmt.Sprintf("query column %d: %s", e.Column, e.Msg)
}

// Is reports whether target is wiki.ErrInvalid.
func (*ParseError) Is(target error) bool {
	return target == wiki.ErrInvalid
}

// Parse reads a query in the grammar of design.md. An empty query parses to an
// And with no children, which matches every page.
func Parse(q string) (Node, error) {
	if len(q) > MaxQueryBytes {
		return nil, &ParseError{Column: 1, Msg: fmt.Sprintf("query is over %d bytes", MaxQueryBytes)}
	}
	p := &parser{runes: []rune(q)}
	p.skipSpace()
	if p.atEnd() {
		return And{}, nil
	}
	node, err := p.parseOr(0)
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if !p.atEnd() {
		return nil, fail(p.pos, "unexpected )")
	}
	return node, nil
}

type parser struct {
	runes []rune
	pos   int
	atoms int
}

func fail(at int, msg string) error {
	return &ParseError{Column: at + 1, Msg: msg}
}

func (p *parser) atEnd() bool {
	return p.pos >= len(p.runes)
}

func (p *parser) peek() rune {
	if p.atEnd() {
		return 0
	}
	return p.runes[p.pos]
}

func (p *parser) skipSpace() {
	for !p.atEnd() && unicode.IsSpace(p.runes[p.pos]) {
		p.pos++
	}
}

// keyword reports whether word starts at the position as a whole word.
func (p *parser) keyword(word string) bool {
	end := p.pos + len(word)
	if end > len(p.runes) || string(p.runes[p.pos:end]) != word {
		return false
	}
	return end == len(p.runes) || isDelimiter(p.runes[end])
}

func isDelimiter(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("()\"", r)
}

// operandMissing reports whether the input ends where an operator's operand
// should start: at the end, at a ')' or at another binary operator.
func (p *parser) operandMissing() bool {
	p.skipSpace()
	return p.atEnd() || p.peek() == ')' || p.keyword("AND") || p.keyword("OR")
}

func (p *parser) parseOr(depth int) (Node, error) {
	first, err := p.parseAnd(depth)
	if err != nil {
		return nil, err
	}
	children := []Node{first}
	for {
		p.skipSpace()
		if !p.keyword("OR") {
			break
		}
		at := p.pos
		p.pos += len("OR")
		if p.operandMissing() {
			return nil, fail(at, "OR has no operand")
		}
		next, err := p.parseAnd(depth)
		if err != nil {
			return nil, err
		}
		children = append(children, next)
	}
	if len(children) == 1 {
		return first, nil
	}
	return Or{Children: children}, nil
}

func (p *parser) parseAnd(depth int) (Node, error) {
	first, err := p.parseUnary(depth)
	if err != nil {
		return nil, err
	}
	children := []Node{first}
	for p.andContinues() {
		if p.keyword("AND") {
			at := p.pos
			p.pos += len("AND")
			if p.operandMissing() {
				return nil, fail(at, "AND has no operand")
			}
		}
		next, err := p.parseUnary(depth)
		if err != nil {
			return nil, err
		}
		children = append(children, next)
	}
	if len(children) == 1 {
		return first, nil
	}
	return And{Children: children}, nil
}

// andContinues reports whether another operand follows in the same AND group.
func (p *parser) andContinues() bool {
	p.skipSpace()
	return !p.atEnd() && p.peek() != ')' && !p.keyword("OR")
}

func (p *parser) parseUnary(depth int) (Node, error) {
	p.skipSpace()
	if p.keyword("AND") || p.keyword("OR") {
		return nil, fail(p.pos, "operator has no left operand")
	}
	if !p.negation() {
		return p.parseAtom(depth)
	}
	at := p.pos
	if p.peek() == '-' {
		p.pos++
	} else {
		p.pos += len("NOT")
	}
	if p.operandMissing() {
		return nil, fail(at, "negation has no operand")
	}
	if depth+1 > MaxDepth {
		return nil, fail(at, fmt.Sprintf("nesting deeper than %d", MaxDepth))
	}
	child, err := p.parseUnary(depth + 1)
	if err != nil {
		return nil, err
	}
	return Not{Child: child}, nil
}

func (p *parser) negation() bool {
	return p.peek() == '-' || p.keyword("NOT")
}

func (p *parser) parseAtom(depth int) (Node, error) {
	if p.atEnd() {
		return nil, fail(p.pos, "expected a word, phrase or filter")
	}
	switch p.peek() {
	case '(':
		return p.parseGroup(depth)
	case '"':
		return p.parsePhrase()
	case ')':
		return nil, fail(p.pos, "unexpected )")
	}
	return p.parseChunk()
}

func (p *parser) parseGroup(depth int) (Node, error) {
	at := p.pos
	if depth+1 > MaxDepth {
		return nil, fail(at, fmt.Sprintf("nesting deeper than %d", MaxDepth))
	}
	p.pos++
	p.skipSpace()
	if p.atEnd() {
		return nil, fail(at, "unclosed (")
	}
	if p.peek() == ')' {
		return nil, fail(at, "empty ()")
	}
	inner, err := p.parseOr(depth + 1)
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.atEnd() {
		return nil, fail(at, "unclosed (")
	}
	p.pos++
	return inner, nil
}

func (p *parser) parsePhrase() (Node, error) {
	at := p.pos
	end := p.closingQuote(at + 1)
	if end < 0 {
		return nil, fail(at, "unclosed quote")
	}
	words := Tokens(string(p.runes[at+1 : end]))
	p.pos = end + 1
	if len(words) == 0 {
		return nil, fail(at, "phrase has no words")
	}
	if err := p.countAtoms(at, 1); err != nil {
		return nil, err
	}
	return Phrase{Words: words}, nil
}

// closingQuote returns the position of the next '"' at or after from, or -1.
func (p *parser) closingQuote(from int) int {
	for i := from; i < len(p.runes); i++ {
		if p.runes[i] == '"' {
			return i
		}
	}
	return -1
}

func (p *parser) countAtoms(at, n int) error {
	p.atoms += n
	if p.atoms > MaxAtoms {
		return fail(at, fmt.Sprintf("more than %d atoms", MaxAtoms))
	}
	return nil
}

// parseChunk reads a run of characters that is a field filter or words.
func (p *parser) parseChunk() (Node, error) {
	at := p.pos
	for !p.atEnd() && !isChunkStop(p.peek()) {
		p.pos++
	}
	text := string(p.runes[at:p.pos])
	if text == "" {
		return nil, fail(at, "expected a word")
	}
	if p.peek() != ':' {
		return p.words(at, text)
	}
	if isFieldName(text) || strings.HasPrefix(text, "fm.") {
		return p.parseFilter(at, text)
	}
	p.pos++
	return p.words(at, text)
}

func isChunkStop(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("()\":", r)
}

func isFieldName(name string) bool {
	switch name {
	case "title", "path", "tag", "scope", "id", "links", "linkedfrom", "updated", "created", "is":
		return true
	}
	return false
}

// words turns text into a Word, or into an And of Words when it has several
// tokens. A trailing '*' makes the last token a prefix.
func (p *parser) words(at int, text string) (Node, error) {
	prefix := strings.HasSuffix(text, "*")
	tokens := Tokens(strings.TrimSuffix(text, "*"))
	if len(tokens) == 0 {
		return nil, fail(at, "expected a word")
	}
	if err := p.countAtoms(at, len(tokens)); err != nil {
		return nil, err
	}
	nodes := make([]Node, len(tokens))
	for i, token := range tokens {
		nodes[i] = Word{Text: token, Prefix: prefix && i == len(tokens)-1}
	}
	if len(nodes) == 1 {
		return nodes[0], nil
	}
	return And{Children: nodes}, nil
}

// parseFilter reads a field's value; the parser is at the colon after field.
func (p *parser) parseFilter(at int, field string) (Node, error) {
	if key, ok := strings.CutPrefix(field, "fm."); ok && !extraKeyPattern.MatchString(key) {
		return nil, fail(at, fmt.Sprintf("front matter key %q is not valid", key))
	}
	p.pos++
	valueAt, value, err := p.filterValue(at)
	if err != nil {
		return nil, err
	}
	filter, err := newFilter(field, value)
	if err != nil {
		return nil, fail(valueAt, err.Error())
	}
	if err := p.countAtoms(at, 1); err != nil {
		return nil, err
	}
	return filter, nil
}

// filterValue reads a quoted phrase or the characters up to a space or ')'. It
// returns the column the value starts at; at is the field's position.
func (p *parser) filterValue(at int) (int, string, error) {
	start := p.pos
	var value string
	if p.peek() == '"' {
		end := p.closingQuote(start + 1)
		if end < 0 {
			return 0, "", fail(start, "unclosed quote")
		}
		value = string(p.runes[start+1 : end])
		p.pos = end + 1
	} else {
		for !p.atEnd() && !unicode.IsSpace(p.peek()) && p.peek() != ')' {
			p.pos++
		}
		value = string(p.runes[start:p.pos])
	}
	if value == "" {
		return 0, "", fail(at, "filter has no value")
	}
	return start, value, nil
}

// newFilter builds the filter for a field and its value, and checks the value.
func newFilter(field, value string) (Filter, error) {
	if key, ok := strings.CutPrefix(field, "fm."); ok {
		return Filter{Field: fmField, Key: key, Value: value}, nil
	}
	if field == "updated" || field == "created" {
		return dateFilter(field, value)
	}
	if !valueValid(field, value) {
		return Filter{}, fmt.Errorf("%s value %q is not valid", field, value)
	}
	return Filter{Field: field, Value: value}, nil
}

func dateFilter(field, value string) (Filter, error) {
	if _, _, err := ParseDateFilter(value, time.Time{}); err != nil {
		return Filter{}, err
	}
	op, rest := splitOperator(value)
	return Filter{Field: field, Op: op, Value: rest}, nil
}

func valueValid(field, value string) bool {
	switch field {
	case "tag":
		return wiki.ValidTag(value)
	case "scope":
		return validScope(value)
	case "id":
		return wiki.ValidID(value)
	case "is":
		return validState(value)
	}
	return true
}

func validScope(value string) bool {
	if value == "project" || value == "repo" {
		return true
	}
	_, err := wiki.ParseScope(value)
	return err == nil
}

func validState(value string) bool {
	switch value {
	case "orphan", "broken", "provisional", "stale":
		return true
	}
	return false
}

// ParseDateFilter reads a date filter value: an optional operator (>, <, >=,
// <=), then YYYY-MM-DD (the start of that day, UTC), an RFC 3339 time, or <n>h,
// <n>d or <n>w for the time n units before now. A relative value without an
// operator returns ">=".
func ParseDateFilter(value string, now time.Time) (string, time.Time, error) {
	op, rest := splitOperator(value)
	if rest == "" {
		return "", time.Time{}, invalidDate(value)
	}
	if match := relativePattern.FindStringSubmatch(rest); match != nil {
		relativeOp, at, ok := relativeDate(op, match, now)
		if !ok {
			return "", time.Time{}, invalidDate(value)
		}
		return relativeOp, at, nil
	}
	at, err := absoluteDate(rest)
	if err != nil {
		return "", time.Time{}, invalidDate(value)
	}
	return op, at, nil
}

func invalidDate(value string) error {
	return fmt.Errorf("date %q is not YYYY-MM-DD, RFC 3339 or <n>h, <n>d or <n>w: %w", value, wiki.ErrInvalid)
}

func relativeDate(op string, match []string, now time.Time) (string, time.Time, bool) {
	n, err := strconv.ParseInt(match[1], 10, 64)
	hours := hoursPerUnit(match[2])
	if err != nil || n > maxRelativeHours/hours {
		return "", time.Time{}, false
	}
	if op == "" {
		op = ">="
	}
	return op, now.Add(-time.Duration(n*hours) * time.Hour), true
}

func hoursPerUnit(unit string) int64 {
	switch unit {
	case "d":
		return 24
	case "w":
		return 7 * 24
	}
	return 1
}

func absoluteDate(text string) (time.Time, error) {
	if at, err := time.Parse(time.DateOnly, text); err == nil {
		return at, nil
	}
	at, err := time.Parse(time.RFC3339, text)
	return at.UTC(), err
}

// splitOperator splits a leading comparison operator from a filter value.
func splitOperator(value string) (string, string) {
	for _, op := range []string{">=", "<=", ">", "<"} {
		if rest, found := strings.CutPrefix(value, op); found {
			return op, rest
		}
	}
	return "", value
}

// String writes the And in query syntax; nested And and Or children get parentheses.
func (n And) String() string {
	parts := make([]string, len(n.Children))
	for i, child := range n.Children {
		_, isAnd := child.(And)
		_, isOr := child.(Or)
		parts[i] = group(child, isAnd || isOr)
	}
	return strings.Join(parts, " ")
}

// String writes the Or in query syntax; nested Or children get parentheses.
func (n Or) String() string {
	parts := make([]string, len(n.Children))
	for i, child := range n.Children {
		_, isOr := child.(Or)
		parts[i] = group(child, isOr)
	}
	return strings.Join(parts, " OR ")
}

// String writes the Not in query syntax, with '-' in front of its child.
func (n Not) String() string {
	switch n.Child.(type) {
	case And, Or:
		return "-(" + n.Child.String() + ")"
	}
	return "-" + n.Child.String()
}

// String writes the word, with '*' when it is a prefix.
func (w Word) String() string {
	if w.Prefix {
		return w.Text + "*"
	}
	return w.Text
}

// String writes the phrase in double quotes.
func (p Phrase) String() string {
	return `"` + strings.Join(p.Words, " ") + `"`
}

// String writes the filter as field:op value, quoting the value when it has a
// space or ')'.
func (f Filter) String() string {
	field := f.Field
	if f.Field == fmField {
		field = "fm." + f.Key
	}
	return field + ":" + f.Op + quoteValue(f.Value)
}

func group(child Node, wrap bool) string {
	if wrap {
		return "(" + child.String() + ")"
	}
	return child.String()
}

func quoteValue(value string) string {
	if strings.ContainsFunc(value, unicode.IsSpace) || strings.ContainsRune(value, ')') {
		return `"` + value + `"`
	}
	return value
}
