package schema_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.farcloser.world/toml"
	"go.farcloser.world/toml/schema"
)

// TestOrderGolden holds key ordering to an input and the output it must give, in
// testdata/order: <name>.toml, with <name>.schema.json, formats to
// <name>.formatted.toml. Every input is valid against its schema.
func TestOrderGolden(t *testing.T) {
	t.Parallel()

	schemas, err := filepath.Glob(filepath.Join("testdata", "order", "*.schema.json"))
	if err != nil || len(schemas) == 0 {
		t.Fatalf("list the golden files: %v", err)
	}

	for _, schemaPath := range schemas {
		base := strings.TrimSuffix(schemaPath, ".schema.json")

		t.Run(filepath.Base(base), func(t *testing.T) {
			t.Parallel()

			loaded, err := schema.Load(schemaPath)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}

			source, err := os.ReadFile(base + ".toml")
			if err != nil {
				t.Fatalf("read: %v", err)
			}

			want, err := os.ReadFile(base + ".formatted.toml")
			if err != nil {
				t.Fatalf("read the expected output: %v", err)
			}

			doc, err := toml.Parse(source)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}

			if err := loaded.Validate(doc); err != nil {
				t.Fatalf("Validate: %v", err)
			}

			if got := formatted(t, source, toml.WithOrder(loaded.Order)); !bytes.Equal(got, want) {
				t.Fatalf("Format:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// writeSchema writes a schema into a directory of its own and returns its path.
func writeSchema(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "schema.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write the schema: %v", err)
	}

	return path
}

func loadSchema(t *testing.T, content string) *schema.Schema {
	t.Helper()

	loaded, err := schema.Load(writeSchema(t, content))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	return loaded
}

func parse(t *testing.T, source []byte) *toml.Document {
	t.Helper()

	doc, err := toml.Parse(source)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	return doc
}

// formatted parses input, formats it, and checks the result is a fixed point.
func formatted(t *testing.T, input []byte, opts ...toml.Option) []byte {
	t.Helper()

	once, err := parse(t, input).Format(opts...)
	if err != nil {
		t.Fatalf("Format: %v\ninput:\n%s", err, input)
	}

	twice, err := parse(t, once).Format(opts...)
	if err != nil {
		t.Fatalf("Format of the formatted document: %v", err)
	}

	if !bytes.Equal(once, twice) {
		t.Fatalf("Format is not idempotent:\nonce:\n%s\ntwice:\n%s", once, twice)
	}

	return once
}

// violation is what a test expects of one: where, and a part of its message.
type violation struct {
	line, column int
	key          string
	msg          string
}

// TestValidate holds each violation to the place that writes the value: the key of
// a key-value, a table's header, an array's element, a table defined only through
// the keys it holds at its first one, and the document's start for what is missing
// from the root.
func TestValidate(t *testing.T) {
	t.Parallel()

	loaded := loadSchema(t, `{
		"$schema": "https://json-schema.org/draft/2020-12/schema",
		"type": "object",
		"required": ["name"],
		"properties": {
			"name": { "type": "string" },
			"port": { "type": "integer", "maximum": 65535 },
			"ratio": { "type": "number" },
			"when": { "type": "string", "pattern": "^1979-05-27T07:32:00" },
			"day": { "type": "string", "pattern": "^\\d{4}-\\d{2}-\\d{2}$" },
			"server": {
				"type": "object",
				"required": ["host"],
				"properties": { "host": { "type": "string" } },
				"additionalProperties": false
			},
			"tags": { "type": "array", "items": { "type": "string" } },
			"bin": { "type": "array", "items": { "type": "object", "properties": { "path": { "type": "string" } } } },
			"dep": { "anyOf": [{ "type": "string" }, { "type": "object", "required": ["version"] }] }
		}
	}`)

	cases := []struct {
		name   string
		source string
		want   []violation
	}{
		{name: "valid", source: "name = \"n\"\nport = 80\nratio = 1\nwhen = 1979-05-27T07:32:00Z\nday = 1979-05-27\n"},
		{
			name:   "missing from the root",
			source: "port = 80\n",
			want:   []violation{{1, 1, "", "missing property 'name'"}},
		},
		{
			name:   "a key-value",
			source: "name = \"n\"\n  port = 70000\n",
			want:   []violation{{2, 3, "port", "maximum"}},
		},
		{
			name:   "an inline table's key",
			source: "name = \"n\"\nserver = { host = 1 }\n",
			want:   []violation{{2, 12, "server.host", "want string"}},
		},
		{
			name:   "a header",
			source: "name = \"n\"\n[server]\nport = 1\n",
			want: []violation{
				{2, 1, "server", "missing property 'host'"},
				{3, 1, "server.port", "not allowed"},
			},
		},
		{
			name:   "a dotted key's part",
			source: "name = \"n\"\nserver.host = true\n",
			want:   []violation{{2, 8, "server.host", "want string"}},
		},
		{
			name:   "an array's element",
			source: "name = \"n\"\ntags = [\"a\", 2]\n",
			want:   []violation{{2, 14, "tags.1", "want string"}},
		},
		{
			name:   "an array of tables' element",
			source: "name = \"n\"\n[[bin]]\npath = \"a\"\n[[bin]]\npath = 1\n",
			want:   []violation{{5, 1, "bin.1.path", "want string"}},
		},
		{
			name:   "a table defined by what it holds",
			source: "name = \"n\"\n[server.inner]\n",
			want: []violation{
				{2, 1, "server", "missing property 'host'"},
				{2, 1, "server.inner", "not allowed"},
			},
		},
		{
			name:   "anyOf says each branch",
			source: "name = \"n\"\ndep = { path = \"x\" }\n",
			want:   []violation{{2, 1, "dep", "'anyOf' failed: got object, want string; missing property 'version'"}},
		},
		{
			name:   "a date-time is a string",
			source: "name = \"n\"\nwhen = 2000-01-01T00:00:00Z\nday = 07:32:00\n",
			want: []violation{
				{2, 1, "when", "does not match pattern"},
				{3, 1, "day", "does not match pattern"},
			},
		},
		{
			name:   "nan is not a JSON number",
			source: "name = \"n\"\nratio = nan\n",
			want:   []violation{{2, 1, "ratio", "invalid jsonType"}},
		},
		{
			name:   "an escaped key",
			source: "name = \"n\"\nserver = { \"ho\\u0073t\" = 1 }\n",
			want:   []violation{{2, 12, "server.host", "want string"}},
		},
		{
			name:   "columns count characters",
			source: "name = \"é\"\nserver = { \"é\" = 1, host = \"h\" }\n",
			want:   []violation{{2, 12, "server.é", "not allowed"}},
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			doc, err := toml.Parse([]byte(test.source))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}

			err = loaded.Validate(doc)
			if test.want == nil {
				if err != nil {
					t.Fatalf("Validate = %v, want nil", err)
				}

				return
			}

			violations, ok := errors.AsType[schema.Violations](err)
			if !ok || !errors.Is(err, schema.ErrViolation) {
				t.Fatalf("Validate = %v, want violations", err)
			}

			if len(violations) != len(test.want) {
				t.Fatalf("Validate gave %d violations, want %d:\n%v", len(violations), len(test.want), err)
			}

			for i, want := range test.want {
				got := violations[i]
				if got.Line != want.line || got.Column != want.column || strings.Join(got.Key, ".") != want.key ||
					!strings.Contains(got.Msg, want.msg) {
					t.Errorf("violation %d = %v, want line %d, column %d, key %q, saying %q",
						i, got, want.line, want.column, want.key, want.msg)
				}
			}
		})
	}
}

// TestLoadRefuses holds Load to errors that say what is wrong, and to
// never fetching a schema.
func TestLoadRefuses(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"not JSON":            `{`,
		"not a schema":        `{"type": 1}`,
		"a remote reference":  `{"$ref": "https://json.schemastore.org/cargo.json"}`,
		"an unknown strategy": `{"x-tombi-table-keys-order": "random"}`,
		"an unknown group":    `{"x-tombi-table-keys-order": {"keys": "ascending"}}`,
		"schema order outside properties": `{
			"x-tombi-table-keys-order": {"additionalProperties": "schema"}
		}`,
		"an annotation that is neither": `{"x-tombi-table-keys-order": 1}`,
	}

	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, err := schema.Load(writeSchema(t, content)); !errors.Is(err, schema.ErrInvalid) {
				t.Fatalf("Load = %v, want an error wrapping ErrInvalid", err)
			}
		})
	}

	t.Run("a missing file", func(t *testing.T) {
		t.Parallel()

		_, err := schema.Load(filepath.Join(t.TempDir(), "absent.json"))
		if !errors.Is(err, fs.ErrNotExist) || errors.Is(err, schema.ErrInvalid) {
			t.Fatalf("Load = %v, want the error reading the file", err)
		}
	})

	t.Run("a missing referenced file", func(t *testing.T) {
		t.Parallel()

		_, err := schema.Load(writeSchema(t, `{"$ref": "absent.json"}`))
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("Load = %v, want the error reading the file", err)
		}
	})
}

// TestNanAndInfUnderASchema holds nan and inf, which are no JSON numbers, to what
// Schema says of them: refused by a schema that applies to the value, whatever it
// holds, and let through by the schema that accepts everything and where no schema
// applies to the value.
func TestNanAndInfUnderASchema(t *testing.T) {
	t.Parallel()

	accepting := []string{
		`{}`,
		`true`,
		`{"type": "object"}`,
		`{"required": ["x"]}`,
		`{"properties": {"x": {}}}`,
		`{"properties": {"x": true}, "additionalProperties": false}`,
		`{"x-tombi-table-keys-order": "ascending"}`,
	}

	applying := []string{
		`{"properties": {"x": {"type": "number"}}}`,
		`{"properties": {"x": {"type": "string"}}}`,
		`{"properties": {"x": {"minimum": 0}}}`,
		`{"properties": {"x": {"enum": [1, 2]}}}`,
		`{"properties": {"x": {"not": {"type": "string"}}}}`,
		`{"properties": {"x": {"minLength": 3}}}`,
		`{"properties": {"x": {"anyOf": [{"type": "number"}, {"type": "string"}]}}}`,
		`{"additionalProperties": {"type": "number"}}`,
		`{"properties": {"x": {"description": "a ratio"}}}`,
		`{"properties": {"x": {"$comment": "a ratio"}}}`,
		`{"properties": {"x": {"default": 1}}}`,
		`{"properties": {"x": {"nobodysKeyword": 1}}}`,
		`{"properties": {"x": {"maxItems": 1}}}`,
		`{"patternProperties": {"^x$": {"title": "a ratio"}}}`,
	}

	for _, value := range []string{"nan", "+nan", "inf", "-inf"} {
		doc, err := toml.Parse([]byte("x = " + value + "\n"))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}

		for _, content := range accepting {
			if err := loadSchema(t, content).Validate(doc); err != nil {
				t.Errorf("x = %s under %s: Validate = %v, want nil", value, content, err)
			}
		}

		for _, content := range applying {
			violations, ok := errors.AsType[schema.Violations](loadSchema(t, content).Validate(doc))
			if !ok || len(violations) != 1 || strings.Join(violations[0].Key, ".") != "x" {
				t.Errorf("x = %s under %s: Validate = %v, want one violation at x", value, content, violations)
			}
		}
	}
}

// TestValidatePlacesAValueWhereItIsFirstDefined holds a violation to the first of
// the places that define its value, and to its own value's, whatever its key holds:
// a key written "a:b" or ab is not the key b of a table a.
func TestValidatePlacesAValueWhereItIsFirstDefined(t *testing.T) {
	t.Parallel()

	loaded := loadSchema(t, `{
		"properties": {
			"a": {"required": ["x"], "properties": {"b": {"type": "string"}}},
			"a:b": {"type": "string"},
			"ab": {"type": "string"},
			"1:a": {"properties": {"b": {"type": "string"}}}
		}
	}`)

	doc, err := toml.Parse([]byte("\"a:b\" = 1\nab = 2\n\n\"1:a\".b = 3\na.b = 4\na.c = 5\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	violations, ok := errors.AsType[schema.Violations](loaded.Validate(doc))
	if !ok {
		t.Fatal("Validate gave no violations")
	}

	var got []string
	for _, each := range violations {
		got = append(got, fmt.Sprintf("%d:%d %q", each.Line, each.Column, each.Key))
	}

	want := []string{`1:1 ["a:b"]`, `2:1 ["ab"]`, `4:7 ["1:a" "b"]`, `5:1 ["a"]`, `5:3 ["a" "b"]`}
	if !slices.Equal(got, want) {
		t.Errorf("the violations are at %v, want %v", got, want)
	}
}
