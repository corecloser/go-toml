package toml_test

import (
	"errors"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"go.farcloser.world/toml"
)

// TestDecodeRefusesAKeyNoFieldTakes holds Decode to refusing a key no field takes
// wherever a struct is decoded into: at the key itself, named up to it and no
// further, the first in the document, with how many other keys have no field. A
// table no field takes is one key, however many times the document writes into it.
func TestDecodeRefusesAKeyNoFieldTakes(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ input, want string }{
		"a key":                  {"extra = 1\n", "line 1, column 1, key extra: unknown key"},
		"after one that has":     {"name = 'x'\nextra = 1\n", "line 2, column 1, key extra: unknown key"},
		"with another":           {"extra = 1\nmore = 2\n", "line 1, column 1, key extra: unknown key, and 1 other"},
		"with two others":        {"a = 1\nb = 2\nc = 3\n", "line 1, column 1, key a: unknown key, and 2 others"},
		"a table of dotted keys": {"x.a = 1\nx.b = 2\n", "line 1, column 1, key x: unknown key"},
		"a section and its own":  {"[x]\na = 1\n[x.y]\n[[x.z]]\n", "line 1, column 1, key x: unknown key"},
		"an array of tables":     {"[[x]]\n[[x]]\n", "line 1, column 1, key x: unknown key"},
		"a section after its own": {
			"[x.y]\n[z]\n[x]\n",
			"line 1, column 1, key x: unknown key, and 1 other",
		},
		"a section after its own, in a section": {
			"[inner]\n[inner.x.y]\n[inner.z]\n[inner.x]\n",
			"line 2, column 1, key inner.x: unknown key, and 1 other",
		},
		"in a section":           {"[inner]\non = true\nextra = 1\n", "line 3, column 1, key inner.extra: unknown key"},
		"a section of a section": {"[inner.x]\na = 1\n", "line 1, column 1, key inner.x: unknown key"},
		"a part of a dotted key": {"inner.x.y = 1\n", "line 1, column 7, key inner.x: unknown key"},
		"in an inline table":     {"inner = { on = true, x = 1, y = 2 }\n", "line 1, column 22, key inner.x: unknown key, and 1 other"},
		"in an array":            {"items = [{ on = true }, { x = 1 }]\n", "line 1, column 27, key items.x: unknown key"},
		"in the tables of an array": {
			"[[items]]\non = true\n[[items]]\nx = 1\n[[items]]\nx = 2\n",
			"line 4, column 1, key items.x: unknown key, and 1 other",
		},
		"under a map": {
			"[named.k]\nx = 1\n[named.j]\nx = 1\n",
			"line 2, column 1, key named.k.x: unknown key, and 1 other",
		},
		"behind a pointer": {"[pointers.k]\nx = 1\n", "line 2, column 1, key pointers.k.x: unknown key"},
		"under a key of a map that is a pointer": {
			"[pointing.a]\nx = 1\n",
			"line 2, column 1, key pointing.a.x: unknown key",
		},
		"under a key no number equals": {
			"[weighed.nan]\nx = 1\n",
			"line 2, column 1, key weighed.nan.x: unknown key",
		},
		"before two keys that are one": {
			"extra = 1\n[counted.1]\n[counted.01]\n",
			"line 1, column 1, key extra: unknown key",
		},
		"after two keys that are one": {
			"[counted.1]\n[counted.01]\n[inner]\nextra = 1\n",
			"line 2, column 1, key counted.01: the same key as 1 in the map it is read into",
		},
		"under two keys that are one": {
			"[counted.1]\nx = 1\n[counted.01]\ny = 2\n",
			"line 3, column 1, key counted.01: the same key as 1 in the map it is read into",
		},
		"after a key in another case": {
			"NAME = 'x'\nextra = 1\n",
			"line 1, column 1, key NAME: unknown key: the field's key is name, and 1 other",
		},
		"before a key in another case": {
			"extra = 1\nNAME = 'x'\n",
			"line 1, column 1, key extra: unknown key, and 1 other",
		},
		"before a table into a slice": {
			"extra = 1\n[items]\n",
			"line 1, column 1, key extra: unknown key",
		},
		"after a table into a slice": {
			"[items]\n[inner]\nextra = 1\nmore = 2\n",
			"line 1, column 1, key items: a table does not fit an array",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for range walks {
				err := toml.Decode([]byte(test.input), new(cased))
				if !errors.Is(err, toml.ErrDecode) {
					t.Fatalf("Decode(%q) = %v, want an error wrapping ErrDecode", test.input, err)
				}

				if want := "TOML does not fit the value: " + test.want; err.Error() != want {
					t.Fatalf("Decode(%q):\n got %v\nwant %s", test.input, err, want)
				}
			}
		})
	}
}

// TestDecodeRefusesAKeyNoFieldTakesWhereNoEntryHoldsIt holds Decode to refusing a
// key no field takes in a list the entry of a map does not hold: the entry is not
// found again, its key a pointer or no number.
func TestDecodeRefusesAKeyNoFieldTakesWhereNoEntryHoldsIt(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ input, want string }{
		"under a key that is a pointer": {
			"[[pointing.a.items]]\nzz = 1\n",
			"line 2, column 1, key pointing.a.items.zz: unknown key",
		},
		"under a key no number equals": {
			"[[weighed.nan.items]]\nzz = 1\n",
			"line 2, column 1, key weighed.nan.items.zz: unknown key",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := toml.Decode([]byte(test.input), new(entered))
			if !errors.Is(err, toml.ErrDecode) {
				t.Fatalf("Decode(%q) = %v, want an error wrapping ErrDecode", test.input, err)
			}

			if want := "TOML does not fit the value: " + test.want; err.Error() != want {
				t.Errorf("Decode(%q):\n got %v\nwant %s", test.input, err, want)
			}
		})
	}
}

// TestDecodeReadsAKeyWhereNoFieldIsNeeded holds Decode to reading any key into a
// map and into an untyped value, and to saying what a field cannot hold before any
// key that has no field, wherever each is in the document.
func TestDecodeReadsAKeyWhereNoFieldIsNeeded(t *testing.T) {
	t.Parallel()

	var got cased
	if err := toml.Decode(
		[]byte("held.x = 1\nfree.y = 2\n[named.k]\non = true\n"),
		&got,
	); err != nil || !got.Named["k"].On ||
		len(got.Free) != 1 {
		t.Errorf("Decode = %v, %+v; want every key read", err, got)
	}

	refusal, ok := errors.AsType[*toml.Error](toml.Decode([]byte("extra = 1\nname = 1\n"), new(cased)))
	if !ok || !errors.Is(refusal, toml.ErrDecode) || refusal.Line != 2 || strings.Join(refusal.Key, ".") != "name" {
		t.Errorf("Decode = %v, want the integer of line 2 refused for the string name", refusal)
	}
}

// TestDecodeRefusesKeysNoFieldTakesInTheMemoryOfReadingThem holds a document of
// keys no field takes to what reading it costs. The decoder underneath, asked to
// refuse them, built an error for each from the whole document: for 2,000 keys in
// one table, 86 times the memory of reading them into a map, and the square of
// them in time. Memory is what is measured: it is the same on every machine.
//
//nolint:paralleltest // what the process allocates is counted, another test's included were one running.
func TestDecodeRefusesKeysNoFieldTakesInTheMemoryOfReadingThem(t *testing.T) {
	const (
		many  = 2000
		times = 10
	)

	var written strings.Builder
	for key := range many {
		written.WriteString("key" + strconv.Itoa(key) + " = 1\n")
	}

	src := []byte(written.String())

	spent := func(into any, reads bool) uint64 {
		var before, after runtime.MemStats

		runtime.ReadMemStats(&before)

		err := toml.Decode(src, into)

		runtime.ReadMemStats(&after)

		if reads != (err == nil) {
			t.Fatalf("Decode = %v; read: want %t", err, reads)
		}

		return after.TotalAlloc - before.TotalAlloc
	}

	read := spent(new(map[string]any), true)
	refused := spent(new(cased), false)

	if refused > times*read {
		t.Errorf("Decode allocated %d bytes to refuse %d keys and %d to read them, want under %d times that",
			refused, many, read, times)
	}
}
