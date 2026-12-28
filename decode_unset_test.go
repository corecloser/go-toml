package toml_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"go.farcloser.world/toml"
)

type unsetInner struct{ A int }

// unsetNamed embeds, under a name, a pointer that reflection does not set.
type unsetNamed struct {
	*unsetInner `toml:"named"`

	N int
}

type unsetByValue struct {
	unsetInner `toml:"named"`
}

type unsetBare struct {
	*unsetInner
}

type unsetThrough struct {
	*unsetNamed
}

type unsetHolder struct {
	Items   []unsetNamed
	Pair    [2]unsetNamed
	Members map[string]unsetNamed
	Pointed map[string]*unsetNamed
	Any     map[string]any
	One     *unsetNamed
}

// unsetText reads a text of its own.
type unsetText struct{ S string }

func (u *unsetText) UnmarshalText(text []byte) error {
	u.S = string(text)

	return nil
}

type unsetTextByValue struct {
	unsetText `toml:"named"`
}

type unsetTextByPointer struct {
	*unsetText `toml:"named"`
}

type unsetTime = time.Time

type unsetTimed struct {
	unsetTime `toml:"named"`
}

type unsetDate = toml.LocalDate

type unsetDated struct {
	unsetDate `toml:"named"`
}

// What reflection says of a field that is not exported: that it is not set, and
// that what it holds is not given.
const (
	untabledRefusal = "TOML does not fit the value: line 1, column 1, key named: a table does not fit a date or a time"
	unsetRefusal    = "TOML does not fit the value: reflect: reflect.Value.Set using value obtained using unexported field"
	ungivenRefusal  = "TOML does not fit the value: " +
		"reflect.Value.Interface: cannot return value obtained from unexported field or method"
)

func TestDecodeRefusesAKeyOfAFieldItCannotSet(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		input string
		into  any
		want  string
	}{
		"an inline table":    {"named = { A = 8 }", &unsetNamed{}, unsetRefusal},
		"a table":            {"[named]\nA = 8", &unsetNamed{}, unsetRefusal},
		"a table of nothing": {"[named]", &unsetNamed{}, unsetRefusal},
		"a dotted key":       {"named.A = 8", &unsetNamed{}, unsetRefusal},
		"what is no table":   {"named = 7", &unsetNamed{}, unsetRefusal},
		"an inline table, the pointer set": {
			"named = { A = 8 }", &unsetNamed{unsetInner: &unsetInner{}}, unsetRefusal,
		},
		"one of nothing, the pointer set": {"named = {}", &unsetNamed{unsetInner: &unsetInner{}}, unsetRefusal},
		"a dotted key, the pointer set":   {"named.A = 8", &unsetNamed{unsetInner: &unsetInner{}}, unsetRefusal},
		"through an embedded struct": {
			"[named]\nA = 8", &unsetThrough{unsetNamed: &unsetNamed{}}, unsetRefusal,
		},
		"in a table read as an element": {"[Items.named]\nA = 8", &unsetHolder{}, unsetRefusal},
		"in a table of an array":        {"[[Items]]\n[Items.named]\nA = 8", &unsetHolder{}, unsetRefusal},
		"in an element":                 {"Items = [{ named = { A = 8 } }]", &unsetHolder{}, unsetRefusal},
		"in an element of a Go array":   {"Pair = [{ named = { A = 8 } }]", &unsetHolder{}, unsetRefusal},
		"in a member":                   {"[Members.k.named]\nA = 8", &unsetHolder{}, unsetRefusal},
		"in a member behind a pointer":  {"[Pointed.k.named]\nA = 8", &unsetHolder{}, unsetRefusal},
		"in a member the map holds": {
			"[Pointed.k.named]\nA = 8", &unsetHolder{Pointed: map[string]*unsetNamed{"k": {}}}, unsetRefusal,
		},
		"in what a member of any type holds": {
			"[Any.k.named]\nA = 8", &unsetHolder{Any: map[string]any{"k": &unsetNamed{}}}, unsetRefusal,
		},
		"behind a pointer": {"[One.named]\nA = 8", &unsetHolder{}, unsetRefusal},

		"a string, into what reads a text":   {`named = "x"`, &unsetTextByValue{}, ungivenRefusal},
		"an integer, into what reads a text": {"named = 7", &unsetTextByValue{}, ungivenRefusal},
		"a float, into what reads a text":    {"named = 1.5", &unsetTextByValue{}, ungivenRefusal},
		"a boolean, into what reads a text":  {"named = true", &unsetTextByValue{}, ungivenRefusal},
		"a string, into what reads a text behind a pointer that is set": {
			`named = "x"`, &unsetTextByPointer{unsetText: &unsetText{}}, ungivenRefusal,
		},
		"a date-time, into a time": {"named = 1979-05-27T07:32:00Z", &unsetTimed{}, ungivenRefusal},
		"a date, into a time":      {"named = 1979-05-27", &unsetTimed{}, ungivenRefusal},
		"a string, into a time":    {`named = "x"`, &unsetTimed{}, ungivenRefusal},
		"an integer, into a time":  {"named = 7", &unsetTimed{}, ungivenRefusal},
		"a date, into a date":      {"named = 1979-05-27", &unsetDated{}, ungivenRefusal},
		"a string, into a date":    {`named = "x"`, &unsetDated{}, ungivenRefusal},
		"a table, into a time":     {"[named]\n", &unsetTimed{}, untabledRefusal},
		"a table, into a date":     {"[named]\nMonth = 13\n", &unsetDated{}, untabledRefusal},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := toml.Decode([]byte(tc.input), tc.into)
			if !errors.Is(err, toml.ErrDecode) || err.Error() != tc.want {
				t.Fatalf("Decode(%q) = %v, want %q wrapping ErrDecode", tc.input, err, tc.want)
			}

			// A decoder the refusal stopped is not the one the next Decode reads with.
			var after unsetNamed
			if err := toml.Decode([]byte("N = 1"), &after); err != nil || after.N != 1 {
				t.Fatalf("Decode after the refusal = %+v, %v", after, err)
			}
		})
	}
}

func TestDecodeReadsTheEmbeddedStructItCanSet(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		input      string
		into, want any
	}{
		"by value, an inline table": {"named = { A = 8 }", &unsetByValue{}, &unsetByValue{unsetInner{A: 8}}},
		"by value, a table":         {"[named]\nA = 8", &unsetByValue{}, &unsetByValue{unsetInner{A: 8}}},
		"by value, a dotted key":    {"named.A = 8", &unsetByValue{}, &unsetByValue{unsetInner{A: 8}}},
		"by a pointer that is set, a table": {
			"N = 1\n[named]\nA = 8",
			&unsetNamed{unsetInner: &unsetInner{}},
			&unsetNamed{unsetInner: &unsetInner{A: 8}, N: 1},
		},
		"by a pointer that is set, a table of nothing": {
			"[named]", &unsetNamed{unsetInner: &unsetInner{A: 3}}, &unsetNamed{unsetInner: &unsetInner{A: 3}},
		},
		"by a nil pointer, no key of it": {"N = 1", &unsetNamed{}, &unsetNamed{N: 1}},
		"what reads a text, a table": {
			"[named]\nS = \"x\"", &unsetTextByValue{}, &unsetTextByValue{unsetText{S: "x"}},
		},
		"what reads a text, an inline table": {
			`named = { S = "x" }`, &unsetTextByValue{}, &unsetTextByValue{unsetText{S: "x"}},
		},
		"what reads a text behind a pointer that is set, a table": {
			"[named]\nS = \"x\"",
			&unsetTextByPointer{unsetText: &unsetText{}},
			&unsetTextByPointer{unsetText: &unsetText{S: "x"}},
		},
		"under no name, by a pointer that is set": {
			"A = 8", &unsetBare{unsetInner: &unsetInner{}}, &unsetBare{unsetInner: &unsetInner{A: 8}},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if err := toml.Decode([]byte(tc.input), tc.into); err != nil {
				t.Fatalf("Decode(%q): %v", tc.input, err)
			}

			if !reflect.DeepEqual(tc.into, tc.want) {
				t.Fatalf("Decode(%q) = %+v, want %+v", tc.input, tc.into, tc.want)
			}
		})
	}
}

func TestDecodeRefusesANilEmbeddedPointerUnderNoName(t *testing.T) {
	t.Parallel()

	var into unsetBare

	if err := toml.Decode([]byte("A = 8"), &into); !errors.Is(err, toml.ErrDecode) {
		t.Fatalf("Decode = %v, want ErrDecode", err)
	}
}

var (
	errOfItsOwn = errors.New("a panic of the value's own")
	// An error is no text, whatever it says.
	errInReflectionsWords = errors.New("reflect: reflect.Value.Set using value obtained using unexported field")
)

// panicking panics as it reads a text, with what it holds.
type panicking struct{ with any }

func (p *panicking) UnmarshalText([]byte) error {
	panic(p.with)
}

type panickingHolder struct {
	P *panicking
}

// stoppedBy is what run panics with.
func stoppedBy(run func()) (stopped any) {
	defer func() { stopped = recover() }()

	run()

	return nil
}

func TestDecodePanicsAsTheValueDoes(t *testing.T) {
	t.Parallel()

	for name, with := range map[string]any{
		"a text":                         "a panic of the value's own",
		"an error":                       errOfItsOwn,
		"an error in reflection's words": errInReflectionsWords,
		"a text that holds reflection's": "using value obtained using unexported field, says the value",
		"a text that holds its other":    "cannot return value obtained from unexported field or method, it says",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			into := panickingHolder{P: &panicking{with: with}}

			stopped := stoppedBy(func() { _ = toml.Decode([]byte(`P = "x"`), &into) })
			if stopped != with {
				t.Fatalf("Decode panicked with %v, want %v", stopped, with)
			}
		})
	}
}
