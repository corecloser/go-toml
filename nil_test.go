package toml_test

import (
	"errors"
	"testing"

	"go.farcloser.world/toml"
)

// bThenA orders the root's keys b, then a, any other after them as written.
func bThenA(map[string]any) func(table, keys []string) []string {
	return func(table, keys []string) []string {
		if len(table) > 0 {
			return keys
		}

		return first(keys, "b", "a")
	}
}

// TestTheZeroDocumentIsTheEmptyDocument holds every method of a Document that was
// never parsed to what it does on the document Parse makes of no input.
func TestTheZeroDocumentIsTheEmptyDocument(t *testing.T) {
	t.Parallel()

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

			for _, opts := range [][]toml.Option{nil, {toml.WithOrder(bThenA)}} {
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

// TestNoOrderOrdersNothing holds a nil order to ordering nothing wherever an option
// takes one.
func TestNoOrderOrdersNothing(t *testing.T) {
	t.Parallel()

	const source = "a = \"written first\"\nb = 1\n"

	// The order is one that does something: none must not.
	if got, failure := parse(t, []byte(source)).Format(toml.WithOrder(bThenA)); failure != nil ||
		string(got) != "b = 1\na = \"written first\"\n" {
		t.Fatalf("Format with the order = %q, %v, want b before a", got, failure)
	}

	doc := parse(t, []byte(source))

	if got, failure := doc.Format(toml.WithOrder(nil)); failure != nil || string(got) != source {
		t.Errorf("Format = %q, %v, want the keys as written", got, failure)
	}

	// The last order given is the one taken, none included.
	if got, failure := doc.Format(toml.WithOrder(bThenA), toml.WithOrder(nil)); failure != nil ||
		string(got) != source {
		t.Errorf("Format, none after an order = %q, %v, want the keys as written", got, failure)
	}

	if failure := doc.Set(toml.Key("0"), 1, toml.WithOrder(nil)); failure != nil {
		t.Fatalf("Set = %v", failure)
	}

	if got, want := string(doc.Bytes()), source+"0 = 1\n"; got != want {
		t.Errorf("Set wrote %q, want %q", got, want)
	}
}

// TestANilOptionChangesNothing holds Format and the edits to passing over an
// Option that is nil, and to taking the others beside it.
func TestANilOptionChangesNothing(t *testing.T) {
	t.Parallel()

	const source = "a = 2\nc = 3\n"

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

			if failure := tc.edit(doc, nil, toml.WithOrder(bThenA)); failure != nil {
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
