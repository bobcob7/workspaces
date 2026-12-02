package wiki

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const frontMatterFence = "---\n"

var extraKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// Parse reads the page file data at path in scope. A file without a title
// takes its first "# " heading, else its last path segment; one without an id
// takes ProvisionalID; missing timestamps take modTime.
func Parse(scope Scope, path string, data []byte, modTime time.Time) (*Page, error) {
	if len(data) > MaxPageBytes {
		return nil, fmt.Errorf("page %s is over %d bytes: %w", path, MaxPageBytes, ErrInvalid)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("page %s is not UTF-8 text without NUL: %w", path, ErrInvalid)
	}
	if err := ValidPath(path); err != nil {
		return nil, fmt.Errorf("page %s: %w", path, err)
	}
	front, body, err := splitFrontMatter(data)
	if err != nil {
		return nil, fmt.Errorf("page %s: %w", path, err)
	}
	page := &Page{
		ID:            ProvisionalID(scope, path),
		IDProvisional: true,
		Scope:         scope,
		Path:          path,
		Body:          string(body),
		ETag:          ETag(data),
		Size:          int64(len(data)),
		CreatedAt:     modTime.UTC(),
		UpdatedAt:     modTime.UTC(),
	}
	if err := parseFields(page, front); err != nil {
		return nil, fmt.Errorf("page %s: %w", path, err)
	}
	if page.Title == "" {
		page.Title = fallbackTitle(page.Body, path)
	}
	if utf8.RuneCountInString(page.Title) > MaxTitleRunes {
		return nil, fmt.Errorf("page %s: title is over %d runes: %w", path, MaxTitleRunes, ErrInvalid)
	}
	return page, nil
}

func parseFields(page *Page, front []byte) error {
	fields, err := decodeFields(front)
	if err != nil {
		return err
	}
	return applyFields(page, fields)
}

// splitFrontMatter returns the YAML between the "---" lines and the body after
// them. Data without front matter is all body.
func splitFrontMatter(data []byte) ([]byte, []byte, error) {
	if !bytes.HasPrefix(data, []byte(frontMatterFence)) {
		return nil, data, nil
	}
	rest := data[len(frontMatterFence):]
	start, next := closingFence(rest)
	if start < 0 {
		return nil, nil, fmt.Errorf("front matter is not closed by a --- line: %w", ErrInvalid)
	}
	front := rest[:start]
	if len(front) > MaxFrontMatterBytes {
		return nil, nil, fmt.Errorf("front matter is over %d bytes: %w", MaxFrontMatterBytes, ErrInvalid)
	}
	return front, rest[next:], nil
}

// closingFence finds the first line of text that is exactly "---". It returns
// the index where that line starts and the index just past it, or -1 and -1
// when there is no such line. A final "---" with no newline closes the text.
func closingFence(text []byte) (int, int) {
	const line = "---"
	switch {
	case bytes.HasPrefix(text, []byte(line+"\n")):
		return 0, len(line) + 1
	case bytes.Equal(text, []byte(line)):
		return 0, len(line)
	}
	if i := bytes.Index(text, []byte("\n"+line+"\n")); i >= 0 {
		return i + 1, i + 1 + len(line) + 1
	}
	if bytes.HasSuffix(text, []byte("\n"+line)) {
		return len(text) - len(line), len(text)
	}
	return -1, -1
}

// decodeFields reads the front matter into its top-level value nodes, refusing
// anchors, aliases, custom tags and duplicate keys.
func decodeFields(front []byte) (map[string]*yaml.Node, error) {
	fields := map[string]*yaml.Node{}
	var doc yaml.Node
	if err := yaml.Unmarshal(front, &doc); err != nil {
		return nil, fmt.Errorf("reading front matter: %w: %w", err, ErrInvalid)
	}
	if len(doc.Content) == 0 {
		return fields, nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("front matter is not a mapping: %w", ErrInvalid)
	}
	if err := checkYAMLNode(root); err != nil {
		return nil, err
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, value := root.Content[i], root.Content[i+1]
		if key.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("front matter key is not a name: %w", ErrInvalid)
		}
		if _, dup := fields[key.Value]; dup {
			return nil, fmt.Errorf("front matter key %s is repeated: %w", key.Value, ErrInvalid)
		}
		fields[key.Value] = value
	}
	return fields, nil
}

func checkYAMLNode(node *yaml.Node) error {
	if node.Kind == yaml.AliasNode || node.Anchor != "" {
		return fmt.Errorf("front matter anchors and aliases are not allowed: %w", ErrInvalid)
	}
	if isCustomTag(node.Tag) {
		return fmt.Errorf("front matter tag %s is not allowed: %w", node.Tag, ErrInvalid)
	}
	for _, child := range node.Content {
		if err := checkYAMLNode(child); err != nil {
			return err
		}
	}
	return nil
}

func isCustomTag(tag string) bool {
	return tag != "" && !strings.HasPrefix(tag, "!!") && !strings.HasPrefix(tag, "tag:yaml.org,2002:")
}

func applyFields(page *Page, fields map[string]*yaml.Node) error {
	extras := map[string]any{}
	for key, node := range fields {
		known, err := applyKnownField(page, key, node)
		if err != nil {
			return err
		}
		if known {
			continue
		}
		value, err := extraValue(key, node)
		if err != nil {
			return err
		}
		extras[key] = value
	}
	if len(extras) > MaxExtraKeys {
		return fmt.Errorf("front matter has more than %d extra keys: %w", MaxExtraKeys, ErrInvalid)
	}
	if len(extras) > 0 {
		page.Extra = extras
	}
	return nil
}

func applyKnownField(page *Page, key string, node *yaml.Node) (bool, error) {
	switch key {
	case "id":
		return true, setID(page, node)
	case "title":
		return true, setTitle(page, node)
	case "tags":
		return true, setTags(page, node)
	case "aliases":
		return true, setAliases(page, node)
	case "created_at":
		return true, setTime(&page.CreatedAt, key, node)
	case "updated_at":
		return true, setTime(&page.UpdatedAt, key, node)
	}
	return false, nil
}

func setID(page *Page, node *yaml.Node) error {
	id, err := scalarText(node)
	if err != nil {
		return fmt.Errorf("id: %w", err)
	}
	if id == "" {
		return nil
	}
	if !ValidID(id) {
		return fmt.Errorf("id %q is not wp- and 12 hex digits: %w", id, ErrInvalid)
	}
	page.ID = id
	page.IDProvisional = false
	return nil
}

func setTitle(page *Page, node *yaml.Node) error {
	title, err := scalarText(node)
	if err != nil {
		return fmt.Errorf("title: %w", err)
	}
	page.Title = title
	return nil
}

func setTags(page *Page, node *yaml.Node) error {
	tags, err := textList(node, MaxTags)
	if err != nil {
		return fmt.Errorf("tags: %w", err)
	}
	for i, tag := range tags {
		tags[i] = strings.ToLower(tag)
		if !ValidTag(tags[i]) {
			return fmt.Errorf("tag %q: %w", tag, ErrInvalid)
		}
	}
	page.Tags = tags
	return nil
}

func setAliases(page *Page, node *yaml.Node) error {
	aliases, err := textList(node, MaxAliases)
	if err != nil {
		return fmt.Errorf("aliases: %w", err)
	}
	for _, alias := range aliases {
		if err := ValidPath(alias); err != nil {
			return fmt.Errorf("alias %q: %w", alias, err)
		}
	}
	page.Aliases = aliases
	return nil
}

func setTime(target *time.Time, key string, node *yaml.Node) error {
	text, err := scalarText(node)
	if err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	if text == "" {
		return nil
	}
	when, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return fmt.Errorf("%s %q is not RFC 3339: %w", key, text, ErrInvalid)
	}
	*target = when.UTC()
	return nil
}

// scalarText is the text of a string, timestamp or null scalar; null is "".
func scalarText(node *yaml.Node) (string, error) {
	if node.Kind == yaml.ScalarNode {
		switch node.ShortTag() {
		case "!!str", "!!timestamp":
			return node.Value, nil
		case "!!null":
			return "", nil
		}
	}
	return "", fmt.Errorf("value must be text, not %s: %w", node.ShortTag(), ErrInvalid)
}

// textList is the items of a list of text, or nil for null, holding at most limit items.
func textList(node *yaml.Node, limit int) ([]string, error) {
	if node.Kind == yaml.ScalarNode && node.ShortTag() == "!!null" {
		return nil, nil
	}
	if node.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("value must be a list, not %s: %w", node.ShortTag(), ErrInvalid)
	}
	if len(node.Content) > limit {
		return nil, fmt.Errorf("list has more than %d items: %w", limit, ErrInvalid)
	}
	items := make([]string, 0, len(node.Content))
	for _, item := range node.Content {
		text, err := scalarText(item)
		if err != nil {
			return nil, err
		}
		items = append(items, text)
	}
	return items, nil
}

func extraValue(key string, node *yaml.Node) (any, error) {
	if !extraKeyPattern.MatchString(key) {
		return nil, fmt.Errorf("front matter key %q is not [a-z][a-z0-9_]{0,31}: %w", key, ErrInvalid)
	}
	if node.Kind == yaml.SequenceNode {
		return extraList(key, node)
	}
	if node.Kind != yaml.ScalarNode {
		return nil, fmt.Errorf("front matter key %s has an unsupported value: %w", key, ErrInvalid)
	}
	return extraScalar(key, node)
}

func extraScalar(key string, node *yaml.Node) (any, error) {
	switch node.ShortTag() {
	case "!!str":
		if len(node.Value) > MaxExtraString {
			return nil, fmt.Errorf("front matter key %s is over %d bytes: %w", key, MaxExtraString, ErrInvalid)
		}
		return node.Value, nil
	case "!!int":
		return decodeScalar[int64](key, node)
	case "!!float":
		return decodeScalar[float64](key, node)
	case "!!bool":
		return decodeScalar[bool](key, node)
	}
	return nil, fmt.Errorf("front matter key %s has an unsupported value: %w", key, ErrInvalid)
}

func decodeScalar[T int64 | float64 | bool](key string, node *yaml.Node) (any, error) {
	var value T
	if err := node.Decode(&value); err != nil {
		return nil, fmt.Errorf("front matter key %s: %w: %w", key, err, ErrInvalid)
	}
	return value, nil
}

func extraList(key string, node *yaml.Node) ([]string, error) {
	items, err := textList(node, MaxListItems)
	if err != nil {
		return nil, fmt.Errorf("front matter key %s: %w", key, err)
	}
	for _, item := range items {
		if len(item) > MaxExtraString {
			return nil, fmt.Errorf("front matter key %s has an item over %d bytes: %w", key, MaxExtraString, ErrInvalid)
		}
	}
	return items, nil
}

// fallbackTitle is the first "# " heading of body, else the last path segment.
func fallbackTitle(body, path string) string {
	for line := range strings.SplitSeq(body, "\n") {
		heading, found := strings.CutPrefix(line, "# ")
		if found && strings.TrimSpace(heading) != "" {
			return strings.TrimSpace(heading)
		}
	}
	return path[strings.LastIndex(path, "/")+1:]
}

// ETag is the entity tag of a page's file bytes: "sha256:" and the hex digest.
func ETag(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Render is the page file for p: front matter in a fixed key order, then the
// body. It panics when Extra holds a type other than string, int64, float64,
// bool or []string, so callers validate Extra before they render.
func Render(p *Page) []byte {
	var out bytes.Buffer
	out.WriteString(frontMatterFence)
	out.Write(encodeFrontMatter(p))
	out.WriteString(frontMatterFence)
	out.WriteString(p.Body)
	return out.Bytes()
}

func encodeFrontMatter(p *Page) []byte {
	root := &yaml.Node{Kind: yaml.MappingNode}
	appendField(root, "id", scalarNode(p.ID))
	appendField(root, "title", scalarNode(p.Title))
	appendField(root, "tags", listNode(p.Tags))
	appendField(root, "aliases", listNode(p.Aliases))
	appendField(root, "created_at", timeNode(p.CreatedAt))
	appendField(root, "updated_at", timeNode(p.UpdatedAt))
	for _, key := range slices.Sorted(maps.Keys(p.Extra)) {
		appendField(root, key, extraNode(p.Extra[key]))
	}
	out, err := yaml.Marshal(root)
	if err != nil {
		// A tree built here always encodes, so a failure is a programming error.
		panic(fmt.Sprintf("encoding front matter: %v", err))
	}
	return out
}

func appendField(mapping *yaml.Node, key string, value *yaml.Node) {
	mapping.Content = append(mapping.Content, scalarNode(key), value)
}

func scalarNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func plainNode(tag, value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
}

func listNode(items []string) *yaml.Node {
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	for _, item := range items {
		list.Content = append(list.Content, scalarNode(item))
	}
	return list
}

func timeNode(when time.Time) *yaml.Node {
	return plainNode("!!timestamp", when.UTC().Format(time.RFC3339))
}

func extraNode(value any) *yaml.Node {
	switch v := value.(type) {
	case string:
		return scalarNode(v)
	case int64:
		return plainNode("!!int", strconv.FormatInt(v, 10))
	case float64:
		return plainNode("!!float", formatFloat(v))
	case bool:
		return plainNode("!!bool", strconv.FormatBool(v))
	case []string:
		return listNode(v)
	}
	panic(fmt.Sprintf("front matter value of type %T is not allowed", value))
}

// formatFloat writes f so that it reads back as a float, not an int.
func formatFloat(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return ".inf"
	case math.IsInf(f, -1):
		return "-.inf"
	case math.IsNaN(f):
		return ".nan"
	}
	text := strconv.FormatFloat(f, 'g', -1, 64)
	if strings.ContainsAny(text, ".e") {
		return text
	}
	return text + ".0"
}
