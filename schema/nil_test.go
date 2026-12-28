package schema_test

import (
	"errors"
	"slices"
	"testing"

	"go.farcloser.world/toml"
	"go.farcloser.world/toml/schema"
)

// ordering is a schema that orders the root's keys b, then a, and wants a an
// integer.
const ordering = `{
	"type": "object",
	"x-tombi-table-keys-order": "schema",
	"properties": {"b": {}, "a": {"type": "integer"}}
}`

// TestTheZeroDocumentIsTheEmptyDocument holds a Document that was never parsed to
// what a schema makes of the document Parse makes of no input.
func TestTheZeroDocumentIsTheEmptyDocument(t *testing.T) {
	t.Parallel()

	loaded := loadSchema(t, ordering)

	wanting := loadSchema(t, `{"type": "object", "required": ["a"]}`)

	documents := map[string]func() *toml.Document{
		"zero":   func() *toml.Document { return &toml.Document{} },
		"parsed": func() *toml.Document { return parse(t, nil) },
	}

	for name, fresh := range documents {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := fresh()

			if failure := loaded.Validate(doc); failure != nil {
				t.Errorf("Validate = %v", failure)
			}

			if failure := wanting.Validate(doc); !errors.Is(failure, schema.ErrViolation) {
				t.Errorf("Validate against a schema that wants a key = %v, want a violation", failure)
			}

			if got, failure := doc.Format(toml.WithOrder(loaded.Order)); failure != nil || len(got) != 0 {
				t.Errorf("Format = %q, %v, want nothing", got, failure)
			}
		})
	}
}

// TestNoSchemaOrdersNothingAndValidatesNothing holds a nil schema and a zero one to
// ordering nothing, asked directly and through Format and an edit, and Validate to
// refusing them: a document nothing checked is not one found valid.
func TestNoSchemaOrdersNothingAndValidatesNothing(t *testing.T) {
	t.Parallel()

	const source = "a = \"not an integer\"\nb = 1\n"

	loaded := loadSchema(t, ordering)

	// The schema is one that does something: none must not.
	if failure := loaded.Validate(parse(t, []byte(source))); !errors.Is(failure, schema.ErrViolation) {
		t.Fatalf("Validate against the schema = %v, want a violation", failure)
	}

	if got, failure := parse(t, []byte(source)).Format(toml.WithOrder(loaded.Order)); failure != nil ||
		string(got) != "b = 1\na = \"not an integer\"\n" {
		t.Fatalf("Format with the schema = %q, %v, want b before a", got, failure)
	}

	none := map[string]*schema.Schema{"nil": nil, "zero": {}}

	for name, absent := range none {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := parse(t, []byte(source))

			for held, checked := range map[string]*toml.Document{"the document": doc, "the zero Document": {}} {
				failure := absent.Validate(checked)
				if !errors.Is(failure, schema.ErrInvalid) || errors.Is(failure, schema.ErrViolation) {
					t.Errorf("Validate of %s = %v, want an error wrapping ErrInvalid and no violation", held, failure)
				}
			}

			written := []string{"a", "b"}

			for held, document := range map[string]map[string]any{
				"the document": {"a": "not an integer", "b": int64(1)},
				"no document":  nil,
			} {
				order := absent.Order(document)
				if order == nil {
					t.Fatalf("Order of %s = nil, want a function", held)
				}

				if got := order(nil, slices.Clone(written)); !slices.Equal(got, written) {
					t.Errorf("the order of %s gives %q, want the keys as given, %q", held, got, written)
				}
			}

			if got, failure := doc.Format(toml.WithOrder(absent.Order)); failure != nil || string(got) != source {
				t.Errorf("Format = %q, %v, want the keys as written", got, failure)
			}

			// The last order given is the one taken, that of no schema included.
			got, failure := doc.Format(toml.WithOrder(loaded.Order), toml.WithOrder(absent.Order))
			if failure != nil || string(got) != source {
				t.Errorf("Format, none after a schema = %q, %v, want the keys as written", got, failure)
			}

			if failure := doc.Set(toml.Key("0"), 1, toml.WithOrder(absent.Order)); failure != nil {
				t.Fatalf("Set = %v", failure)
			}

			if got, want := string(doc.Bytes()), source+"0 = 1\n"; got != want {
				t.Errorf("Set wrote %q, want %q", got, want)
			}
		})
	}
}
