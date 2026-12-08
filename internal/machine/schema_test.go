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

func TestValidateData(t *testing.T) {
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
		assert.NotEmpty(t, errs[0].Message)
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
