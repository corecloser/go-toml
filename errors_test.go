package toml_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.farcloser.world/toml"
	"go.farcloser.world/toml/schema"
)

// fitted is what the documents of these tests are decoded into: they fit it
// but for the key each is about.
type fitted struct {
	Name string    `toml:"name"`
	Sub  fittedSub `toml:"sub"`
}

type fittedSub struct {
	A int `toml:"a"`
}

// An error's text is one line, whatever the document names its keys: a key
// that is not a bare key is quoted, and the document's own line break does not
// end the line.
func TestAnErrorIsOneLineWhateverTheDocumentHolds(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		src  string
		key  []string
		want string
	}{
		"a key with a line break that has no field": {
			"\"x\\nallowed: /elsewhere\" = 1\n",
			[]string{"x\nallowed: /elsewhere"},
			`TOML does not fit the value: line 1, column 1, key "x\nallowed: /elsewhere": unknown key`,
		},
		"a key that drives a terminal": {
			"\"x\\u001B[31mred\" = 1\n",
			[]string{"x\x1b[31mred"},
			`TOML does not fit the value: line 1, column 1, key "x\x1b[31mred": unknown key`,
		},
		"a key with a line separator and a change of direction": {
			"\"x\\u2028y\\u202Ez\" = 1\n",
			[]string{"x\u2028y\u202ez"},
			`TOML does not fit the value: line 1, column 1, key "x\u2028y\u202ez": unknown key`,
		},
		"a key said twice": {
			"\"a\\nb\" = 1\n\"a\\nb\" = 2\n",
			[]string{"a\nb"},
			`invalid TOML: line 2, column 1, key "a\nb": key a\nb is already defined`,
		},
		"a table over a value": {
			"\"a\\nb\" = 1\n[\"a\\nb\"]\nc = 1\n",
			[]string{"a\nb"},
			`invalid TOML: line 2, column 2, key "a\nb": key a\nb should be a table, not a value`,
		},
		"a part of a dotted key": {
			"sub.\"q\\nr\".z = 1\n",
			[]string{"sub", "q\nr"},
			`TOML does not fit the value: line 1, column 5, key sub."q\nr": unknown key`,
		},
		"a key with a dot in it, which is not two": {
			"\"a.b\" = 1\n",
			[]string{"a.b"},
			`TOML does not fit the value: line 1, column 1, key "a.b": unknown key`,
		},
		"an empty key": {
			"\"\" = 1\n",
			[]string{""},
			`TOML does not fit the value: line 1, column 1, key "": unknown key`,
		},
		"bare keys, as they were": {
			"sub.b-c_1 = 1\n",
			[]string{"sub", "b-c_1"},
			`TOML does not fit the value: line 1, column 5, key sub.b-c_1: unknown key`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var into fitted

			err := toml.Decode([]byte(test.src), &into)

			located, ok := errors.AsType[*toml.Error](err)
			if !ok {
				t.Fatalf("got %v, want an Error", err)
			}

			if got := err.Error(); got != test.want {
				t.Errorf("the text:\n got %s\nwant %s", got, test.want)
			}

			// The key itself is the document's, as it is.
			if strings.Join(located.Key, "\x00") != strings.Join(test.key, "\x00") {
				t.Errorf("the key: got %q, want %q", located.Key, test.key)
			}
		})
	}
}

// Each violation of a schema is one line, the key and the value it quotes
// being the document's.
func TestAViolationIsOneLineWhateverTheDocumentHolds(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "schema.json")

	if err := os.WriteFile(path, []byte(`{
		"type": "object",
		"properties": {"n": {"type": "object", "additionalProperties": false}},
		"additionalProperties": {"type": "string", "pattern": "^[a-z]+$"}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}

	against, err := schema.Load(path)
	if err != nil {
		t.Fatal(err)
	}

	doc, err := toml.Parse([]byte("\"k\\nallowed\" = 1\n\"v\" = \"UP\\u2028PER\"\n[n]\n\"z\\nq\" = 1\n"))
	if err != nil {
		t.Fatal(err)
	}

	const want = `does not match the schema: line 1, column 1, key "k\nallowed": got number, want string
does not match the schema: line 2, column 1, key v: 'UP\u2028PER' does not match pattern '^[a-z]+$'
does not match the schema: line 4, column 1, key n."z\nq": not allowed: the schema has no property for it`

	if got := against.Validate(doc); got == nil || got.Error() != want {
		t.Errorf("got\n%v\nwant\n%s", got, want)
	}
}

// Whatever character a key or a message holds, the text is of characters that
// print, and no error an edit or a caller makes is another matter.
func TestAnErrorPrintsWhateverCharacterItHolds(t *testing.T) {
	t.Parallel()

	for char := rune(0); char <= 0x2FFFF; char++ {
		held := "a" + string(char) + "b"

		text := (&toml.Error{Err: toml.ErrDecode, Line: 1, Column: 1, Key: []string{"k", held}, Msg: held}).Error()

		for _, written := range text {
			if !strconv.IsPrint(written) {
				t.Fatalf("with %U: %q is written", char, written)
			}
		}
	}

	// Bytes that are no UTF-8, which no document holds and a caller's key may.
	text := (&toml.Error{Err: toml.ErrDecode, Key: []string{"a\xffb"}, Msg: "a\xffb"}).Error()
	if want := `TOML does not fit the value, key "a\xffb": a` + "\ufffd" + `b`; text != want {
		t.Errorf("got %s, want %s", text, want)
	}
}

// An edit names the key the caller gave it the same way.
func TestAnEditsErrorIsOneLine(t *testing.T) {
	t.Parallel()

	doc, err := toml.Parse([]byte("a = 1\n"))
	if err != nil {
		t.Fatal(err)
	}

	err = doc.Delete(toml.Key("no\nsuch", "key"))
	if err == nil || strings.ContainsRune(err.Error(), '\n') || !strings.Contains(err.Error(), `key "no\nsuch".key: `) {
		t.Errorf("got %v", err)
	}
}
