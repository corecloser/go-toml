package toml_test

import (
	"errors"
	"math/big"
	"net/netip"
	"slices"
	"testing"
	"time"

	"go.farcloser.world/toml"
)

// The tests of this file hold what the documentation says of the decoder
// underneath, which an upgrade of it can change with no other test failing.

// TestALeapSecondIsRefused holds Parse and Decode to refusing a time whose second
// is 60, which TOML 1.1 allows, as invalid input.
func TestALeapSecondIsRefused(t *testing.T) {
	t.Parallel()

	for name, source := range map[string]string{
		"a time in no zone":          "at = 23:59:60\n",
		"a date and time in no zone": "at = 2016-12-31T23:59:60\n",
		"an instant":                 "at = 2016-12-31T23:59:60Z\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, err := toml.Parse([]byte(source)); !errors.Is(err, toml.ErrInvalid) {
				t.Errorf("Parse = %v, want ErrInvalid", err)
			}

			var read map[string]any
			if err := toml.Decode([]byte(source), &read); !errors.Is(err, toml.ErrInvalid) {
				t.Errorf("Decode = %v, want ErrInvalid", err)
			}
		})
	}
}

// TestAKeyWrittenTwiceInAnInlineTableIsPlacedAtItsKeyValue holds the error of a
// key an inline table has twice to the place the documentation gives it: the
// key-value that holds the table, the outermost when inline tables nest.
func TestAKeyWrittenTwiceInAnInlineTableIsPlacedAtItsKeyValue(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		source string
		line   int
		key    []string
	}{
		"nested":      {"x = 1\na = { b = 1,\n c = { d = 1,\n d = 2 } }\n", 2, []string{"a"}},
		"in an array": {"t.u = [1, [{ a = 1,\n a = 2 }]]\n", 1, []string{"t", "u"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := toml.Parse([]byte(tc.source))

			placed, ok := errors.AsType[*toml.Error](err)
			if !ok || !errors.Is(err, toml.ErrInvalid) ||
				placed.Line != tc.line || placed.Column != 1 || !slices.Equal(placed.Key, tc.key) {
				t.Errorf("Parse = %#v, want ErrInvalid at line %d, column 1, key %v", err, tc.line, tc.key)
			}
		})
	}
}

// unplaced holds the fields whose refusal of a value that is not a string, and of
// a key, the decoder underneath gives no place.
type unplaced struct {
	At    time.Time      `toml:"at"`
	Big   big.Int        `toml:"big"`
	Addr  netip.Addr     `toml:"addr"`
	Count map[int]int    `toml:"count"`
	Text  map[string]any `toml:"text"`
}

// TestAnErrorWithNoPlace holds Decode to the errors the documentation says carry
// no line: a value that is not a string, refused by a time.Time or by a field's
// UnmarshalText, and a key the key type of a map cannot read. The same field given
// a string it refuses has a place.
func TestAnErrorWithNoPlace(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		source string
		line   int
	}{
		"a number into a time":             {"\nat = 1\n", 0},
		"a number into what reads text":    {"\nbig = 1.5\n", 0},
		"a number into an address":         {"\naddr = 1\n", 0},
		"a key no integer":                 {"\ncount.x = 1\n", 0},
		"a key no integer, in a section":   {"\n[count]\nx = 1\n", 0},
		"a string that is no time, placed": {"\nat = \"x\"\n", 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := toml.Decode([]byte(tc.source), new(unplaced))

			placed, ok := errors.AsType[*toml.Error](err)
			if !ok || !errors.Is(err, toml.ErrDecode) || placed.Line != tc.line {
				t.Errorf("Decode = %#v, want ErrDecode at line %d", err, tc.line)
			}
		})
	}
}

// TestACommentBecomesTheSchemaDirective holds SchemaDirective to what its
// documentation says of a "#:schema" comment on a later line: no directive, and
// the directive once Delete has taken what was above it, or an ordered Format has
// moved the key below it to the top.
func TestACommentBecomesTheSchemaDirective(t *testing.T) {
	t.Parallel()

	doc := parse(t, []byte("a = 1\n#:schema other.json\nb = 2\n"))

	if location, ok := doc.SchemaDirective(); ok {
		t.Fatalf("SchemaDirective = %q, want none: the comment is on the second line", location)
	}

	if err := doc.Delete(toml.Key("a")); err != nil {
		t.Fatalf("Delete = %v", err)
	}

	if location, ok := doc.SchemaDirective(); !ok || location != "other.json" {
		t.Errorf("SchemaDirective after Delete = %q, %t, want other.json", location, ok)
	}

	ordered, err := parse(t, []byte("b = 1\n#:schema other.json\na = 2\n")).Format(toml.WithOrder(ascending))
	if err != nil {
		t.Fatalf("Format = %v", err)
	}

	if location, ok := parse(t, ordered).SchemaDirective(); !ok || location != "other.json" {
		t.Errorf("SchemaDirective of %q = %q, %t, want other.json", ordered, location, ok)
	}
}
