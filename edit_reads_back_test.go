package toml_test

// The contract, from the package comment and ErrValue's: an edit that writes a
// value refuses, with ErrValue, a struct whose fields Decode does not read from the
// keys the edit writes them under, and leaves the document as it was. It goes by the
// struct's type, whatever the value holds, wherever the struct is in what is
// written, and not where nothing of it is written. Every other struct an edit
// writes, Decode reads back into itself.

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	gotoml "github.com/pelletier/go-toml/v2"

	"go.farcloser.world/toml"
)

type (
	// uneven has one key from two embedded structs, the first deeper than the
	// second: Decode reads the first, and the encoder writes the less deep.
	lowest struct{ Held int }
	lower  struct{ lowest }
	upper  struct{ Held int }
	uneven struct {
		lower
		upper
	}

	// evened is uneven with the less deep first, which both take.
	evened struct {
		upper
		lower
	}

	// Text is embedded by texting and, by a pointer, by textPointing: an embedded
	// field that is no struct, of a type that is exported, is written under the
	// name of its type and read from no key.
	Text         string
	texting      struct{ Text }
	textPointing struct{ *Text }

	// saying and sealing embed an interface, which is written whatever its type.
	saying struct {
		fmt.Stringer

		N int
	}
	holder  interface{ holds() }
	holding struct{ Held int64 }
	sealing struct {
		holder

		N int
	}

	// named and namedPointing embed a struct under a name of its own, which makes
	// it one field: Decode reads it, and the encoder leaves it out, its type not
	// being exported.
	named struct {
		within `toml:"named"`

		N int
	}
	namedPointing struct {
		*within `toml:"named"`

		N int
	}
)

func (Text) String() string { return "text" }

func (holding) holds() {}

// edited is a document after an edit that writes value, by each edit that does, and
// the error of each.
func edited(t *testing.T, value any, table bool) map[string]error {
	t.Helper()

	const before = "keep = 1\nlist = []\n"

	edits := map[string]func(*toml.Document) error{
		"Set":    func(doc *toml.Document) error { return doc.Set(toml.Key("v"), value) },
		"Append": func(doc *toml.Document) error { return doc.Append(toml.Key("list"), value) },
	}

	if table {
		edits["SetTable"] = func(doc *toml.Document) error { return doc.SetTable(toml.Key("v"), value) }
	}

	failed := map[string]error{}

	for name, edit := range edits {
		doc := parse(t, []byte(before))

		failed[name] = edit(doc)
		if after := string(doc.Bytes()); failed[name] != nil && after != before {
			t.Errorf("%s failed with %v, and the document is\n%s", name, failed[name], after)
		}
	}

	return failed
}

// inside is a struct that holds a value in a field.
type inside[T any] struct{ In T }

// placed is a value in each place of what an edit writes, under the name of where.
// A field left out when empty is one: what makes a struct empty is the fields the
// encoder writes, and the struct may hold more.
func placed[T any](value T) map[string]any {
	return map[string]any{
		"":                             value,
		", behind a pointer":           &value,
		", an element":                 []T{value},
		", a member":                   map[string]T{"m": value},
		", in a field":                 struct{ In T }{value},
		", in a field of an interface": struct{ In any }{value},
		", in a field left out when empty": struct {
			In T `toml:",omitempty"`
		}{value},
		", in a field of a struct left out when empty": struct {
			In inside[T] `toml:",omitempty"`
		}{inside[T]{value}},
	}
}

// refusedByEveryEdit holds each edit that writes a value to refusing a struct, in
// each place.
func refusedByEveryEdit[T any](t *testing.T, name string, value T) {
	t.Helper()

	for where, holds := range placed(value) {
		for edit, err := range edited(t, holds, where == "") {
			if !errors.Is(err, toml.ErrValue) {
				t.Errorf("%s of %s%s: %v, want %v", edit, name, where, err, toml.ErrValue)
			}
		}
	}
}

// TestTheEditsRefuseAStructDecodeReadsOtherwise holds the edits to refusing a
// struct of each shape that Decode reads from other keys than go-toml's encoder
// writes, and Decode to reading it otherwise: what the encoder writes of each value
// here is refused by Decode, or read as another value.
func TestTheEditsRefuseAStructDecodeReadsOtherwise(t *testing.T) {
	t.Parallel()

	text := Text("a")

	parts(t, "one key of two embedded structs, the deeper first", uneven{lower{lowest{1}}, upper{2}})
	parts(t, "an embedded field that is no struct", texting{"a"})
	parts(t, "an embedded pointer to what is no struct", textPointing{&text})
	parts(t, "an embedded interface", saying{text, 1})
	parts(t, "an embedded interface of a type that is not exported", sealing{holding{1}, 1})
	parts(t, "a struct embedded under a name, of a type that is not exported", named{within{int64(1)}, 1})
	parts(t, "a pointer to a struct embedded under a name, of a type that is not exported",
		namedPointing{&within{int64(1)}, 1})

	// By its type: a value that the encoder and Decode happen to agree on is
	// refused as any other.
	refusedByEveryEdit(t, "one key of two embedded structs, the deeper first, both zero", uneven{})
	refusedByEveryEdit(t, "an embedded interface that is nil", sealing{N: 1})
	refusedByEveryEdit(t, "an embedded pointer to nothing that is no struct", textPointing{})
	refusedByEveryEdit(t, "a struct embedded under a name, that is zero", named{N: 1})

	// What the encoder takes for empty is not: the field it does not look at holds
	// a value, which went with the struct.
	refusedByEveryEdit(t, "a struct embedded under a name, beside nothing", named{within: within{int64(1)}})
}

// TestTheRefusalNamesTheStructAndTheKey holds the error of a struct refused to
// naming its type, the key the two part on, the first when there are several, and
// how.
func TestTheRefusalNamesTheStructAndTheKey(t *testing.T) {
	t.Parallel()

	for want, value := range map[string]any{
		`the key "Held" of toml_test.uneven is written from one field and read into another`:   uneven{},
		`the key "Text" of toml_test.texting is written from a field that is read from no key`: texting{},
		`the key "named" of toml_test.named is read into a field that is not written`:          named{},
		`the key "a" of struct { toml_test.within "toml:\"b\""; toml_test.left "toml:\"a\"" } is read into`: struct {
			within `toml:"b"`
			left   `toml:"a"`
		}{},
	} {
		doc := parse(t, nil)

		err := doc.Set(toml.Key("v"), value)
		if err == nil || !errors.Is(err, toml.ErrValue) || !strings.Contains(err.Error(), want) {
			t.Errorf("Set of %T: %v, want %v and %s", value, err, toml.ErrValue, want)
		}
	}
}

// parts holds Decode to not reading a value back from what go-toml's encoder writes
// of it, and every edit to refusing it.
func parts[T any](t *testing.T, name string, value T) {
	t.Helper()

	encoded, err := gotoml.Marshal(map[string]T{"v": value})
	if err != nil {
		t.Fatalf("%s: the encoder: %v", name, err)
	}

	var read map[string]T

	if err = toml.Decode(encoded, &read); err == nil && reflect.DeepEqual(read["v"], value) {
		t.Errorf("%s: Decode reads back what the encoder writes of it\n%s", name, encoded)
	}

	refusedByEveryEdit(t, name, value)
}

// readsBack holds each edit to writing a struct, in each place, and Decode to
// reading what Set wrote back into the value it was.
func readsBack[T any](t *testing.T, name string, value T) {
	t.Helper()

	var into T

	readsBackInto(t, name, value, into)
}

// readsBackInto is readsBack, Decode reading into a value that is not the zero of
// its type.
func readsBackInto[T any](t *testing.T, name string, value, into T) {
	t.Helper()

	for where, holds := range placed(value) {
		for edit, err := range edited(t, holds, where == "") {
			if err != nil {
				t.Errorf("%s of %s%s: %v", edit, name, where, err)
			}
		}
	}

	doc := parse(t, nil)
	if err := doc.Set(toml.Key("v"), value); err != nil {
		t.Fatalf("Set of %s: %v", name, err)
	}

	read := struct {
		V T `toml:"v"`
	}{into}

	if err := toml.Decode(doc.Bytes(), &read); err != nil || !reflect.DeepEqual(read.V, value) {
		t.Errorf("Set of %s wrote\n%sand Decode reads %+v, %v: want %+v", name, doc.Bytes(), read.V, err, value)
	}
}

// TestDecodeReadsBackTheStructAnEditWrites holds the structs whose fields the
// encoder chooses in a way of its own, and that the edits take, to reading back.
func TestDecodeReadsBackTheStructAnEditWrites(t *testing.T) {
	t.Parallel()

	readsBack(t, "one key of two embedded structs, the less deep first", evened{upper{1}, lower{}})
	readsBack(t, "a struct embedded under a type that is not exported", embedding{within{int64(1)}})
	// Decode makes no struct of a type that is not exported for an embedded pointer
	// to nothing, which reflection does not let it set: it reads into one that is
	// there.
	readsBackInto(t, "one embedded by a pointer", pointing{&within{int64(1)}}, pointing{&within{}})
	readsBack(t, "a field that the key - names", dashed{int64(1)})
	readsBack(t, "a field of the name of one embedded", over{Held: 1})
	readsBack(t, "two fields of one name, embedded as deep", twice{left: left{int64(1)}})
	readsBack(t, "what is no struct, embedded under a type that is not exported", listing{N: 1})
	readsBack(t, "a struct that embeds a pointer to its own type", ring{N: 1})
}

// TestTheEditsWriteWhereNothingOfSuchAStructIsWritten holds the edits to refusing
// a struct that Decode reads otherwise only where something of it is written.
func TestTheEditsWriteWhereNothingOfSuchAStructIsWritten(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		value any
		want  string
	}{
		{"a pointer to nothing", struct {
			In *named
			N  int
		}{N: 1}, `{ N = 1 }`},
		{"an array of none", []named{}, `[]`},
		{"a table of none", map[string]named{}, `{}`},
		{"a field left out when zero, that is", struct {
			//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
			In named `toml:",omitzero"`
			N  int
		}{N: 1}, `{ N = 1 }`},
		{"a field that is not exported", struct {
			in named
			N  int
		}{named{within{1}, 1}, 1}, `{ N = 1 }`},
		{"a field tagged -", struct {
			In named `toml:"-"`
			N  int
		}{named{within{1}, 1}, 1}, `{ N = 1 }`},
	} {
		writes(t, test.name+" of a struct Decode reads otherwise", test.value, test.want)
	}
}
