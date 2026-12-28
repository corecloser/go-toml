package toml_test

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.farcloser.world/toml"
)

// ordering is what WithOrder takes.
type ordering = func(document map[string]any) func(table, keys []string) []string

// sorted returns keys sorted by their bytes, keys left as they are.
func sorted(keys []string) []string {
	return slices.Sorted(slices.Values(keys))
}

// first returns keys with those named first, in the order named, and any other
// after them in the order given.
func first(keys []string, named ...string) []string {
	result := make([]string, 0, len(keys))

	for _, name := range named {
		if slices.Contains(keys, name) {
			result = append(result, name)
		}
	}

	for _, key := range keys {
		if !slices.Contains(named, key) {
			result = append(result, key)
		}
	}

	return result
}

// ascending sorts every table's keys, so that an edit under it writes "a" above
// what the document has.
func ascending(map[string]any) func(table, keys []string) []string {
	return func(_, keys []string) []string {
		return sorted(keys)
	}
}

// answering is an order that gives every table's keys the answer answer makes of
// them, sorted.
func answering(answer func(keys []string) []string) ordering {
	return func(map[string]any) func(table, keys []string) []string {
		return func(_, keys []string) []string {
			return answer(sorted(keys))
		}
	}
}

// every is a document of every type of value, and of every way a table is written.
const every = `name = "n"
count = 3
ratio = 1.5
on = true
at = 1979-05-27T07:32:00Z
zoned = 1979-05-27T07:32:00+02:00
local = 1979-05-27T07:32:00.5
day = 1979-05-27
hour = 07:32:00
list = [1, "two", { three = 3 }, [4.5]]
inline = { b = 1, a = { d = 1, c = 2 } }
dotted.y = 1
dotted.x = 2

[table]
k = 1

[[elements]]
n = 1

[[elements]]
n = 2
`

// TestWithOrderIsGivenTheDocument holds Format and each edit to calling order once,
// with the document as Decode reads it into a map: as it is for Format, as it is
// once the edit is made for an edit, a Go value the edit writes read as the
// decoder reads what was written.
func TestWithOrderIsGivenTheDocument(t *testing.T) {
	t.Parallel()

	type written struct {
		Day  toml.LocalDate `toml:"day"`
		Tags []string       `toml:"tags"`
	}

	zone := time.FixedZone("somewhere", 2*60*60)
	day := toml.LocalDate{Year: 2000, Month: 1, Day: 2}

	cases := map[string]func(*toml.Document, toml.Option) error{
		"Format": func(d *toml.Document, with toml.Option) error {
			_, err := d.Format(with)

			return err
		},
		"Set, a value in its place": func(d *toml.Document, with toml.Option) error {
			return d.Set(toml.Key("count"), uint8(4), with)
		},
		"Set, a new key": func(d *toml.Document, with toml.Option) error {
			return d.Set(toml.Key("table", "added"), time.Date(2000, time.January, 2, 3, 4, 5, 0, zone), with)
		},
		"Set, a new key of a new table": func(d *toml.Document, with toml.Option) error {
			return d.Set(toml.Key("fresh", "hour"), toml.LocalTime{Hour: 7, Minute: 32}, with)
		},
		"Set, a struct": func(d *toml.Document, with toml.Option) error {
			return d.Set(toml.Key("inline", "a", "e"), written{Day: day}, with)
		},
		"Set, an element": func(d *toml.Document, with toml.Option) error {
			return d.Set(toml.Key("list").Index(0), float32(0.5), with)
		},
		"SetTable, a new table": func(d *toml.Document, with toml.Option) error {
			return d.SetTable(toml.Key("table", "under"), written{Day: day, Tags: []string{"a"}}, with)
		},
		"SetTable, a table in its place": func(d *toml.Document, with toml.Option) error {
			return d.SetTable(toml.Key("table"), map[string]int{"k": 2, "j": 1}, with)
		},
		"SetTable, an element": func(d *toml.Document, with toml.Option) error {
			return d.SetTable(toml.Key("elements").Index(0), map[string]any{"n": 1.5}, with)
		},
		"Append, to an array": func(d *toml.Document, with toml.Option) error {
			return d.Append(toml.Key("list"), toml.LocalDateTime{LocalDate: day}, with)
		},
		"Append, to an array of tables": func(d *toml.Document, with toml.Option) error {
			return d.Append(toml.Key("elements"), map[string]any{"n": 3}, with)
		},
		"Append, to a new array": func(d *toml.Document, with toml.Option) error {
			return d.Append(toml.Key("more"), "one", with)
		},
		"Append, to a new array of tables": func(d *toml.Document, with toml.Option) error {
			return d.Append(toml.Key("others"), written{Day: day}, with)
		},
	}

	types := map[string]string{
		"name": "string", "count": "int64", "ratio": "float64", "on": "bool",
		"at": "time.Time", "zoned": "time.Time",
		"local": "toml.LocalDateTime", "day": "toml.LocalDate", "hour": "toml.LocalTime",
		"list": "[]interface {}", "inline": "map[string]interface {}", "dotted": "map[string]interface {}",
		"table": "map[string]interface {}", "elements": "[]interface {}",
	}

	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var given []map[string]any

			doc := parse(t, []byte(every))

			err := run(doc, toml.WithOrder(func(document map[string]any) func(table, keys []string) []string {
				given = append(given, document)

				return nil
			}))
			if err != nil {
				t.Fatalf("%s = %v", name, err)
			}

			if len(given) != 1 {
				t.Fatalf("order was called %d times, want once", len(given))
			}

			var want map[string]any
			if err = doc.Decode(&want); err != nil {
				t.Fatalf("Decode: %v", err)
			}

			if !reflect.DeepEqual(given[0], want) {
				t.Errorf("order was given\n%#v\nwant the document as Decode reads it,\n%#v", given[0], want)
			}

			for key, held := range types {
				if got := fmt.Sprintf("%T", given[0][key]); got != held {
					t.Errorf("order was given %s as a %s, want a %s", key, got, held)
				}
			}
		})
	}
}

// TestWithOrderIsAskedOfATablesKeys holds the function order returns to what it is
// called with: the path of a table, an array's element its index in decimal, and
// keys of that table as written, the one an edit adds last.
func TestWithOrderIsAskedOfATablesKeys(t *testing.T) {
	t.Parallel()

	const source = `b = 1
a = 2

d = 1
c = { z = 1, y = 2 }
e.g = 1
e.f = 2

[t]
y = 1
x = 2

w = 3

[[l]]
q = 1
p = [{ n = 1, m = 2 }]
`

	cases := map[string]struct {
		run  func(*toml.Document, toml.Option) error
		want []string
	}{
		"Format": {
			func(d *toml.Document, with toml.Option) error {
				_, err := d.Format(with)

				return err
			},
			[]string{
				`[] ["b" "a"]`, `[] ["d" "c" "e"]`, `["c"] ["z" "y"]`, `["e"] ["g" "f"]`,
				`["t"] ["y" "x"]`, `["l" "0"] ["q" "p"]`, `["l" "0" "p" "0"] ["n" "m"]`,
			},
		},
		"Set, a key of a section": {
			func(d *toml.Document, with toml.Option) error { return d.Set(toml.Key("t", "v"), 1, with) },
			[]string{`["t"] ["y" "x" "w" "v"]`},
		},
		"Set, a key of an inline table": {
			func(d *toml.Document, with toml.Option) error { return d.Set(toml.Key("c", "x"), 1, with) },
			[]string{`["c"] ["z" "y" "x"]`},
		},
		"Set, a dotted key": {
			func(d *toml.Document, with toml.Option) error { return d.Set(toml.Key("e", "e"), 1, with) },
			[]string{`["e"] ["g" "f" "e"]`},
		},
		"Set, a table": {
			func(d *toml.Document, with toml.Option) error {
				return d.Set(toml.Key("t", "v"), map[string]int{"i": 1, "h": 2}, with)
			},
			[]string{`["t"] ["y" "x" "w" "v"]`, `["t" "v"] ["h" "i"]`},
		},
		"SetTable, a section": {
			func(d *toml.Document, with toml.Option) error {
				return d.SetTable(toml.Key("s"), map[string]int{"i": 1, "h": 2}, with)
			},
			[]string{`[] ["t" "l" "s"]`, `["s"] ["h" "i"]`},
		},
		"Append, an element of an array of tables": {
			func(d *toml.Document, with toml.Option) error {
				return d.Append(toml.Key("l"), map[string]int{"i": 1, "h": 2}, with)
			},
			[]string{`["l" "1"] ["h" "i"]`},
		},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var asked []string

			doc := parse(t, []byte(source))

			err := test.run(doc, toml.WithOrder(func(map[string]any) func(table, keys []string) []string {
				return func(table, keys []string) []string {
					asked = append(asked, fmt.Sprintf("%q %q", table, keys))

					return keys
				}
			}))
			if err != nil {
				t.Fatalf("%s = %v", name, err)
			}

			// A table may be asked about more than once: what is held is what it
			// is asked about.
			if got, want := slices.Compact(sorted(asked)), sorted(test.want); !slices.Equal(got, want) {
				t.Errorf("the order was asked\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// placing is what Format and each edit that takes an order write, on a document
// whose every table has its keys out of order.
func placing() map[string]func(*toml.Document, ...toml.Option) ([]byte, error) {
	edit := func(run func(*toml.Document, ...toml.Option) error) func(*toml.Document, ...toml.Option) ([]byte, error) {
		return func(d *toml.Document, opts ...toml.Option) ([]byte, error) {
			err := run(d, opts...)

			return d.Bytes(), err
		}
	}

	table := map[string]any{"b": 1, "a": map[string]int{"d": 1, "c": 2}}

	return map[string]func(*toml.Document, ...toml.Option) ([]byte, error){
		"Format": func(d *toml.Document, opts ...toml.Option) ([]byte, error) { return d.Format(opts...) },
		"Set, a key of the root": edit(func(d *toml.Document, opts ...toml.Option) error {
			return d.Set(toml.Key("a"), 1, opts...)
		}),
		"Set, a key of a section": edit(func(d *toml.Document, opts ...toml.Option) error {
			return d.Set(toml.Key("t", "a"), 1, opts...)
		}),
		"Set, a key of an inline table": edit(func(d *toml.Document, opts ...toml.Option) error {
			return d.Set(toml.Key("inline", "a"), 1, opts...)
		}),
		"Set, a dotted key": edit(func(d *toml.Document, opts ...toml.Option) error {
			return d.Set(toml.Key("dotted", "a"), 1, opts...)
		}),
		"SetTable": edit(func(d *toml.Document, opts ...toml.Option) error {
			return d.SetTable(toml.Key("a"), table, opts...)
		}),
		"Append, a table": edit(func(d *toml.Document, opts ...toml.Option) error {
			return d.Append(toml.Key("a"), table, opts...)
		}),
	}
}

// TestWithOrderLeavesKeysAsWritten holds Format and each edit to writing a table's
// keys as they would with no order, whenever the order asked for gives none for
// them: no order, no function, or an answer that is not the keys it was asked
// about, one left out, added or repeated. No key is dropped or written twice.
func TestWithOrderLeavesKeysAsWritten(t *testing.T) {
	t.Parallel()

	const source = "z = 1\ninline = { z = 1, y = 2 }\ndotted.z = 1\ndotted.y = 2\ny = 2\n\n[t]\nz = 1\ny = 2\n\n[s]\n"

	none := map[string]ordering{
		"a nil order":    nil,
		"a nil function": func(map[string]any) func(table, keys []string) []string { return nil },
		"no key":         answering(func([]string) []string { return nil }),
		"a key left out": answering(func(keys []string) []string { return keys[1:] }),
		"a key added":    answering(func(keys []string) []string { return append(keys, "added") }),
		"a key repeated": answering(func(keys []string) []string { return append(keys, keys[0]) }),
		"a key in the place of another": answering(func(keys []string) []string {
			keys[len(keys)-1] = keys[0]

			return keys
		}),
		"another key in the place of one": answering(func(keys []string) []string {
			keys[0] = "added"

			return keys
		}),
	}

	for operation, write := range placing() {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()

			want, err := write(parse(t, []byte(source)))
			if err != nil {
				t.Fatalf("with no order: %v", err)
			}

			// The order is asked, and heard when it answers: none must not be.
			if got, err := write(parse(t, []byte(source)), toml.WithOrder(ascending)); err != nil ||
				bytes.Equal(got, want) {
				t.Fatalf("with an order = %q, %v, want the keys in another order than as written", got, err)
			}

			for name, order := range none {
				got, err := write(parse(t, []byte(source)), toml.WithOrder(order))
				if err != nil || !bytes.Equal(got, want) {
					t.Errorf("with %s = %q, %v, want the keys as written, %q", name, got, err, want)
				}
			}
		})
	}
}

// TestWithOrderHandsOverCopies holds Format and each edit to what they write
// whatever order does to what it is given: the document, the path and the keys are
// copies.
func TestWithOrderHandsOverCopies(t *testing.T) {
	t.Parallel()

	const source = "z = 1\ninline = { z = 1, y = 2 }\ndotted.z = 1\ndotted.y = 2\ny = 2\n\n[t]\nz = 1\ny = 2\n\n[s]\n"

	scribbling := func(document map[string]any) func(table, keys []string) []string {
		clear(document)

		return func(table, keys []string) []string {
			for at := range table {
				table[at] = "scribbled"
			}

			slices.Sort(keys)

			return keys
		}
	}

	for operation, write := range placing() {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()

			want, err := write(parse(t, []byte(source)), toml.WithOrder(ascending))
			if err != nil {
				t.Fatalf("with an order: %v", err)
			}

			got, err := write(parse(t, []byte(source)), toml.WithOrder(scribbling))
			if err != nil || !bytes.Equal(got, want) {
				t.Errorf("with an order that changes what it is given = %q, %v, want %q", got, err, want)
			}
		})
	}
}
