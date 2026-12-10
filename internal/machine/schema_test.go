package machine

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompileSchema(t *testing.T) {
	t.Parallel()
	t.Run("accepts a draft 2020-12 schema", func(t *testing.T) {
		t.Parallel()
		_, err := CompileSchema([]byte(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object"}`))
		require.NoError(t, err)
	})
	t.Run("accepts a local $ref", func(t *testing.T) {
		t.Parallel()
		raw := `{"$defs":{"n":{"type":"integer"}},"type":"object","properties":{"line":{"$ref":"#/$defs/n"}}}`
		_, err := CompileSchema([]byte(raw))
		require.NoError(t, err)
	})
	t.Run("refuses a remote $ref", func(t *testing.T) {
		t.Parallel()
		raw := `{"type":"object","properties":{"x":{"$ref":"https://example.com/other.json"}}}`
		_, err := CompileSchema([]byte(raw))
		assert.ErrorIs(t, err, ErrSchemaInvalid)
	})
	t.Run("refuses a remote $dynamicRef at the loader", func(t *testing.T) {
		t.Parallel()
		_, err := CompileSchema([]byte(`{"$dynamicRef":"https://example.com/x.json"}`))
		require.ErrorIs(t, err, ErrSchemaInvalid)
		assert.ErrorContains(t, err, "is not local")
	})
	t.Run("refuses a relative file $ref", func(t *testing.T) {
		t.Parallel()
		raw := `{"type":"object","properties":{"x":{"$ref":"other.json"}}}`
		_, err := CompileSchema([]byte(raw))
		assert.ErrorIs(t, err, ErrSchemaInvalid)
	})
	t.Run("refuses a schema over 64 KiB", func(t *testing.T) {
		t.Parallel()
		padding := strings.Repeat("a", maxSchemaSize)
		raw := `{"type":"object","description":"` + padding + `"}`
		_, err := CompileSchema([]byte(raw))
		assert.ErrorIs(t, err, ErrSchemaInvalid)
	})
	t.Run("refuses text that is not JSON", func(t *testing.T) {
		t.Parallel()
		_, err := CompileSchema([]byte(`{"type":`))
		assert.ErrorIs(t, err, ErrSchemaInvalid)
	})
}

func TestSchemaValidateData(t *testing.T) {
	t.Parallel()
	schema, err := CompileSchema([]byte(`{
		"type":"object",
		"required":["verdict","findings"],
		"properties":{
			"verdict":{"type":"string"},
			"findings":{"type":"array","items":{"type":"object","required":["line"],"properties":{"line":{"type":"integer"}}}}
		}
	}`))
	require.NoError(t, err)
	t.Run("returns nil for valid data", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, ValidateData(schema, []byte(`{"verdict":"PASS","findings":[{"line":3}]}`)))
	})
	t.Run("reports the JSON pointer of each failure", func(t *testing.T) {
		t.Parallel()
		errs := ValidateData(schema, []byte(`{"verdict":"PASS","findings":[{"line":"x"}]}`))
		require.Len(t, errs, 1)
		assert.Equal(t, "/findings/0/line", errs[0].Path)
		assert.NotEmpty(t, errs[0].Message)
	})
	t.Run("reports a missing required property at the root", func(t *testing.T) {
		t.Parallel()
		errs := ValidateData(schema, []byte(`{"verdict":"PASS"}`))
		require.NotEmpty(t, errs)
		assert.Empty(t, errs[0].Path)
	})
	t.Run("reports text that is not JSON", func(t *testing.T) {
		t.Parallel()
		errs := ValidateData(schema, []byte(`{"verdict":`))
		require.Len(t, errs, 1)
		assert.True(t, strings.HasPrefix(errs[0].Message, "not JSON: "), errs[0].Message)
	})
	t.Run("escapes / and ~ in the pointer per RFC 6901", func(t *testing.T) {
		t.Parallel()
		escSchema, err := CompileSchema([]byte(`{"type":"object","properties":{"a/b":{"type":"integer"},"c~d":{"type":"integer"}}}`))
		require.NoError(t, err)
		errs := ValidateData(escSchema, []byte(`{"a/b":"x","c~d":"y"}`))
		paths := make([]string, 0, len(errs))
		for _, e := range errs {
			paths = append(paths, e.Path)
		}
		assert.ElementsMatch(t, []string{"/a~1b", "/c~0d"}, paths)
	})
	t.Run("returns at most 20 errors", func(t *testing.T) {
		t.Parallel()
		arraySchema, err := CompileSchema([]byte(`{"type":"array","items":{"type":"integer"}}`))
		require.NoError(t, err)
		data := "[" + strings.TrimSuffix(strings.Repeat(`"x",`, 30), ",") + "]"
		errs := ValidateData(arraySchema, []byte(data))
		assert.Len(t, errs, 20)
	})
}

func TestSchemaCheckLocalRefs(t *testing.T) {
	t.Parallel()
	t.Run("accepts a fragment ref", func(t *testing.T) {
		t.Parallel()
		assert.NoError(t, checkLocalRefs(map[string]any{"$ref": "#/$defs/n"}))
	})
	t.Run("refuses a remote ref", func(t *testing.T) {
		t.Parallel()
		err := checkLocalRefs(map[string]any{"$ref": "https://example.com/x.json"})
		assert.ErrorIs(t, err, ErrSchemaInvalid)
	})
	t.Run("refuses a relative ref nested in an array", func(t *testing.T) {
		t.Parallel()
		doc := map[string]any{"allOf": []any{map[string]any{"$ref": "other.json"}}}
		assert.ErrorIs(t, checkLocalRefs(doc), ErrSchemaInvalid)
	})
	t.Run("ignores a property that is named $ref", func(t *testing.T) {
		t.Parallel()
		doc := map[string]any{"properties": map[string]any{"$ref": map[string]any{"type": "string"}}}
		assert.NoError(t, checkLocalRefs(doc))
	})
}

func TestSchemaRefuseLoader(t *testing.T) {
	t.Parallel()
	t.Run("refuses every URL with ErrSchemaInvalid", func(t *testing.T) {
		t.Parallel()
		_, err := refuseLoader{}.Load("https://example.com/x.json")
		assert.ErrorIs(t, err, ErrSchemaInvalid)
	})
}
