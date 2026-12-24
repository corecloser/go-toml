package toml_test

import (
	"errors"
	"testing"

	"go.farcloser.world/toml"
)

// ordering is a schema that orders the root's keys b, then a, and wants a an
// integer.
const ordering = `{
	"type": "object",
	"x-tombi-table-keys-order": "schema",
	"properties": {"b": {}, "a": {"type": "integer"}}
}`

// TestTheZeroDocumentIsTheEmptyDocument holds every method of a Document that was
// never parsed to what it does on the document Parse makes of no input.
func TestTheZeroDocumentIsTheEmptyDocument(t *testing.T) {
	t.Parallel()

	schema := loadSchema(t, ordering)

	wanting := loadSchema(t, `{"type": "object", "required": ["a"]}`)

	documents := map[string]func() *toml.Document{
		"zero":   func() *toml.Document { return &toml.Document{} },
		"parsed": func() *toml.Document { return parse(t, nil) },
	}

	for name, fresh := range documents {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := fresh()

			if got := doc.Bytes(); len(got) != 0 {
				t.Errorf("Bytes = %q, want nothing", got)
			}

			if location, found := doc.SchemaDirective(); found {
				t.Errorf("SchemaDirective = %q, want none", location)
			}

			read := map[string]any{}
			if failure := doc.Decode(&read); failure != nil || len(read) != 0 {
				t.Errorf("Decode = %v, read %v, want nothing read", failure, read)
			}

			if failure := doc.Validate(schema); failure != nil {
				t.Errorf("Validate = %v", failure)
			}

			if failure := doc.Validate(wanting); !errors.Is(failure, toml.ErrViolation) {
				t.Errorf("Validate against a schema that wants a key = %v, want a violation", failure)
			}

			for _, opts := range [][]toml.Option{nil, {toml.WithSchema(schema)}} {
				if got, failure := doc.Format(opts...); failure != nil || len(got) != 0 {
					t.Errorf("Format = %q, %v, want nothing", got, failure)
				}
			}

			if failure := doc.Delete(toml.Key("a")); !errors.Is(failure, toml.ErrNotFound) {
				t.Errorf("Delete = %v, want an error wrapping ErrNotFound", failure)
			}

			if failure := doc.Set(toml.Path{}, 1); !errors.Is(failure, toml.ErrConflict) {
				t.Errorf("Set at no path = %v, want an error wrapping ErrConflict", failure)
			}

			edits := map[string]struct {
				edit func(*toml.Document) error
				want string
			}{
				"Set": {func(d *toml.Document) error { return d.Set(toml.Key("a"), 1) }, "a = 1\n"},
				"SetTable": {
					func(d *toml.Document) error { return d.SetTable(toml.Key("t"), map[string]any{"a": 1}) },
					"[t]\na = 1\n",
				},
				"Append": {func(d *toml.Document) error { return d.Append(toml.Key("l"), 1) }, "l = [1]\n"},
			}

			for edit, tc := range edits {
				doc := fresh()

				if failure := tc.edit(doc); failure != nil {
					t.Errorf("%s = %v", edit, failure)
				}

				if got := string(doc.Bytes()); got != tc.want {
					t.Errorf("%s wrote %q, want %q", edit, got, tc.want)
				}
			}
		})
	}
}

// TestNoSchemaOrdersNothingAndValidatesNothing holds a nil schema and a zero one to
// ordering nothing wherever an option takes one, and Validate to refusing them: a
// document nothing checked is not one found valid.
func TestNoSchemaOrdersNothingAndValidatesNothing(t *testing.T) {
	t.Parallel()

	const source = "a = \"not an integer\"\nb = 1\n"

	schema := loadSchema(t, ordering)

	// The schema is one that does something: none must not.
	if failure := parse(t, []byte(source)).Validate(schema); !errors.Is(failure, toml.ErrViolation) {
		t.Fatalf("Validate against the schema = %v, want a violation", failure)
	}

	if got, failure := parse(t, []byte(source)).Format(toml.WithSchema(schema)); failure != nil ||
		string(got) != "b = 1\na = \"not an integer\"\n" {
		t.Fatalf("Format with the schema = %q, %v, want b before a", got, failure)
	}

	none := map[string]*toml.Schema{"nil": nil, "zero": {}}

	for name, absent := range none {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := parse(t, []byte(source))

			for held, checked := range map[string]*toml.Document{"the document": doc, "the zero Document": {}} {
				failure := checked.Validate(absent)
				if !errors.Is(failure, toml.ErrSchema) || errors.Is(failure, toml.ErrViolation) {
					t.Errorf("Validate of %s = %v, want an error wrapping ErrSchema and no violation", held, failure)
				}
			}

			if got, failure := doc.Format(toml.WithSchema(absent)); failure != nil || string(got) != source {
				t.Errorf("Format = %q, %v, want the keys as written", got, failure)
			}

			// The last schema given is the one taken, none included.
			if got, failure := doc.Format(toml.WithSchema(schema), toml.WithSchema(absent)); failure != nil ||
				string(got) != source {
				t.Errorf("Format, none after a schema = %q, %v, want the keys as written", got, failure)
			}

			if failure := doc.Set(toml.Key("0"), 1, toml.WithSchema(absent)); failure != nil {
				t.Fatalf("Set = %v", failure)
			}

			if got, want := string(doc.Bytes()), source+"0 = 1\n"; got != want {
				t.Errorf("Set wrote %q, want %q", got, want)
			}
		})
	}
}

// TestANilOptionChangesNothing holds Format and the edits to passing over an
// Option that is nil, and to taking the others beside it.
func TestANilOptionChangesNothing(t *testing.T) {
	t.Parallel()

	const source = "a = 2\nc = 3\n"

	schema := loadSchema(t, ordering)

	doc := parse(t, []byte(source))

	if got, failure := doc.Format(nil); failure != nil || string(got) != source {
		t.Errorf("Format = %q, %v, want the document as it was", got, failure)
	}

	edits := map[string]struct {
		edit func(*toml.Document, ...toml.Option) error
		want string
	}{
		"Set": {
			func(d *toml.Document, opts ...toml.Option) error { return d.Set(toml.Key("b"), 1, opts...) },
			"b = 1\na = 2\nc = 3\n",
		},
		"SetTable": {
			func(d *toml.Document, opts ...toml.Option) error {
				return d.SetTable(toml.Key("t"), map[string]any{"x": 1}, opts...)
			},
			"a = 2\nc = 3\n\n[t]\nx = 1\n",
		},
		"Append": {
			func(d *toml.Document, opts ...toml.Option) error { return d.Append(toml.Key("b"), 1, opts...) },
			"b = [1]\na = 2\nc = 3\n",
		},
	}

	for name, tc := range edits {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := parse(t, []byte(source))

			if failure := tc.edit(doc, nil, toml.WithSchema(schema)); failure != nil {
				t.Fatalf("%s = %v", name, failure)
			}

			if got := string(doc.Bytes()); got != tc.want {
				t.Errorf("%s wrote %q, want %q", name, got, tc.want)
			}
		})
	}
}

// TestDecodeRefusesAValueItCannotFill holds Decode to an error, not a panic, for a
// value that is nil or not a pointer.
func TestDecodeRefusesAValueItCannotFill(t *testing.T) {
	t.Parallel()

	var (
		absent *struct{ A int }
		held   struct{ A int }
	)

	for name, value := range map[string]any{"nil": nil, "a nil pointer": absent, "not a pointer": held} {
		if err := toml.Decode([]byte("a = 1\n"), value); !errors.Is(err, toml.ErrDecode) {
			t.Errorf("Decode into %s = %v, want an error wrapping ErrDecode", name, err)
		}

		if err := (&toml.Document{}).Decode(value); !errors.Is(err, toml.ErrDecode) {
			t.Errorf("Document.Decode into %s = %v, want an error wrapping ErrDecode", name, err)
		}
	}
}
