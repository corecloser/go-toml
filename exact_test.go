package toml_test

import (
	"errors"
	"fmt"
	"math/big"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"go.farcloser.world/toml"
)

type cased struct {
	spread
	*Pointed

	Name     string `toml:"name"`
	Untagged int
	Inner    inner                `toml:"inner"`
	Items    []inner              `toml:"items"`
	Named    map[string]inner     `toml:"named"`
	Counted  map[int]inner        `toml:"counted"`
	Sized    map[uint8]inner      `toml:"sized"`
	Weighed  map[float64]inner    `toml:"weighed"`
	Pointing map[*labelled]inner  `toml:"pointing"`
	Pointers map[string]*inner    `toml:"pointers"`
	Both     map[*labelled]*inner `toml:"both"`
	Texted   map[labelled]*inner  `toml:"texted"`
	Held     any                  `toml:"held"`
	Free     map[string]any       `toml:"free"`
	Kept     spread               `toml:"kept"`
}

// labelled is a key of a map that reads itself from a text.
type labelled struct{ text string }

func (l *labelled) UnmarshalText(text []byte) error {
	l.text = string(text)

	return nil
}

type spread struct {
	Deep bool `toml:"deep"`
}

type Pointed struct {
	Far bool `toml:"far"`
}

// refused is a document Decode refuses, the place and the key it names, and what
// it says.
type refused struct {
	input        string
	line, column int
	key          string
	says         string
}

// walks is how many times a document is decoded where what is reported must not
// depend on the order its tables are walked in, which is none: enough times to
// walk them in more than one.
const walks = 16

// turnsDown holds Decode to refusing each document, read into a value of its own, at
// its place and for its reason.
func turnsDown(t *testing.T, cases map[string]refused, fresh func() any) {
	t.Helper()

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for range walks {
				refusal, ok := errors.AsType[*toml.Error](toml.Decode([]byte(test.input), fresh()))
				if !ok || !errors.Is(refusal, toml.ErrDecode) {
					t.Fatalf("Decode(%q) = %v, want an *Error wrapping ErrDecode", test.input, refusal)
				}

				if refusal.Line != test.line || refusal.Column != test.column ||
					strings.Join(refusal.Key, ".") != test.key || !strings.Contains(refusal.Msg, test.says) {
					t.Fatalf("Decode(%q) = line %d, column %d, key %v, %q; want line %d, column %d, key %s, saying %q",
						test.input, refusal.Line, refusal.Column, refusal.Key, refusal.Msg,
						test.line, test.column, test.key, test.says)
				}
			}
		})
	}
}

// TestDecodeTakesAKeyForAFieldOnlyWhenItIsItsKey holds Decode to a field's key as it
// is written: a key that differs from it in case has no field, wherever a struct is
// decoded into.
func TestDecodeTakesAKeyForAFieldOnlyWhenItIsItsKey(t *testing.T) {
	t.Parallel()

	cases := map[string]refused{
		"a tagged field":        {"NAME = \"a\"\n", 1, 1, "NAME", "unknown key: the field's key is name"},
		"two keys of one field": {"name = \"a\"\nNaMe = \"b\"\n", 2, 1, "NaMe", "unknown key: the field's key is name"},
		"a field with no tag":   {"untagged = 1\n", 1, 1, "untagged", "unknown key: the field's key is Untagged"},
		"a section":             {"[INNER]\non = true\n", 1, 1, "INNER", "unknown key: the field's key is inner"},
		"in a section":          {"[inner]\nOn = true\n", 2, 1, "inner.On", "unknown key: the field's key is on"},
		"in a dotted key":       {"inner.ON = true\n", 1, 7, "inner.ON", "unknown key: the field's key is on"},
		"in an inline table":    {"inner = { oN = true }\n", 1, 11, "inner.oN", "unknown key: the field's key is on"},
		"in an array of tables": {
			"[[items]]\non = true\n[[items]]\nOn = true\n",
			4,
			1,
			"items.On",
			"unknown key: the field's key is on",
		},
		"in an array": {
			"items = [{ on = true }, { ON = true }]\n",
			1,
			27,
			"items.ON",
			"unknown key: the field's key is on",
		},
		"in a map": {
			"[named.A]\non = true\n[named.a]\nOn = true\n",
			4,
			1,
			"named.a.On",
			"unknown key: the field's key is on",
		},
		"in a map of numbers": {"[counted.7]\nOn = true\n", 2, 1, "counted.7.On", "unknown key: the field's key is on"},
		"in a map of sizes":   {"[sized.7]\nOn = true\n", 2, 1, "sized.7.On", "unknown key: the field's key is on"},
		"in a map of weights": {
			"[weighed.\"1.5\"]\nOn = true\n",
			2,
			1,
			"weighed.1.5.On",
			"unknown key: the field's key is on",
		},
		"in a map of pointers": {
			"[pointing.k]\nOn = true\n",
			2,
			1,
			"pointing.k.On",
			"unknown key: the field's key is on",
		},
		"in a map to pointers": {
			"[pointers.k]\nOn = true\n",
			2,
			1,
			"pointers.k.On",
			"unknown key: the field's key is on",
		},
		"in a map of both": {"[both.k]\nOn = true\n", 2, 1, "both.k.On", "unknown key: the field's key is on"},
		"in a map of texts": {
			"[texted.k]\nOn = true\n",
			2,
			1,
			"texted.k.On",
			"unknown key: the field's key is on",
		},
		"in a map an interface has": {"[held.a]\nOn = true\n", 2, 1, "held.a.On", "unknown key: the field's key is on"},
		"a field of an embedded":    {"Deep = true\n", 1, 1, "Deep", "unknown key: the field's key is deep"},
		"of an embedded pointer":    {"FAR = true\n", 1, 1, "FAR", "unknown key: the field's key is far"},
		"of an embedded with a key": {
			"[kept]\nDEEP = true\n",
			2,
			1,
			"kept.DEEP",
			"unknown key: the field's key is deep",
		},
		"the first in the document": {
			"[inner]\nOn = true\n[kept]\nDeep = true\n",
			2,
			1,
			"inner.On",
			"unknown key: the field's key is on",
		},
	}

	turnsDown(t, cases, func() any { return &cased{Held: map[string]inner{}} })
}

// TestDecodeTakesEachKeyAsWritten holds Decode to every field's own key, and to
// keys that differ in case where they are two keys: in a map and in an untyped
// value.
func TestDecodeTakesEachKeyAsWritten(t *testing.T) {
	t.Parallel()

	src := "name = \"a\"\nUntagged = 1\ndeep = true\nfar = true\n" +
		"[inner]\non = true\n[[items]]\non = true\n[kept]\ndeep = true\n" +
		"[named.A]\non = true\n[named.a]\n[counted.7]\non = true\n[texted.k]\non = true\n[sized.7]\non = true\n" +
		"[weighed.\"1.5\"]\non = true\n[pointing.k]\non = true\n[pointers.k]\non = true\n" +
		"[held.a]\non = true\n[free]\nname = 1\nNAME = 2\n[free.Inner]\nON = true\non = false\n"

	got := cased{Held: map[string]inner{}, Items: []inner{{}}}
	if err := toml.Decode([]byte(src), &got); err != nil {
		t.Fatalf("Decode: %v", err)
	}

	held, typed := got.Held.(map[string]inner)
	texted := got.Texted[labelled{"k"}]

	if !typed || got.Name != "a" || got.Untagged != 1 || !got.Deep || got.Pointed == nil || !got.Far || !got.Inner.On ||
		len(got.Items) != 1 || !got.Items[0].On || !got.Kept.Deep || !got.Named["A"].On || got.Named["a"].On ||
		!got.Counted[7].On || !got.Sized[7].On || !got.Weighed[1.5].On || len(got.Pointing) != 1 ||
		got.Pointers["k"] == nil || texted == nil || !texted.On || !held["a"].On || len(got.Free) != 3 {
		t.Fatalf("Decode = %+v", got)
	}

	var untyped map[string]any
	if err := toml.Decode([]byte("name = 1\nNAME = 2\n[Inner]\nON = true\non = false\n"), &untyped); err != nil {
		t.Fatalf("Decode into an untyped value: %v", err)
	}

	if len(untyped) != 3 {
		t.Fatalf("Decode into an untyped value = %v, want three keys", untyped)
	}
}

type instant struct {
	At time.Time `toml:"at"`
}

type timed struct {
	At        time.Time            `toml:"at"`
	Pointed   *time.Time           `toml:"pointed"`
	Several   []time.Time          `toml:"several"`
	Named     map[string]time.Time `toml:"named"`
	In        instant              `toml:"in"`
	Local     toml.LocalDateTime   `toml:"local"`
	Day       toml.LocalDate       `toml:"day"`
	Hour      toml.LocalTime       `toml:"hour"`
	Any       any                  `toml:"any"`
	Spelled   string               `toml:"spelled"`
	Unsettled []any                `toml:"unsettled"`
}

// TestDecodeRefusesATimeInNoZoneIntoATime holds Decode to what a time.Time is, an
// instant: a date-time, a date or a time in no zone names none, and is no more
// read in the zone of the machine.
func TestDecodeRefusesATimeInNoZoneIntoATime(t *testing.T) {
	t.Parallel()

	cases := map[string]refused{
		"a date-time":         {"at = 1979-05-27T07:32:00\n", 1, 1, "at", "a local date-time"},
		"a date":              {"at = 1979-05-27\n", 1, 1, "at", "a local date"},
		"a time":              {"at = 07:32:00\n", 1, 1, "at", "a local time"},
		"through a pointer":   {"pointed = 1979-05-27T07:32:00\n", 1, 1, "pointed", "a local date-time"},
		"in an array":         {"several = [1979-05-27T07:32:00Z, 1979-05-27]\n", 1, 34, "several", "a local date"},
		"in a map":            {"[named]\na = 1979-05-27T07:32:00Z\nb = 07:32:00\n", 3, 1, "named.b", "a local time"},
		"in a table":          {"[in]\nat = 1979-05-27 07:32:00\n", 2, 1, "in.at", "a local date-time"},
		"the first of two":    {"pointed = 07:32:00\nat = 1979-05-27\n", 1, 1, "pointed", "a local time"},
		"after a key in case": {"AT = 1979-05-27T07:32:00Z\nat = 1979-05-27\n", 1, 1, "AT", "unknown key"},
	}

	turnsDown(t, cases, func() any { return new(timed) })
}

// lettered reads a text and has a field a key is read into.
type lettered struct {
	Letters string `toml:"letters"`
}

func (l *lettered) UnmarshalText(text []byte) error {
	l.Letters = string(text)

	return nil
}

type untabled struct {
	At      time.Time            `toml:"at"`
	Pointed *time.Time           `toml:"pointed"`
	Several []time.Time          `toml:"several"`
	Named   map[string]time.Time `toml:"named"`
	Local   toml.LocalDateTime   `toml:"local"`
	Day     toml.LocalDate       `toml:"day"`
	Hour    toml.LocalTime       `toml:"hour"`
	Big     big.Int              `toml:"big"`
	Addr    netip.Addr           `toml:"addr"`
	Label   labelled             `toml:"label"`
	Labels  map[string]*labelled `toml:"labels"`
	Both    lettered             `toml:"both"`
	Any     any                  `toml:"any"`
}

// TestDecodeRefusesATableIntoADateATimeOrAText holds Decode to what such a value
// is read from: a table is not it, empty or not, however it is written. The decoder
// underneath leaves the value as it was, or fills a date with numbers no date has.
func TestDecodeRefusesATableIntoADateATimeOrAText(t *testing.T) {
	t.Parallel()

	const dated, texted = "a table does not fit a date or a time", "a table does not fit a value read from a text"

	cases := map[string]refused{
		"a section into a time":     {"[at]\n", 1, 1, "at", dated},
		"an inline table":           {"at = {}\n", 1, 1, "at", dated},
		"a dotted key":              {"at.wall = 1\n", 1, 1, "at", dated},
		"through a pointer":         {"[pointed]\n", 1, 1, "pointed", dated},
		"in an array":               {"several = [1979-05-27T07:32:00Z, {}]\n", 1, 34, "several", dated},
		"in a map":                  {"[named.a]\n", 1, 1, "named.a", dated},
		"into a date":               {"[day]\n", 1, 1, "day", dated},
		"numbers no date has":       {"day = { Year = 2020, Month = 13, Day = 99 }\n", 1, 1, "day", dated},
		"into a time of day":        {"hour = { Hour = 25 }\n", 1, 1, "hour", dated},
		"into a local date-time":    {"[local]\n", 1, 1, "local", dated},
		"into a number":             {"[big]\n", 1, 1, "big", texted},
		"into an address":           {"addr = {}\n", 1, 1, "addr", texted},
		"into a struct of no field": {"[label]\n", 1, 1, "label", texted},
		"through a pointer in a map": {
			"[labels.a]\n", 1, 1, "labels.a", texted,
		},
		"before a key of the table": {"[label]\ntext = 'x'\n", 1, 1, "label", texted},
		"the first of two":          {"[big]\n[at]\n", 1, 1, "big", texted},
	}

	turnsDown(t, cases, func() any { return new(untabled) })

	t.Run("a table where it fits", func(t *testing.T) {
		t.Parallel()

		var got untabled

		err := toml.Decode([]byte("both = 'abc'\n[any]\nat = 1979-05-27\n"), &got)
		if err != nil || got.Both.Letters != "abc" {
			t.Fatalf("Decode = %v, %+v; want the text read", err, got.Both)
		}

		if err := toml.Decode([]byte("[both]\nletters = 'xyz'\n"), &got); err != nil || got.Both.Letters != "xyz" {
			t.Fatalf("Decode = %v, %+v; want the table read into the field of the struct", err, got.Both)
		}
	})
}

// TestDecodeReadsATimeWhereItFits holds Decode to the values a refusal must not
// reach: an offset date-time into a time.Time, and a date or a time in no zone into
// its own type, an untyped value or a text.
func TestDecodeReadsATimeWhereItFits(t *testing.T) {
	t.Parallel()

	src := "at = 1979-05-27T07:32:00-08:00\npointed = 1979-05-27T07:32:00Z\nseveral = [1979-05-27T07:32:00Z]\n" +
		"local = 1979-05-27T07:32:00\nday = 1979-05-27\nhour = 07:32:00\nany = 1979-05-27\n" +
		"spelled = \"1979-05-27\"\nunsettled = [07:32:00, 1979-05-27T07:32:00]\n[named]\na = 1979-05-27T07:32:00Z\n"

	var got timed
	if err := toml.Decode([]byte(src), &got); err != nil {
		t.Fatalf("Decode: %v", err)
	}

	instant := time.Date(1979, time.May, 27, 7, 32, 0, 0, time.UTC)

	if !got.At.Equal(instant.Add(8*time.Hour)) || got.Pointed == nil || !got.Pointed.Equal(instant) ||
		len(got.Several) != 1 || !got.Named["a"].Equal(instant) {
		t.Errorf("the instants are %v, %v, %v and %v", got.At, got.Pointed, got.Several, got.Named)
	}

	if got.Local.String() != "1979-05-27T07:32:00" || got.Day.String() != "1979-05-27" ||
		got.Hour.String() != "07:32:00" {
		t.Errorf("the local values are %v, %v and %v", got.Local, got.Day, got.Hour)
	}

	if _, local := got.Any.(toml.LocalDate); !local || got.Spelled != "1979-05-27" ||
		!slices.Equal(got.Unsettled, []any{toml.LocalTime{Hour: 7, Minute: 32}, got.Local}) {
		t.Errorf("the untyped values are %v, %q and %v", got.Any, got.Spelled, got.Unsettled)
	}
}

type shaped struct {
	Pair   [2]int             `toml:"pair"`
	Pairs  [][2]int           `toml:"pairs"`
	Items  []inner            `toml:"items"`
	Fixed  [2]inner           `toml:"fixed"`
	Named  map[string][]inner `toml:"named"`
	Nested [][]inner          `toml:"nested"`
	Ptr    *[]inner           `toml:"ptr"`
	Held   any                `toml:"held"`
}

// TestDecodeRefusesATableIntoAnArray holds Decode to the shape of a value: a table
// is not an element of a slice or of an array, however it is written.
func TestDecodeRefusesATableIntoAnArray(t *testing.T) {
	t.Parallel()

	cases := map[string]refused{
		"a section":                  {"[items]\non = true\n", 1, 1, "items", "a table does not fit an array"},
		"a dotted key":               {"items.on = true\n", 1, 1, "items", "a table does not fit an array"},
		"a dotted key into an array": {"fixed.on = true\n", 1, 1, "fixed", "a table does not fit an array"},
		"a section in a map":         {"[named.a]\non = true\n", 1, 1, "named.a", "a table does not fit an array"},
		"through a pointer":          {"[ptr]\non = true\n", 1, 1, "ptr", "a table does not fit an array"},
		"a table of an array of them": {
			"[[items]]\n[[nested]]\non = true\n",
			2,
			1,
			"nested",
			"a table does not fit an array",
		},
		"under an array of tables":     {"[[nested]]\n[[nested]]\n", 1, 1, "nested", "a table does not fit an array"},
		"before a key in another case": {"[items]\nOn = true\n", 1, 1, "items", "a table does not fit an array"},
	}

	turnsDown(t, cases, func() any { return new(shaped) })

	t.Run("the document", func(t *testing.T) {
		t.Parallel()

		var got []inner

		refusal, ok := errors.AsType[*toml.Error](toml.Decode([]byte("on = true\n"), &got))
		if !ok || !errors.Is(refusal, toml.ErrDecode) || len(refusal.Key) != 0 {
			t.Fatalf("Decode = %v, want an *Error wrapping ErrDecode about no key", refusal)
		}
	})
}

// TestDecodeRefusesAnArrayLongerThanItsOwn holds Decode to every element of an
// array: one more than the Go array it is read into has is not dropped.
func TestDecodeRefusesAnArrayLongerThanItsOwn(t *testing.T) {
	t.Parallel()

	cases := map[string]refused{
		"numbers": {"pair = [1, 2, 3]\n", 1, 1, "pair", "an array of 3 elements does not fit one of 2"},
		"tables": {
			"fixed = [{}, {}, {}, {}]\n",
			1,
			1,
			"fixed",
			"an array of 4 elements does not fit one of 2",
		},
		"in an array": {
			"nested = [[]]\npairs = [[1, 2], [1, 2, 3]]\n",
			2,
			18,
			"pairs",
			"an array of 3 elements",
		},
		"before what it has": {"fixed = [{ ON = true }, {}, { ON = true }]\n", 1, 1, "fixed", "an array of 3 elements"},
	}

	turnsDown(t, cases, func() any { return new(shaped) })

	var got shaped
	if err := toml.Decode(
		[]byte("pair = [1]\nfixed = [{ on = true }, {}]\n"),
		&got,
	); err != nil || got.Pair[0] != 1 ||
		!got.Fixed[0].On {
		t.Errorf("Decode = %v, %+v; want an array no longer than the Go array read", err, got)
	}
}

// TestDecodeReadsTablesIntoAnArrayOfThem holds Decode to the tables a slice and an
// array do hold: those of an array of tables, and those written inline in an array.
func TestDecodeReadsTablesIntoAnArrayOfThem(t *testing.T) {
	t.Parallel()

	src := "fixed = [{ on = true }, {}]\nnested = [[{ on = true }], []]\nptr = [{ on = true }]\n" +
		"[[items]]\n[[items]]\non = true\n[[named.a]]\non = true\n[held]\non = true\n"

	got := shaped{Held: []inner{}}
	if err := toml.Decode([]byte(src), &got); err != nil {
		t.Fatalf("Decode: %v", err)
	}

	held, untyped := got.Held.(map[string]any)

	if !untyped || len(got.Items) != 2 || !got.Items[1].On || !got.Fixed[0].On || len(got.Named["a"]) != 1 ||
		!got.Named["a"][0].On ||
		len(got.Nested) != 2 ||
		!got.Nested[0][0].On ||
		got.Ptr == nil ||
		!(*got.Ptr)[0].On ||
		held["on"] != true {
		t.Fatalf("Decode = %+v", got)
	}
}

// chained refers to itself, so that a document can put a value at any depth of it.
type chained struct {
	Next *chained  `toml:"next"`
	Kids []chained `toml:"kids"`
	Name string    `toml:"name"`
}

// TestDecodeRefusesManyInTheTimeOfReadingThem holds a refused document to a cost
// that does not grow with the square of what it has to refuse: of keys in another
// case, each 92 deep, eight times as many take about eight times as long. They took
// eighty times as long when each was located by a scan of the document. One time is
// held to the other, since a slow machine is slow at both.
func TestDecodeRefusesManyInTheTimeOfReadingThem(t *testing.T) {
	t.Parallel()

	const (
		deep   = 90
		few    = 500
		many   = 8 * few
		tries  = 3
		within = 24
	)

	// The shortest of a few tries: what else the machine runs lengthens one, never
	// shortens it.
	shortest := func(keys int) time.Duration {
		src := []byte("[" + strings.TrimSuffix(strings.Repeat("next.", deep), ".") + "]\nkids = [" +
			strings.Repeat("{ NAME = 'x' },", keys) + "]\n")

		var best time.Duration

		for try := range tries {
			start := time.Now()
			err := toml.Decode(src, new(chained))
			took := time.Since(start)

			refusal, ok := errors.AsType[*toml.Error](err)
			if !ok || !errors.Is(refusal, toml.ErrDecode) || refusal.Line != 2 || refusal.Column != 11 {
				t.Fatalf("Decode = %v, want the first key NAME refused, at line 2, column 11", refusal)
			}

			if try == 0 || took < best {
				best = took
			}
		}

		return best
	}

	if base, grown := shortest(few), shortest(many); grown > within*base {
		t.Errorf("Decode took %v to refuse %d keys and %v to refuse %d, want under %d times as long",
			base, few, grown, many, within)
	}
}

// colliding has, for each key the tests write, a field the decoder does not read
// before the one it does: one that is not exported, one its tag drops, one of an
// embedded struct, which is deeper.
type colliding struct {
	deeper
	fmt.Stringer

	//revive:disable-next-line:struct-tag // a tag the decoder must not read: the field is not exported.
	hidden  string `toml:"table"`
	Dropped string `toml:"-"`
	//revive:disable-next-line:struct-tag // the decoder's own spelling of a key that is a dash.
	Dash  inner `toml:"-,"`
	Table inner `toml:"table"`
}

type deeper struct {
	Table string `toml:"table"`
	//revive:disable-next-line:struct-tag // the decoder's own spelling of a key that is a dash.
	Dash string `toml:"-,"`
}

// TestDecodeChecksTheFieldThatWasRead holds the check of a key to the field the
// document was read into, among several a key could be taken for.
func TestDecodeChecksTheFieldThatWasRead(t *testing.T) {
	t.Parallel()

	for _, src := range []string{"[table]\nOn = true\n", "[\"-\"]\nOn = true\n"} {
		got := colliding{hidden: "kept"}

		refusal, ok := errors.AsType[*toml.Error](toml.Decode([]byte(src), &got))
		if !ok || !errors.Is(refusal, toml.ErrDecode) || refusal.Line != 2 ||
			!strings.Contains(refusal.Msg, "key is on") {
			t.Errorf("Decode(%q) = %v, want the key On refused on line 2", src, refusal)
		}
	}

	// A key in another case is read into the field over its own key, and what the
	// field then holds is no measure of what was written under its own.
	type untyped struct {
		A any  `toml:"a"`
		B bool `toml:"b"`
	}

	for src, want := range map[string]string{
		"a.x = 1\na.y = 2\nA = 1979-05-27\n":     "line 3, column 1, key A: unknown key: the field's key is a",
		"A = 1979-05-27\nb = true\n[a]\nx = 1\n": "line 1, column 1, key A: unknown key: the field's key is a",
		"[a]\nx = { y = 1 }\n[A]\nx = [1]\n":     "line 3, column 1, key A: unknown key: the field's key is a",
	} {
		err := toml.Decode([]byte(src), new(untyped))
		if err == nil || err.Error() != "TOML does not fit the value: "+want {
			t.Errorf("Decode(%q):\n got %v\nwant %s", src, err, want)
		}
	}

	// What is written under the field's own key is still held to the field's type,
	// and counted.
	type keyed struct {
		Y int `toml:"y"`
	}

	type typed struct {
		T keyed     `toml:"t"`
		W time.Time `toml:"w"`
		G [2]int    `toml:"g"`
	}

	for src, want := range map[string]string{
		"[t]\nx = 1\n[T]\ny = 2\n": "line 2, column 1, key t.x: unknown key, and 1 other",
		"[T]\ny = 2\n[t]\nx = 1\n": "line 1, column 1, key T: unknown key: the field's key is t, and 1 other",
		"w = 1979-05-27T07:32:00\nW = 1979-05-27T07:32:00Z\n": "line 1, column 1, key w: " +
			"a local date-time is in no zone: a time.Time cannot hold it",
		"g = [1, 2, 3]\nG = [1]\n": "line 1, column 1, key g: an array of 3 elements does not fit one of 2",
	} {
		err := toml.Decode([]byte(src), new(typed))
		if err == nil || err.Error() != "TOML does not fit the value: "+want {
			t.Errorf("Decode(%q):\n got %v\nwant %s", src, err, want)
		}
	}

	var got colliding
	if err := toml.Decode(
		[]byte("[table]\non = true\n[\"-\"]\non = true\n"),
		&got,
	); err != nil || !got.Table.On ||
		!got.Dash.On {
		t.Errorf("Decode = %v, %+v; want both tables read", err, got)
	}
}

// TestDecodeChecksWhatAnInterfaceHolds holds the check to a map or a slice that an
// interface held before the document was read into it, under a map of every kind of
// key: what it holds is known by no type.
func TestDecodeChecksWhatAnInterfaceHolds(t *testing.T) {
	t.Parallel()

	fresh := func() any {
		return &struct {
			Named   map[string]any   `toml:"named"`
			Counted map[int]any      `toml:"counted"`
			Sized   map[uint8]any    `toml:"sized"`
			Weighed map[float64]any  `toml:"weighed"`
			Texted  map[labelled]any `toml:"texted"`
			Listed  map[string]any   `toml:"listed"`
			Pointed map[string]*any  `toml:"pointed"`
			Nothing map[string]any   `toml:"nothing"`
			Lone    any              `toml:"lone"`
		}{
			Named:   map[string]any{"k": map[string]inner{}},
			Counted: map[int]any{7: map[string]inner{}},
			Sized:   map[uint8]any{7: map[string]inner{}},
			Weighed: map[float64]any{1.5: map[string]inner{}},
			Texted:  map[labelled]any{{"k"}: map[string]inner{}},
			Listed:  map[string]any{"k": []inner{}},
			Pointed: map[string]*any{"k": new(any(map[string]inner{}))},
			Lone:    map[string]inner{},
		}
	}

	for _, src := range []string{
		"[named.k.a]\nOn = true\n",
		"[counted.7.a]\nOn = true\n",
		"[sized.7.a]\nOn = true\n",
		"[weighed.\"1.5\".a]\nOn = true\n",
		"[texted.k.a]\nOn = true\n",
		"[pointed.k.a]\nOn = true\n",
		"[lone.a]\nOn = true\n",
	} {
		refusal, ok := errors.AsType[*toml.Error](toml.Decode([]byte(src), fresh()))
		if !ok || !errors.Is(refusal, toml.ErrDecode) || refusal.Line != 2 ||
			!strings.Contains(refusal.Msg, "key is on") {
			t.Errorf("Decode(%q) = %v, want the key On refused on line 2", src, refusal)
		}
	}

	src := "[named.k.a]\non = true\n[named.other]\nOn = 1\non = 2\n[nothing.a]\nOn = 1\non = 2\n[[listed.k]]\non = true\n"
	if err := toml.Decode([]byte(src), fresh()); err != nil {
		t.Errorf("Decode = %v, want what an interface holds read, and an untyped table with it", err)
	}
}

// itemised is the entry of the maps of entered: a list of tables, and a value of any
// shape.
type itemised struct {
	Items []inner `toml:"items"`
	Held  any     `toml:"held"`
}

// entered has a map of each kind of key whose entry is not found again once the
// document is read: a key no number equals, a key that is a pointer.
type entered struct {
	Weighed  map[float64]itemised   `toml:"weighed"`
	Pointing map[*labelled]itemised `toml:"pointing"`
	Counted  map[int]itemised       `toml:"counted"`
	Rounded  map[float32]itemised   `toml:"rounded"`
	Folded   map[folded]itemised    `toml:"folded"`
	Nested   map[int]map[int]bool   `toml:"nested"`
	Named    map[string]itemised    `toml:"named"`
	Each     []entered              `toml:"each"`
}

// folded is a key of a map that reads itself from a text, whatever the case of it.
type folded struct{ text string }

func (f *folded) UnmarshalText(text []byte) error {
	f.text = strings.ToLower(string(text))

	return nil
}

// TestDecodeChecksWhatNoEntryHoldsAsItsType holds the check to what a document
// writes under a key of a map whose entry is not found again: it is checked as the
// type of the entry, a list in full.
func TestDecodeChecksWhatNoEntryHoldsAsItsType(t *testing.T) {
	t.Parallel()

	cases := map[string]refused{
		"under a key no number equals": {
			"[[weighed.nan.items]]\n[[weighed.nan.items]]\nON = true\n",
			3, 1, "weighed.nan.items.ON", "the field's key is on",
		},
		"in a list written inline": {
			"[weighed.nan]\nitems = [{}, {}, { ON = true }]\n",
			2, 20, "weighed.nan.items.ON", "the field's key is on",
		},
		"under a key that is a pointer": {
			"[[pointing.a.items]]\nON = true\n",
			2, 1, "pointing.a.items.ON", "the field's key is on",
		},
	}

	turnsDown(t, cases, func() any { return new(entered) })

	if err := toml.Decode(
		[]byte("[weighed.nan]\nitems = [{}, { on = true }]\nheld = { ON = 1 }\n[[pointing.a.items]]\non = true\n"),
		new(entered),
	); err != nil {
		t.Errorf("Decode = %v, want what no field is the type of read", err)
	}
}

// TestDecodeRefusesTwoKeysThatAreOneKeyOfTheirMap holds Decode to refusing a key of
// a table that is, in the map the table is read into, a key the document wrote
// before: the second of them in the document, at its place, naming the first.
// Nothing under either is checked, their one entry holding what neither wrote.
func TestDecodeRefusesTwoKeysThatAreOneKeyOfTheirMap(t *testing.T) {
	t.Parallel()

	cases := map[string]refused{
		"an integer with a zero before it": {
			"[counted.1]\n[counted.01]\n",
			2,
			1,
			"counted.01",
			"the same key as 1 in",
		},
		"the first written is the one kept": {
			"[counted.01]\n[counted.1]\n",
			2,
			1,
			"counted.1",
			"the same key as 01 in",
		},
		"an integer with its sign": {
			"counted.1.held = 1\ncounted.\"+1\".held = 2\n",
			2,
			9,
			"counted.+1",
			"the same key as 1 in",
		},
		"three of them": {
			"[counted.001]\n[counted.1]\n[counted.01]\n", 2, 1, "counted.1", "the same key as 001 in",
		},
		"zero and its negative":    {"[weighed.0]\n[weighed.-0]\n", 2, 1, "weighed.-0", "the same key as 0 in"},
		"a number and its decimal": {"[weighed.1]\n[weighed.\"1.0\"]\n", 2, 1, "weighed.1.0", `the same key as 1 in`},
		"a number its type rounds": {
			"[rounded.16777216]\n[rounded.16777217]\n", 2, 1, "rounded.16777217", "the same key as 16777216 in",
		},
		"a key its type reads as another": {"[folded.A]\n[folded.a]\n", 2, 1, "folded.a", "the same key as A in"},
		"in a map of a map": {
			"[nested.1]\n2 = true\n02 = true\n",
			3,
			1,
			"nested.1.02",
			"the same key as 2 in",
		},
		"of a map of maps": {
			"nested.1.2 = true\nnested.01.3 = true\n",
			2,
			8,
			"nested.01",
			"the same key as 1 in",
		},
		"with a list under it": {
			"[[counted.1.items]]\n[[counted.01.items]]\n", 2, 1, "counted.01", "the same key as 1 in",
		},
		"under a list": {
			"[[each]]\n[[each]]\n[each.counted.1]\n[each.counted.01]\n",
			4,
			1,
			"each.counted.01",
			"the same key as 1 in",
		},
		"before what is under them": {
			"[counted.1]\nitems = [{ ON = true }]\n[counted.01]\n", 3, 1, "counted.01", "the same key as 1 in",
		},
		"on one line": {"counted = { 1 = {}, 01 = {} }\n", 1, 21, "counted.01", "the same key as 1 in"},
		"a key that is not a bare one": {
			"[weighed.\"1.0\"]\n[weighed.1]\n", 2, 1, "weighed.1", `the same key as "1.0" in`,
		},
	}

	turnsDown(t, cases, func() any { return new(entered) })

	var got entered
	if err := toml.Decode(
		[]byte("[weighed.nan]\n[weighed.NaN]\n[named.1]\n[named.01]\n[counted.1]\n[counted.10]\n"+
			"[pointing.a]\n[pointing.b]\n[folded.a]\n[folded.b]\n"),
		&got,
	); err != nil || len(got.Weighed) != 2 || len(got.Named) != 2 || len(got.Counted) != 2 ||
		len(got.Pointing) != 2 || len(got.Folded) != 2 {
		t.Errorf("Decode = %v, %+v; want two entries in each map", err, got)
	}
}
