package machine

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

const (
	// maxSchemaSize is the largest result schema ws accepts, in bytes.
	maxSchemaSize = 64 << 10
	// maxSchemaErrors caps the failures ValidateData reports, so a child
	// gets a short list it can fix in one retry.
	maxSchemaErrors = 20
	// schemaURL names the compiled schema. Nothing ever loads it: the
	// schema is added as a resource, and refuseLoader refuses the rest.
	schemaURL = "https://ws.invalid/result-schema.json"
)

// ErrSchemaInvalid is a result schema that is too large, is not JSON, is
// not a valid 2020-12 schema, or has a $ref that is not local.
var ErrSchemaInvalid = errors.New("invalid result schema")

// SchemaError is one failure of result data against its schema: a JSON
// Pointer into the data and a one-line message.
type SchemaError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// refuseLoader loads nothing, so a $ref can never reach the network or the
// disk, whatever the schema says.
type refuseLoader struct{}

// Load refuses every URL.
func (refuseLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("%w: $ref to %s is not local", ErrSchemaInvalid, url)
}

// CompileSchema compiles raw as a JSON Schema 2020-12 document. It refuses
// a schema over 64 KiB and any $ref that does not start with "#".
func CompileSchema(raw []byte) (*jsonschema.Schema, error) {
	if len(raw) > maxSchemaSize {
		return nil, fmt.Errorf("%w: %d bytes is over the %d byte limit", ErrSchemaInvalid, len(raw), maxSchemaSize)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: decoding: %w", ErrSchemaInvalid, err)
	}
	if err = checkLocalRefs(doc); err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(refuseLoader{})
	if err = compiler.AddResource(schemaURL, doc); err != nil {
		return nil, fmt.Errorf("%w: adding: %w", ErrSchemaInvalid, err)
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		return nil, fmt.Errorf("%w: compiling: %w", ErrSchemaInvalid, err)
	}
	return compiled, nil
}

// checkLocalRefs is an error for the first "$ref" in doc that is not a
// fragment of this schema.
func checkLocalRefs(doc any) error {
	switch v := doc.(type) {
	case map[string]any:
		if ref, ok := v["$ref"].(string); ok && !strings.HasPrefix(ref, "#") {
			return fmt.Errorf("%w: $ref %q is not local", ErrSchemaInvalid, ref)
		}
		for _, child := range v {
			if err := checkLocalRefs(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range v {
			if err := checkLocalRefs(child); err != nil {
				return err
			}
		}
	}
	return nil
}

// ValidateData checks data, a JSON document, against s. It returns nil
// when data is valid, and otherwise one failure per leaf violation, at
// most 20 of them.
func ValidateData(s *jsonschema.Schema, data []byte) []SchemaError {
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return []SchemaError{{Message: "not JSON: " + err.Error()}}
	}
	err = s.Validate(instance)
	if err == nil {
		return nil
	}
	var verr *jsonschema.ValidationError
	if !errors.As(err, &verr) {
		return []SchemaError{{Message: err.Error()}}
	}
	var out []SchemaError
	collectLeaves(verr, message.NewPrinter(language.English), &out)
	return out
}

// collectLeaves appends the leaves of e to out, stopping at maxSchemaErrors.
func collectLeaves(e *jsonschema.ValidationError, p *message.Printer, out *[]SchemaError) {
	if len(*out) >= maxSchemaErrors {
		return
	}
	if len(e.Causes) > 0 {
		for _, c := range e.Causes {
			collectLeaves(c, p, out)
		}
		return
	}
	text := "does not match the schema"
	if e.ErrorKind != nil {
		text = e.ErrorKind.LocalizedString(p)
	}
	*out = append(*out, SchemaError{Path: jsonPointer(e.InstanceLocation), Message: text})
}

// jsonPointer is the RFC 6901 pointer for the segments, "" for the root.
func jsonPointer(segments []string) string {
	escaper := strings.NewReplacer("~", "~0", "/", "~1")
	var b strings.Builder
	for _, s := range segments {
		b.WriteByte('/')
		b.WriteString(escaper.Replace(s))
	}
	return b.String()
}
