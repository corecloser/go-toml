package toml_test

// How a struct maps to a table, as the package comment says it, each sentence in
// the directions it holds in: Decode, and the edits that write a value.

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"go.farcloser.world/toml"
)

type (
	// mapped has a field of each kind the mapping names, and embeds a struct.
	mapped struct {
		mappedWithin

		Tagged int `toml:"tagged"`
		Plain  int
		Out    int `toml:"-"`
		hidden int
	}

	mappedWithin struct{ Deep int }

	// mappedOver has a field of the key of one it embeds.
	mappedOver struct {
		mappedWithin

		Deep int
	}

	// mappedTwice embeds two structs with a field of one key, as deep.
	mappedLeft  struct{ Deep int }
	mappedRight struct{ Deep int }
	mappedTwice struct {
		mappedLeft
		mappedRight
	}

	// mappedUnset holds nothing in the fields that can.
	mappedUnset struct {
		Pointer   *int
		Interface any
		Map       map[string]int
		Slice     []int
	}

	// mappedSparse leaves out what is empty, and what is zero.
	mappedSparse struct {
		Empty int `toml:",omitempty"`
		//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
		Zero int `toml:",omitzero"`
		N    int
	}

	// mappedOptions asks go-toml's encoder for a comment, several lines and an
	// inline table.
	mappedOptions struct {
		//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
		Comment int `toml:"comment,commented"`
		//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
		Lines string `toml:"lines,multiline"`
		//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
		Inline mappedWithin `toml:"inline,inline"`
	}
)

// unknown holds Decode to refusing source into value for a key no field takes.
func unknown(t *testing.T, source string, value any) {
	t.Helper()

	refusal, ok := errors.AsType[*toml.Error](toml.Decode([]byte(source), value))
	if !ok || !errors.Is(refusal, toml.ErrDecode) || !strings.HasPrefix(refusal.Msg, "unknown key") {
		t.Errorf("Decode(%q) = %v, want an unknown key", source, refusal)
	}
}

// reads holds Decode to reading source as want, a struct.
func reads[T any](t *testing.T, source string, want T) {
	t.Helper()

	var got T
	if err := toml.Decode([]byte(source), &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Decode(%q) = %+v, %v: want %+v", source, got, err, want)
	}
}

// sets holds Set to writing value, at the key v, as the text given.
func sets(t *testing.T, value any, want string) {
	t.Helper()

	if got, err := set(t, value); err != nil || got != "keep = 1\nv = "+want+"\n" {
		t.Errorf("Set(%+v) wrote\n%s, %v: want v = %s", value, got, err, want)
	}
}

// TestAFieldsKeyIsItsTagsNameOrItsOwn: and a field tagged "-" has no key, nor has
// one that is not exported; an embedded struct gives its fields in its place.
func TestAFieldsKeyIsItsTagsNameOrItsOwn(t *testing.T) {
	t.Parallel()

	sets(t, mapped{mappedWithin{5}, 1, 2, 3, 4}, `{ Deep = 5, tagged = 1, Plain = 2 }`)
	reads(t, "tagged = 1\nPlain = 2\nDeep = 5\n", mapped{Tagged: 1, Plain: 2, mappedWithin: mappedWithin{5}})

	for _, source := range []string{"Out = 3\n", "\"-\" = 3\n", "hidden = 4\n", "mappedWithin = { Deep = 5 }\n"} {
		unknown(t, source, &mapped{})
	}

	if (mapped{hidden: 4}).hidden != 4 {
		t.Fatal("a field that is not exported holds what it is given")
	}
}

// TestOfTwoFieldsOfOneKeyTheStructsOwnIsTheField: before one it embeds, and of two
// embedded as deep, the first.
func TestOfTwoFieldsOfOneKeyTheStructsOwnIsTheField(t *testing.T) {
	t.Parallel()

	sets(t, mappedOver{mappedWithin{1}, 2}, `{ Deep = 2 }`)
	reads(t, "Deep = 2\n", mappedOver{Deep: 2})

	sets(t, mappedTwice{mappedLeft{1}, mappedRight{2}}, `{ Deep = 1 }`)
	reads(t, "Deep = 1\n", mappedTwice{mappedLeft: mappedLeft{1}})
}

// TestAnEditLeavesOutAFieldThatHoldsNothing: a nil pointer, interface or map, and a
// field its tag leaves out when empty or zero. A nil slice is an empty array.
func TestAnEditLeavesOutAFieldThatHoldsNothing(t *testing.T) {
	t.Parallel()

	sets(t, mappedUnset{}, `{ Slice = [] }`)
	sets(t, mappedSparse{}, `{ N = 0 }`)
	sets(t, mappedSparse{1, 2, 3}, `{ Empty = 1, Zero = 2, N = 3 }`)
}

// TestAnEditReadsNoOtherOptionOfATag: what go-toml's encoder writes as a comment,
// over several lines or inline is a key and a value like any other, to each edit
// that writes a value.
func TestAnEditReadsNoOtherOptionOfATag(t *testing.T) {
	t.Parallel()

	value := mappedOptions{1, "a\nb", mappedWithin{2}}

	sets(t, value, `{ comment = 1, lines = "a\nb", inline = { Deep = 2 } }`)

	section := "comment = 1\nlines = \"a\\nb\"\ninline = { Deep = 2 }\n"

	doc := parse(t, []byte("keep = 1\n"))
	if err := doc.SetTable(toml.Key("v"), value); err != nil || string(doc.Bytes()) != "keep = 1\n\n[v]\n"+section {
		t.Errorf("SetTable wrote\n%s, %v", doc.Bytes(), err)
	}

	doc = parse(t, []byte("keep = 1\n"))
	if err := doc.Append(toml.Key("v"), value); err != nil || string(doc.Bytes()) != "keep = 1\n\n[[v]]\n"+section {
		t.Errorf("Append wrote\n%s, %v", doc.Bytes(), err)
	}
}
