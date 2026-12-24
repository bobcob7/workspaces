package schema

import (
	"bytes"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMinimalStripsAnnotationsAndStillValidates(t *testing.T) {
	t.Parallel()
	minimal, err := Minimal()
	require.NoError(t, err)
	for _, key := range annotationKeys {
		assert.NotContains(t, string(minimal), `"`+key+`"`, "minimal schema still carries %s", key)
	}
	assert.Contains(t, string(minimal), `"additionalProperties": false`)
	assert.Less(t, len(minimal), len(Annotated())/2, "minimal should be a fraction of the annotated source")
	var decoded any
	require.NoError(t, json.Unmarshal(minimal, &decoded))
}

func TestEveryObjectRejectsUnknownFields(t *testing.T) {
	t.Parallel()
	var document map[string]any
	require.NoError(t, json.Unmarshal(Annotated(), &document))
	objects := 0
	var walk func(node any)
	walk = func(node any) {
		object, ok := node.(map[string]any)
		if !ok {
			return
		}
		if object["type"] == "object" {
			objects++
			assert.Equal(t, false, object["additionalProperties"], "an object schema allows unknown fields")
		}
		for _, key := range []string{"properties", "$defs"} {
			if group, ok := object[key].(map[string]any); ok {
				for _, child := range group {
					walk(child)
				}
			}
		}
		if items, ok := object["items"]; ok {
			walk(items)
		}
	}
	walk(document)
	assert.Equal(t, 5, objects, "root, comment, anchor, suggestion and prior")
}

func TestVersionIsTheFormatVersion(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "1", Version())
}

func TestValidateReportsEveryLeafFailure(t *testing.T) {
	t.Parallel()
	validator, err := NewValidator()
	require.NoError(t, err)
	tests := []struct {
		name    string
		source  string
		path    string
		message string
		field   string
	}{
		{
			name:    "an unknown field names the nearest real one",
			source:  `{"file":"a.go","end-line":3}`,
			path:    "/comments/0/anchors/0",
			message: `unknown field "end-line" — did you mean "end_line"?`,
			field:   "end_line",
		},
		{
			name:    "a priority above the band is named with its maximum",
			source:  `{"id":"a-1","priority":12,"category":"style","body":"` + strings.Repeat("b", 30) + `","anchors":[],"suggestions":[]}`,
			path:    "/comments/0/priority",
			message: "12 is greater than the maximum of 10",
			field:   "priority",
		},
		{
			// A newline embedded in an anchor path is the P0 this test guards:
			// it must be rejected by the schema pattern, not just by
			// internal/structural's pathProblem, since either gate alone is a
			// single point of failure (docs/features/combined-reviews.md §8.3.2
			// and the anchor-path-safe check).
			name:    "a newline in the anchor path is rejected",
			source:  `{"file":"internal/legacy/parse.go\n# FORGED HEADING"}`,
			path:    "/comments/0/anchors/0/file",
			message: `"internal/legacy/parse.go\n# FORGED HEADING" does not match ^[^/\\\n\r][^\\\n\r]*$`,
			field:   "file",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			instance := document(t, test.source, test.path)
			failures := validator.Validate(instance)
			found := false
			for _, failure := range failures {
				if failure.Path == test.path && failure.Message == test.message {
					found = true
					assert.Equal(t, test.field, failure.Field)
				}
			}
			assert.True(t, found, "wanted %q at %q, got %+v", test.message, test.path, failures)
		})
	}
}

func TestValidateReportsOneFailurePerPriorFault(t *testing.T) {
	t.Parallel()
	validator, err := NewValidator()
	require.NoError(t, err)
	const ref = `"ref":"9219c68/go:dropped-context-1"`
	tests := []struct {
		name  string
		prior string
		path  string
		field string
	}{
		{name: "a bad relation", prior: `{` + ref + `,"relation":"again"}`, path: "/comments/0/prior/relation", field: "relation"},
		{name: "an unknown key", prior: `{` + ref + `,"relation":"repeats","note":"x"}`, path: "/comments/0/prior", field: ""},
		{name: "a missing ref", prior: `{"relation":"repeats"}`, path: "/comments/0/prior", field: "comments.prior.ref"},
		{name: "a missing relation", prior: `{` + ref + `}`, path: "/comments/0/prior", field: "relation"},
		{name: "a malformed ref", prior: `{"ref":"main","relation":"repeats"}`, path: "/comments/0/prior/ref", field: "comments.prior.ref"},
		{name: "not an object", prior: `"9219c68"`, path: "/comments/0/prior", field: "prior"},
		{name: "a long why_now", prior: `{` + ref + `,"relation":"repeats","why_now":"` + strings.Repeat("w", 1001) + `"}`, path: "/comments/0/prior/why_now", field: "why_now"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			failures := validator.Validate(withPrior(t, test.prior))
			require.Len(t, failures, 1)
			assert.Equal(t, test.path, failures[0].Path)
			if test.field != "" {
				assert.Equal(t, test.field, failures[0].Field)
			}
		})
	}
}

func TestValidateAcceptsAPrior(t *testing.T) {
	t.Parallel()
	validator, err := NewValidator()
	require.NoError(t, err)
	for _, prior := range []string{
		`{"ref":"9219c68/go:dropped-context-1","relation":"repeats"}`,
		`{"ref":"4f2c1a9e8b3d7c5a1f0e2d4b6a8c9e1f3a5b7c9d/go.2:a-1","relation":"follows","why_now":""}`,
	} {
		assert.Empty(t, validator.Validate(withPrior(t, prior)), prior)
	}
}

func TestValidateAcceptsTheExampleDocument(t *testing.T) {
	t.Parallel()
	validator, err := NewValidator()
	require.NoError(t, err)
	instance := decode(t, valid)
	assert.Empty(t, validator.Validate(instance))
}

func TestNearestFieldStaysWithinEditDistanceTwo(t *testing.T) {
	t.Parallel()
	allowed := []string{"file", "ref", "line", "end_line"}
	nearest, ok := nearestField("end-line", allowed)
	assert.True(t, ok)
	assert.Equal(t, "end_line", nearest)
	_, ok = nearestField("completely-different", allowed)
	assert.False(t, ok)
}

// document splices a fragment into an otherwise valid review at the given path,
// so one test case exercises exactly one failure.
func document(t *testing.T, fragment, path string) any {
	t.Helper()
	var value any
	require.NoError(t, json.Unmarshal([]byte(fragment), &value))
	root, ok := decode(t, valid).(map[string]any)
	require.True(t, ok)
	comments, ok := root["comments"].([]any)
	require.True(t, ok)
	comment, ok := comments[0].(map[string]any)
	require.True(t, ok)
	switch {
	case strings.Contains(path, "/anchors/"):
		comment["anchors"] = []any{value}
	default:
		comments[0] = value
	}
	return root
}

// withPrior is the valid document with prior set on its comment.
func withPrior(t *testing.T, prior string) any {
	t.Helper()
	source := strings.Replace(valid, `"id":`, `"prior": `+prior+`, "id":`, 1)
	require.NotEqual(t, valid, source)
	return decode(t, source)
}

func decode(t *testing.T, source string) any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader([]byte(source)))
	decoder.UseNumber()
	var value any
	require.NoError(t, decoder.Decode(&value))
	return value
}

func TestRatSpellsOutOrdinaryNumbersAndBoundsOversizedOnes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "a priority is spelled out", value: "12", want: "12"},
		{name: "a negative is spelled out", value: "-3", want: "-3"},
		{name: "a fraction keeps its decimal form", value: "3/2", want: "1.5"},
		{name: "a number just under the cap is still spelled out", value: "1e150", want: "1" + strings.Repeat("0", 150)},
		{name: "an oversized number collapses to its magnitude", value: "1e100000", want: "1e+100000"},
		{name: "an oversized number keeps six significant digits", value: "12345678901234567890e100000", want: "1.23457e+100019"},
		{name: "an oversized negative keeps its sign", value: "-1e100000", want: "-1e+100000"},
		{name: "an oversized denominator collapses too", value: "1/" + "1" + strings.Repeat("0", 200), want: "1e-200"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			value, ok := new(big.Rat).SetString(test.value)
			require.True(t, ok, "unparseable test value %s", test.value)
			assert.Equal(t, test.want, rat(value))
		})
	}
}

// A document buys unbounded output with a nine-byte field only if rat spells
// the number out; the bound is the point of the check, so pin it directly.
func TestRatBoundsOutputRegardlessOfInputMagnitude(t *testing.T) {
	t.Parallel()
	for _, exponent := range []string{"1e10000", "1e100000", "1e1000000"} {
		value, ok := new(big.Rat).SetString(exponent)
		require.True(t, ok)
		assert.LessOrEqual(t, len(rat(value)), 32, "rendering %s should stay short", exponent)
	}
}

const valid = `{
  "version": "1",
  "verdict": "request_changes",
  "ref": "4f2c1a9e8b3d7c5a1f0e2d4b6a8c9e1f3a5b7c9d",
  "summary": "The retry loop is sound, but the context deadline is not propagated downstream.",
  "comments": [
    {
      "id": "dropped-context-1",
      "priority": 9,
      "category": "correctness",
      "body": "The retry loop calls c.do(context.Background(), req) rather than the caller's ctx.",
      "anchors": [{"file": "internal/fetch/client.go", "line": 88, "end_line": 94}],
      "suggestions": [
        {"summary": "Pass the caller's context through", "effort": "trivial", "scope": "line",
         "pros": ["Deadlines propagate"], "cons": ["Behaviour change"]}
      ]
    }
  ]
}`
