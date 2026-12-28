package toml_test

import (
	"errors"
	"strings"
	"testing"

	"go.farcloser.world/toml"
)

// deepest is how many tables and arrays a document may nest, its root not counted.
const deepest = 100

// keys returns count keys named a.
func keys(count int) []string {
	return strings.Split(strings.Repeat("a", count), "")
}

// arrays returns an array nested in count-1 others, as Go and as TOML.
func arrays(count int) (value any, text string) {
	value = []any{}

	for range count - 1 {
		value = []any{value}
	}

	return value, strings.Repeat("[", count) + strings.Repeat("]", count)
}

// nestings are the ways a document nests tables and arrays, each written to nest
// depth of them.
func nestings() map[string]func(depth int) string {
	return map[string]func(depth int) string{
		"arrays": func(depth int) string {
			_, text := arrays(depth)

			return "a = " + text + "\n"
		},
		"arrays around a value": func(depth int) string {
			return "a = " + strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth) + "\n"
		},
		"arrays on lines of their own": func(depth int) string {
			return "a = " + strings.Repeat("[\n", depth) + strings.Repeat("]\n", depth)
		},
		"inline tables": func(depth int) string {
			return "a = " + strings.Repeat("{ a = ", depth-1) + "{}" + strings.Repeat(" }", depth-1) + "\n"
		},
		"dotted keys": func(depth int) string {
			return strings.Join(keys(depth+1), ".") + " = 1\n"
		},
		"a header": func(depth int) string {
			return "[" + strings.Join(keys(depth), ".") + "]\n"
		},
		"a header and dotted keys": func(depth int) string {
			return "[" + strings.Join(keys(depth/2), ".") + "]\n" +
				strings.Join(keys(depth-depth/2+1), ".") + " = 1\n"
		},
		"an array of tables": func(depth int) string {
			return "[[" + strings.Join(keys(depth-1), ".") + "]]\n"
		},
		"an array of tables that holds arrays": func(depth int) string {
			_, text := arrays(depth - 3)

			return "[[a]]\nb = 1\n\n[[a]]\nc = { d = " + text + " }\n"
		},
		"a string that looks nested, beside": func(depth int) string {
			_, text := arrays(depth)

			return "s = \"" + strings.Repeat("[", 4*depth) + "\"\na = " + text + "\n"
		},
	}
}

// TestADocumentNestsAHundredDeep holds Parse and Decode to reading a document whose
// tables and arrays nest a hundred deep, Format to writing it, and each to refusing
// one that nests once more.
func TestADocumentNestsAHundredDeep(t *testing.T) {
	t.Parallel()

	for name, write := range nestings() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			within := []byte(write(deepest))

			doc, err := toml.Parse(within)
			if err != nil {
				t.Fatalf("Parse, nested %d deep = %v", deepest, err)
			}

			var read map[string]any
			if failure := toml.Decode(within, &read); failure != nil {
				t.Fatalf("Decode, nested %d deep = %v", deepest, failure)
			}

			formatted, err := doc.Format()
			if err != nil {
				t.Fatalf("Format, nested %d deep = %v", deepest, err)
			}

			if _, failure := toml.Parse(formatted); failure != nil {
				t.Fatalf("Parse of what Format wrote = %v", failure)
			}

			past := []byte(write(deepest + 1))

			_, err = toml.Parse(past)
			refusedAsDeep(t, "Parse", err)
			refusedAsDeep(t, "Decode", toml.Decode(past, &read))
		})
	}
}

func refusedAsDeep(t *testing.T, what string, err error) {
	t.Helper()

	if !errors.Is(err, toml.ErrInvalid) {
		t.Fatalf("%s, nested %d deep = %v, want an error wrapping ErrInvalid", what, deepest+1, err)
	}

	if !strings.Contains(err.Error(), "nested more than 100 deep") {
		t.Fatalf("%s, nested %d deep = %v, want it to say how deep a document nests", what, deepest+1, err)
	}

	if placed, ok := errors.AsType[*toml.Error](err); !ok || placed.Line != 0 || placed.Column != 0 {
		t.Fatalf("%s, nested %d deep = %#v, want an Error with no line and no column", what, deepest+1, err)
	}
}

// TestADocumentFarTooDeepIsRefusedAtOnce holds Parse to refusing a small document
// that would format to megabytes, without the work of it.
func TestADocumentFarTooDeepIsRefusedAtOnce(t *testing.T) {
	t.Parallel()

	_, text := arrays(4000)

	_, err := toml.Parse([]byte("a = " + text + "\n"))
	if !errors.Is(err, toml.ErrInvalid) {
		t.Fatalf("Parse = %v, want an error wrapping ErrInvalid", err)
	}
}

// TestAnEditNestsAHundredDeep holds each edit to writing a value that leaves the
// document nested a hundred deep, and to refusing one that would nest it once more,
// the document left as it was.
func TestAnEditNestsAHundredDeep(t *testing.T) {
	t.Parallel()

	_, held := arrays(deepest - 1)
	source := "keep = 1\nfull = [" + held + "]\n"

	edits := map[string]func(doc *toml.Document, depth int) error{
		"Set, a value that nests": func(doc *toml.Document, depth int) error {
			value, _ := arrays(depth)

			return doc.Set(toml.Key("v"), value)
		},
		"Set, a path that nests": func(doc *toml.Document, depth int) error {
			return doc.Set(toml.Key(keys(depth+1)...), 1)
		},
		"Set, a path and a value that nest": func(doc *toml.Document, depth int) error {
			value, _ := arrays(depth - 10)

			return doc.Set(toml.Key(keys(11)...), value)
		},
		"Set, a table": func(doc *toml.Document, depth int) error {
			value, _ := arrays(depth - 1)

			return doc.Set(toml.Key("v"), map[string]any{"in": value})
		},
		"Set, in place of a value": func(doc *toml.Document, depth int) error {
			value, _ := arrays(depth)

			return doc.Set(toml.Key("keep"), value)
		},
		"SetTable, a path that nests": func(doc *toml.Document, depth int) error {
			return doc.SetTable(toml.Key(keys(depth)...), map[string]any{})
		},
		"SetTable, a table that nests": func(doc *toml.Document, depth int) error {
			value, _ := arrays(depth - 1)

			return doc.SetTable(toml.Key("v"), map[string]any{"in": value})
		},
		"Append, to an array that nests": func(doc *toml.Document, depth int) error {
			value, _ := arrays(depth - deepest + 1)

			at := toml.Key("full")
			for range deepest - 2 {
				at = at.Index(0)
			}

			return doc.Append(at, value)
		},
		"Append, an array that nests": func(doc *toml.Document, depth int) error {
			value, _ := arrays(depth - 1)

			return doc.Append(toml.Key("full"), value)
		},
		"Append, to an array that is not there": func(doc *toml.Document, depth int) error {
			value, _ := arrays(depth - 1)

			return doc.Append(toml.Key("v"), value)
		},
		"Append, a table to an array that is not there": func(doc *toml.Document, depth int) error {
			value, _ := arrays(depth - 2)

			return doc.Append(toml.Key("v"), map[string]any{"in": value})
		},
	}

	for name, edit := range edits {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := parse(t, []byte(source))

			if err := edit(doc, deepest); err != nil {
				t.Fatalf("the edit, to %d deep = %v", deepest, err)
			}

			if _, err := toml.Parse(doc.Bytes()); err != nil {
				t.Fatalf("Parse of the document as edited = %v", err)
			}

			doc = parse(t, []byte(source))

			err := edit(doc, deepest+1)
			if !errors.Is(err, toml.ErrValue) {
				t.Fatalf("the edit, to %d deep = %v, want an error wrapping ErrValue", deepest+1, err)
			}

			if got := string(doc.Bytes()); got != source {
				t.Errorf("the edit refused changed the document:\n%s", got)
			}
		})
	}
}

// TestDeleteInADocumentNestedAHundredDeep holds Delete to working at the bound.
func TestDeleteInADocumentNestedAHundredDeep(t *testing.T) {
	t.Parallel()

	_, held := arrays(deepest)
	doc := parse(t, []byte("keep = 1\nfull = "+held+"\n"))

	at := toml.Key("full")
	for range deepest - 1 {
		at = at.Index(0)
	}

	if err := doc.Delete(at); err != nil {
		t.Fatalf("Delete = %v", err)
	}

	_, left := arrays(deepest - 1)
	if got, want := string(doc.Bytes()), "keep = 1\nfull = "+left+"\n"; got != want {
		t.Errorf("Delete left\n%s, want\n%s", got, want)
	}
}
