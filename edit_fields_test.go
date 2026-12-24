package toml_test

import (
	"encoding"
	"errors"
	"reflect"
	"testing"
	"time"

	gotoml "github.com/pelletier/go-toml/v2"

	"go.farcloser.world/toml"
)

// The structs whose fields the encoder chooses in a way of its own.
type (
	// within is a struct of a type that is not exported, to embed.
	within struct{ Held any }

	// embedding and pointing embed it, which gives its fields in its place.
	embedding struct{ within }
	pointing  struct{ *within }

	// dashed has a field that the key "-" names: the tag "-" alone leaves one out.
	dashed struct {
		//revive:disable-next-line:struct-tag // the tag is the case: a name and no option.
		Held any `toml:"-,"`
	}

	// named embeds a struct under a name of its own, which makes it one field, and
	// one that is not written, its type not being exported.
	named struct {
		within `toml:"named"`

		N int
	}

	// over has a field of the name of one it embeds, and is the one written.
	over struct {
		within

		Held int
	}

	// twice embeds two structs with a field of one name, as deep: the first is the
	// one written.
	left  struct{ Held any }
	right struct{ Held any }
	twice struct {
		left
		right
	}

	// listing embeds what is no struct, under a type that is not exported: it is
	// not written.
	listed  []*int
	listing struct {
		listed

		N int
	}

	// sparse leaves out what is empty, and what is zero.
	sparse struct {
		Empty []*int `toml:",omitempty"`
		//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
		Zero [1]*int `toml:",omitzero"`
		//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
		Never never `toml:",omitzero"`
		//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
		Late late `toml:",omitzero"`
		N    int
	}

	// late says it is zero whatever it holds, by a method on its pointer.
	late struct{ At time.Time }

	// ring embeds a pointer to its own type, whose fields are its own already.
	ring struct {
		*ring

		N int
	}

	// dated leaves out a time and a struct when they are empty.
	dated struct {
		At time.Time `toml:",omitempty"`
		In within    `toml:",omitempty"`
	}

	// never says it is zero whatever it holds.
	never struct{ At time.Time }

	// kept leaves its field out when it holds nothing.
	kept struct {
		//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
		Held any `toml:",omitempty,omitzero"`
	}
)

func (never) IsZero() bool { return true }

func (*late) IsZero() bool { return true }

// set writes a value at the key v of a document that has one key, and returns what
// the document is then.
func set(t *testing.T, value any) (string, error) {
	t.Helper()

	doc := parse(t, []byte("keep = 1\n"))
	err := doc.Set(toml.Key("v"), value)

	return string(doc.Bytes()), err
}

// writes holds Set to writing a value as the text given, and to that text reading
// as what go-toml's encoder writes of the value.
func writes(t *testing.T, name string, value any, want string) {
	t.Helper()

	got, err := set(t, value)
	if err != nil || got != "keep = 1\nv = "+want+"\n" {
		t.Errorf("Set of %s wrote\n%s, %v: want v = %s", name, got, err, want)

		return
	}

	encoded, err := gotoml.Marshal(map[string]any{"keep": 1, "v": value})
	if err != nil {
		t.Fatalf("%s: the encoder: %v", name, err)
	}

	var written, encoder map[string]any

	if err = toml.Decode([]byte(got), &written); err != nil {
		t.Fatal(err)
	}

	if err = gotoml.Unmarshal(encoded, &encoder); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(written, encoder) {
		t.Errorf("Set of %s wrote %v, and the encoder writes %v", name, written, encoder)
	}
}

// refuses holds Set to refusing a value, and to leaving the document as it was.
func refuses(t *testing.T, name string, value any) {
	t.Helper()

	if got, err := set(t, value); !errors.Is(err, toml.ErrValue) || got != "keep = 1\n" {
		t.Errorf("Set of %s: %v, and the document is\n%s: want %v and the document as it was",
			name, err, got, toml.ErrValue)
	}
}

// written are structs that hold a value in a field the encoder writes, each under
// the name of where: the value has to be looked at there.
func written(held any) map[string]any {
	return map[string]any{
		"a field of a struct embedded under a type that is not exported": embedding{within{held}},
		"a field of one embedded by a pointer":                           pointing{&within{held}},
		"a field that the key - names":                                   dashed{held},
		"the first of two fields of one name, embedded as deep":          twice{left{held}, right{1}},
		"a field left out when empty or zero, that is neither":           kept{held},
	}
}

// TestSetWritesTheFieldsTheEncoderWrites holds Set to the fields of a struct that
// go-toml's encoder writes, and to no other: what is in a field it leaves out is
// not looked at, and is no reason to refuse the value.
func TestSetWritesTheFieldsTheEncoderWrites(t *testing.T) {
	t.Parallel()

	odd := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.FixedZone("odd", 5*60*60+1))

	for _, test := range []struct {
		name  string
		value any
		want  string
	}{
		{"a struct embedded under a type that is not exported", embedding{within{1}}, `{ Held = 1 }`},
		{"one embedded by a pointer", pointing{&within{1}}, `{ Held = 1 }`},
		{"one embedded by a pointer to nothing", pointing{}, `{}`},
		{"a field that the key - names", dashed{1}, `{ - = 1 }`},
		{"a struct embedded under a name, of a type that is not exported", named{within{odd}, 1}, `{ N = 1 }`},
		{"a field of the name of one embedded", over{within{odd}, 1}, `{ Held = 1 }`},
		{"two fields of one name, embedded as deep", twice{left{1}, right{odd}}, `{ Held = 1 }`},
		{"what is no struct, embedded under a type that is not exported", listing{nil, 1}, `{ N = 1 }`},
		{"fields left out when empty or zero", sparse{Never: never{odd}, Late: late{odd}, N: 1}, `{ N = 1 }`},
		{"a time and a struct left out when empty", dated{}, `{}`},
		{"a struct that embeds a pointer to its own type", ring{&ring{nil, 2}, 1}, `{ N = 1 }`},
		{"an interface that is not exported, and not embedded", struct {
			held any
			N    int
		}{odd, 1}, `{ N = 1 }`},
		{
			"fields that are not empty or zero",
			sparse{Empty: []*int{new(int)}, Zero: [1]*int{new(int)}, N: 1},
			`{ Empty = [0], Zero = [0], N = 1 }`,
		},
	} {
		writes(t, test.name, test.value, test.want)
	}

	for name, value := range written(odd) {
		refuses(t, "a time in a zone TOML cannot write, in "+name, value)
	}

	refuses(t, "a time in a zone TOML cannot write, left out when empty", dated{At: odd})
	refuses(t, "a time in a zone TOML cannot write, in a struct left out when empty", dated{In: within{odd}})
}

// holder is an interface of a type that is not exported, which sealing embeds,
// and holding is one.
type (
	holder  interface{ holds() }
	holding struct{ Held any }
	sealing struct {
		holder

		N int
	}
)

func (holding) holds() {}

// TestSetRefusesAValueThatHoldsItselfThroughAnyField holds Set to refusing a value
// that holds itself through a field the encoder writes, whichever: the encoder
// follows each without end.
func TestSetRefusesAValueThatHoldsItselfThroughAnyField(t *testing.T) {
	t.Parallel()

	embedded := &embedding{}
	embedded.Held = embedded

	pointed := &pointing{within: &within{}}
	pointed.Held = pointed

	keyed := &dashed{}
	keyed.Held = keyed

	sealed := &sealing{}
	sealed.holder = holding{sealed}

	for name, value := range map[string]any{
		"a field of a struct embedded under a type that is not exported": embedded,
		"a field of one embedded by a pointer":                           pointed,
		"a field that the key - names":                                   keyed,
		"an embedded interface of a type that is not exported":           sealed,
	} {
		refuses(t, "a value that holds itself through "+name, value)
	}
}

// TestSetCountsWhatAValueHoldsItselfThrough holds Set to the thousand levels it
// lets a value have: a pointer is one, and what an interface holds is no deeper
// than the interface.
func TestSetCountsWhatAValueHoldsItselfThrough(t *testing.T) {
	t.Parallel()

	var behind any = 1

	for range 1000 {
		inner := behind
		behind = &inner
	}

	writes(t, "a value behind a thousand pointers, each in an interface", behind, "1")
	refuses(t, "a value behind a thousand and one pointers", &behind)
}

// TestSetLooksForNilWhereTheEncoderWrites holds Set to refusing a pointer to
// nothing as an element in each field the encoder writes, and to leaving alone
// one in a field it leaves out.
func TestSetLooksForNilWhereTheEncoderWrites(t *testing.T) {
	t.Parallel()

	nothing := []*int{nil}

	for name, value := range written(nothing) {
		refuses(t, "a pointer to nothing as an element, in "+name, value)
	}

	refuses(t, "a pointer to nothing as an element, in an embedded interface of a type that is not exported",
		sealing{holding{nothing}, 1})
	refuses(t, "a pointer to nothing as an element, in a field left out when empty", sparse{Empty: nothing, N: 1})

	for _, test := range []struct {
		name  string
		value any
		want  string
	}{
		{"a struct embedded under a name, of a type that is not exported", named{within{nothing}, 1}, `{ N = 1 }`},
		{"a field of the name of one embedded", over{within{nothing}, 1}, `{ Held = 1 }`},
		{"two fields of one name, embedded as deep", twice{left{1}, right{nothing}}, `{ Held = 1 }`},
		{"what is no struct, embedded under a type that is not exported", listing{nothing, 1}, `{ N = 1 }`},
		{"an array of pointers to nothing, left out when zero", sparse{N: 1}, `{ N = 1 }`},
		{"a field that is a nil interface", struct {
			A any
			B int
		}{B: 1}, `{ B = 1 }`},
		{"a field that is a nil interface, behind a pointer", &struct {
			A any
			B int
		}{B: 1}, `{ B = 1 }`},
		{"an embedded interface that is nil", sealing{N: 1}, `{ N = 1 }`},
		{"a field that is a nil interface, embedded", embedding{}, `{}`},
	} {
		writes(t, test.name, test.value, test.want)
	}
}

// pointed writes itself as text by a method on its pointer, and tabled is a
// table that is a holder.
type (
	pointed struct{ N int }
	tabled  map[string]int
	// plain has a field of each kind that is empty in a way of its own, and a time:
	// empty, it is all the zero of its type.
	plain struct {
		At time.Time
		I  int
		U  uint
		F  float64
		B  bool
		S  string
		L  []int
		P  *int
	}
	// spare leaves a plain out when it is empty.
	spare struct {
		In plain `toml:",omitempty"`
		N  int
	}
	// asking has a field left out when zero, of a type that answers whether it is.
	asking struct {
		//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
		Never never `toml:",omitzero"`
	}
)

//revive:disable-next-line:marshal-receiver // the receiver is the case.
func (*pointed) MarshalText() ([]byte, error) { return []byte("text"), nil }

// pointedText is a string that a pointer to it writes as text.
type pointedText string

//revive:disable-next-line:marshal-receiver // the receiver is the case.
func (p *pointedText) MarshalText() ([]byte, error) { return []byte(*p), nil }

func (tabled) holds() {}

func (texted) holds() {}

// marshals is an interface of a type that is not exported, which writes itself as
// text. twofold embeds it beside a type that does too, and so has the method of
// neither: it is a table.
type (
	marshals interface{ MarshalText() ([]byte, error) }
	twofold  struct {
		marshals
		texted
	}
)

// TestSetRefusesWhatAnEmbeddedInterfaceSeals holds Set to refusing what go-toml's
// encoder panics on: an embedded interface of a type that is not exported holds
// what no caller may read, and the encoder asks to read a time, a table, and what
// writes itself as text. It asks of the type it is handed at each step, before it
// follows a pointer or an interface to a string it would not ask. What it writes
// without asking is written.
func TestSetRefusesWhatAnEmbeddedInterfaceSeals(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	text := texted("t")

	for name, value := range map[string]any{
		"a time":                               sealing{holding{at}, 1},
		"a pointer to a time":                  sealing{holding{&at}, 1},
		"a table":                              sealing{holding{map[string]int{"a": 1}}, 1},
		"a table that is the interface":        sealing{tabled{"a": 1}, 1},
		"what writes itself as text":           sealing{holding{stamped{at}}, 1},
		"what a pointer to it writes as text":  sealing{holding{[]pointed{{1}}}, 1},
		"a local date":                         sealing{holding{toml.LocalDate{Year: 2026, Month: 6, Day: 1}}, 1},
		"a string that a pointer to it writes": sealing{holding{pointedText("t")}, 1},
		"a field that says whether it is zero": sealing{holding{asking{}}, 1},
		// A string whose type writes itself as text is written without asking: what
		// leads to it is asked.
		"a pointer to a string that writes itself":         sealing{holding{&text}, 1},
		"a pointer to such a string, as the interface":     sealing{&text, 1},
		"an array of pointers to such strings":             sealing{holding{[]*texted{&text}}, 1},
		"such a string in a field of an interface of text": sealing{holding{struct{ Held encoding.TextMarshaler }{text}}, 1},
		"an array of interfaces of text":                   sealing{holding{[]encoding.TextMarshaler{text}}, 1},
		"such a string in an interface of text, embedded":  twofold{text, text},
		// A struct that is not empty is written, and its time with it.
		"a time beside an integer":          sealing{holding{spare{In: plain{I: 1}}}, 1},
		"a time beside an unsigned integer": sealing{holding{spare{In: plain{U: 1}}}, 1},
		"a time beside a float":             sealing{holding{spare{In: plain{F: 1}}}, 1},
		"a time beside a boolean":           sealing{holding{spare{In: plain{B: true}}}, 1},
		"a time beside a string":            sealing{holding{spare{In: plain{S: "s"}}}, 1},
		"a time beside an array":            sealing{holding{spare{In: plain{L: []int{1}}}}, 1},
		"a time beside a pointer":           sealing{holding{spare{In: plain{P: new(int)}}}, 1},
	} {
		refuses(t, name+", in an embedded interface of a type that is not exported", value)
	}

	for _, test := range []struct {
		name  string
		value any
		want  string
	}{
		{"an integer", sealing{holding{3}, 1}, `{ holder = { Held = 3 }, N = 1 }`},
		{"an array", sealing{holding{[]any{"a", 1.5}}, 1}, `{ holder = { Held = ["a", 1.5] }, N = 1 }`},
		{"a string whose type writes itself as text", sealing{holding{texted("t")}, 1}, `{ holder = { Held = "t" }, N = 1 }`},
		{"such a string, as the interface", sealing{texted("t"), 1}, `{ holder = "t", N = 1 }`},
		{"an array of such strings", sealing{holding{[]texted{"t"}}, 1}, `{ holder = { Held = ["t"] }, N = 1 }`},
		{"a struct in a struct", sealing{holding{person{Age: 3}}, 1}, `{ holder = { Held = { Age = 3 } }, N = 1 }`},
		{"a table with no member", sealing{holding{map[string]int{}}, 1}, `{ holder = { Held = {} }, N = 1 }`},
		{"a time in a struct left out as empty", sealing{holding{spare{N: 2}}, 1}, `{ holder = { Held = { N = 2 } }, N = 1 }`},
	} {
		writes(t, test.name+", in an embedded interface of a type that is not exported", test.value, test.want)
	}
}
