package schema_test

import (
	"slices"
	"testing"
	"time"

	"go.farcloser.world/toml"
)

// TestOrder holds Order to what it returns for a table of the document it is given:
// every key it was given, those the table's annotation orders first and as it orders
// them, any other after them as given; and the keys as given for a table no
// annotation covers or the document does not hold.
func TestOrder(t *testing.T) {
	t.Parallel()

	listed := loadSchema(t, `{
		"x-tombi-table-keys-order": {"properties": "schema"},
		"properties": {
			"name": {}, "version": {},
			"tools": {"x-tombi-table-keys-order": "ascending"},
			"include": {"items": {"x-tombi-table-keys-order": "descending"}},
			"plain": {}
		}
	}`)

	// A date is a string to a schema, in a document as Decode reads it too.
	dated := loadSchema(t, `{
		"if": {"properties": {"day": {"type": "string"}, "at": {"type": "string"}}},
		"then": {"x-tombi-table-keys-order": "ascending"},
		"else": {"x-tombi-table-keys-order": "descending"}
	}`)

	document := map[string]any{
		"name":    "n",
		"tools":   map[string]any{"b": int64(1), "a": int64(2)},
		"include": []any{map[string]any{"a": int64(1), "b": int64(2)}},
		"plain":   map[string]any{"b": int64(1), "a": int64(2)},
		"day":     toml.LocalDate{Year: 1979, Month: 5, Day: 27},
		"at":      time.Date(1979, time.May, 27, 7, 32, 0, 0, time.UTC),
	}

	cases := map[string]struct {
		order func(table, keys []string) []string
		table []string
		keys  []string
		want  []string
	}{
		"the keys an annotation orders, then the others": {
			listed.Order(document), nil,
			[]string{"extra", "version", "other", "name"},
			[]string{"name", "version", "extra", "other"},
		},
		"a table under a key": {
			listed.Order(document), []string{"tools"}, []string{"b", "c", "a"}, []string{"a", "b", "c"},
		},
		"an element of an array": {
			listed.Order(document), []string{"include", "0"}, []string{"a", "c", "b"}, []string{"c", "b", "a"},
		},
		"an element the array does not hold": {
			listed.Order(document), []string{"include", "1"}, []string{"a", "c", "b"}, []string{"a", "c", "b"},
		},
		"a table no annotation covers": {
			listed.Order(document), []string{"plain"}, []string{"b", "a"}, []string{"b", "a"},
		},
		"a table the document does not hold": {
			listed.Order(document), []string{"tools", "absent"}, []string{"b", "a"}, []string{"b", "a"},
		},
		"a table under what is no table": {
			listed.Order(document), []string{"name", "under"}, []string{"b", "a"}, []string{"b", "a"},
		},
		"no document": {
			listed.Order(nil), []string{"tools"}, []string{"b", "a"}, []string{"b", "a"},
		},
		"a date and a date-time, read as strings": {
			dated.Order(document), nil, []string{"day", "at"}, []string{"at", "day"},
		},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := test.order(test.table, slices.Clone(test.keys)); !slices.Equal(got, test.want) {
				t.Errorf("the order of %q at %q = %q, want %q", test.keys, test.table, got, test.want)
			}
		})
	}
}

// TestAnEditUnderAnOrderThatLeavesKeysOut holds an edit, under a schema whose
// annotation orders some of a table's keys only, to writing a key it orders above
// those it does not, where Format puts it.
func TestAnEditUnderAnOrderThatLeavesKeysOut(t *testing.T) {
	t.Parallel()

	loaded := loadSchema(t, `{
		"x-tombi-table-keys-order": {"properties": "schema"},
		"properties": {"name": {}, "version": {}}
	}`)

	with := toml.WithOrder(loaded.Order)
	doc := parse(t, []byte("name = \"n\"\nextra = 1\n"))

	if err := doc.Set(toml.Key("version"), "v1", with); err != nil {
		t.Fatalf("Set: %v", err)
	}

	const want = "name = \"n\"\nversion = \"v1\"\nextra = 1\n"
	if got := string(doc.Bytes()); got != want {
		t.Errorf("Set wrote %q, want %q", got, want)
	}

	if got := string(formatted(t, doc.Bytes(), with)); got != want {
		t.Errorf("Format then gives %q, want what Set wrote, %q", got, want)
	}
}
