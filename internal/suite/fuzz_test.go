package suite_test

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	gotoml "github.com/pelletier/go-toml/v2"
	tomltest "github.com/toml-lang/toml-test/v2"

	"go.farcloser.world/toml"
	"go.farcloser.world/toml/schema"
)

// seed adds every TOML case of toml-test to the corpus.
func seed(f *testing.F) {
	f.Helper()

	cases := tomltest.TestCases()

	err := fs.WalkDir(cases, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".toml") || strings.HasPrefix(path, "encoder") {
			return err
		}

		data, err := fs.ReadFile(cases, path)
		if err == nil {
			f.Add(data)
		}

		return err
	})
	if err != nil {
		f.Fatalf("seed the corpus from toml-test: %v", err)
	}
}

// FuzzParse holds the parser to the decoder it delegates validity to: a document the
// decoder accepts parses, and a parsed document's bytes are its input.
func FuzzParse(f *testing.F) {
	seed(f)

	f.Fuzz(func(t *testing.T, input []byte) {
		var reference map[string]any

		accepted := gotoml.Unmarshal(input, &reference) == nil

		doc, err := toml.Parse(input)
		if accepted != (err == nil) {
			t.Fatalf("go-toml accepted %t, Parse returned %v, for %q", accepted, err, input)
		}

		if err == nil && !bytes.Equal(doc.Bytes(), input) {
			t.Fatalf("the round trip changed the document:\n%q\nbecame\n%q", input, doc.Bytes())
		}
	})
}

// fuzzSchema orders every table's keys, descending, and wants every value a table:
// it reorders what is written in order, and every other value breaks it.
func fuzzSchema(f *testing.F) *schema.Schema {
	f.Helper()

	loaded, err := schema.Load(filepath.Join("testdata", "fuzz.schema.json"))
	if err != nil {
		f.Fatalf("Load: %v", err)
	}

	return loaded
}

// FuzzFormat holds Format, on every document go-toml accepts, with and without a
// schema ordering keys, to succeeding (Format checks the meaning is unchanged) and
// to being idempotent.
func FuzzFormat(f *testing.F) {
	seed(f)

	against := fuzzSchema(f)

	f.Fuzz(func(t *testing.T, input []byte) {
		doc, err := toml.Parse(input)
		if err != nil {
			return
		}

		for _, opts := range [][]toml.Option{nil, {toml.WithOrder(against.Order)}} {
			once, err := doc.Format(opts...)
			if err != nil {
				t.Fatalf("Format(%q) with %d options: %v", input, len(opts), err)
			}

			again, err := toml.Parse(once)
			if err != nil {
				t.Fatalf("Parse of the formatted %q: %v", once, err)
			}

			twice, err := again.Format(opts...)
			if err != nil {
				t.Fatalf("Format of the formatted %q: %v", once, err)
			}

			if !bytes.Equal(once, twice) {
				t.Fatalf("Format with %d options is not idempotent on %q:\n%q\nthen\n%q", len(opts), input, once, twice)
			}
		}
	})
}

// FuzzValidate holds Validate, on every document go-toml accepts, to placing each
// violation in the document: every value that is not a table breaks the schema.
func FuzzValidate(f *testing.F) {
	seed(f)

	against := fuzzSchema(f)

	f.Fuzz(func(t *testing.T, input []byte) {
		doc, err := toml.Parse(input)
		if err != nil {
			return
		}

		err = against.Validate(doc)
		if err == nil {
			return
		}

		violations, ok := errors.AsType[schema.Violations](err)
		if !ok {
			t.Fatalf("Validate(%q) = %v, want violations", input, err)
		}

		lines := bytes.Count(input, []byte("\n")) + 1

		for _, violation := range violations {
			if violation.Line < 1 || violation.Line > lines || violation.Column < 1 {
				t.Fatalf("Validate(%q) placed %v outside the document", input, violation)
			}
		}
	})
}

// located is a value of a decoded document and its path.
type located struct {
	path  toml.Path
	value any
}

// paths returns every value a decoded document holds, tables and arrays included,
// the root left out.
func paths(value any, at toml.Path, into *[]located) {
	switch container := value.(type) {
	case map[string]any:
		for key, member := range container {
			*into = append(*into, located{path: at.Key(key), value: member})
			paths(member, at.Key(key), into)
		}
	case []any:
		for i, element := range container {
			*into = append(*into, located{path: at.Index(i), value: element})
			paths(element, at.Index(i), into)
		}
	}
}

// FuzzEdit holds every edit, on every value of every document go-toml accepts, to
// succeeding or to refusing what the document's shape does not allow: never to an
// internal error, which is an edit whose result does not mean what the edit says
// (each edit checks it).
func FuzzEdit(f *testing.F) {
	seed(f)

	f.Fuzz(func(t *testing.T, input []byte) {
		var decoded map[string]any
		if gotoml.Unmarshal(input, &decoded) != nil {
			return
		}

		var all []located

		paths(decoded, toml.Path{}, &all)

		if len(all) > 64 {
			all = all[:64]
		}

		all = append(all, located{path: toml.Key("fuzz-new")})

		edits := map[string]func(*toml.Document, toml.Path) error{
			"Set":      func(d *toml.Document, p toml.Path) error { return d.Set(p, "fuzz") },
			"SetTable": func(d *toml.Document, p toml.Path) error { return d.SetTable(p, map[string]any{"k": 1}) },
			"Append":   func(d *toml.Document, p toml.Path) error { return d.Append(p, map[string]any{"k": 1}) },
			"Delete":   func(d *toml.Document, p toml.Path) error { return d.Delete(p) },
			"Set new":  func(d *toml.Document, p toml.Path) error { return d.Set(p.Key("fuzz-key"), 1) },
		}

		for _, found := range all {
			path := found.path

			for name, apply := range edits {
				doc, err := toml.Parse(input)
				if err != nil {
					t.Fatalf("Parse(%q): %v", input, err)
				}

				if err := apply(doc, path); errors.Is(err, toml.ErrInternal) {
					t.Fatalf("%s(%s) on %q: %v", name, path, input, err)
				}
			}
		}
	})
}

// digits is what FuzzDecode reads into. No key of it holds a letter, so a key is a
// field's in one spelling only: the decoder's own match, which is blind to case,
// and Decode's, which is not, then take the same keys.
type digits struct {
	shadowed

	One   bool              `toml:"1"`
	Two   *digits           `toml:"2"`
	Three []digits          `toml:"3"`
	Four  map[string]digits `toml:"4"`
	Five  any               `toml:"5"`
	Six   [2]string         `toml:"6"`
	Seven time.Time         `toml:"7"`
	Eight map[int]*digits   `toml:"8"`
}

// shadowed is embedded in digits, which has a field of the key of one of its own.
type shadowed struct {
	One  int    `toml:"1"`
	Nine string `toml:"9"`
}

// repeats tells whether two keys of a table in read, a document digits is read
// from, are one key of the map of digits the table is read into. What key of the
// map a key is, is asked of the decoder, never of Decode.
func repeats(read any) bool {
	table, ok := read.(map[string]any)
	if !ok {
		return false
	}

	for key, value := range table {
		var found bool

		switch key {
		case "2":
			found = repeats(value)
		case "3":
			elements, listed := value.([]any)
			found = listed && slices.ContainsFunc(elements, repeats)
		case "4":
			found = repeatsUnder(value, false)
		case "8":
			found = repeatsUnder(value, true)
		}

		if found {
			return true
		}
	}

	return false
}

// repeatsUnder tells the same of the tables of digits that value, a table, holds
// under its keys, and of those keys when the map they are read into is keyed by an
// integer.
func repeatsUnder(value any, numbered bool) bool {
	table, ok := value.(map[string]any)
	if !ok {
		return false
	}

	entries := map[int]bool{}

	for name, member := range table {
		if entry, read := entryOf(name); numbered && read {
			if entries[entry] {
				return true
			}

			entries[entry] = true
		}

		if repeats(member) {
			return true
		}
	}

	return false
}

// entryOf returns the key of a map keyed by an integer that the decoder reads the
// key name of a table into, when it reads it.
func entryOf(name string) (int, bool) {
	document, err := gotoml.Marshal(map[string]bool{name: true})
	if err != nil {
		return 0, false
	}

	var entries map[int]bool
	if err := gotoml.Unmarshal(document, &entries); err != nil {
		return 0, false
	}

	for entry := range entries {
		return entry, true
	}

	return 0, false
}

// own returns what Decode refuses of its own, that the decoder lets through: the words
// each such refusal starts with. TestEveryRefusalOfDecodesOwnIsListed holds it to
// Decode's source.
func own() []string {
	return []string{
		"a table does not fit an array",
		"a table does not fit a date or a time",
		"a table does not fit a value read from a text",
		"an array of ",
		"a local ",
	}
}

// The refusals FuzzDecode takes for Decode's own are all of them: each one the
// source of Decode words is in own, or is the one of two keys that are one key of a
// map, which FuzzDecode holds to the decoder. One refusal has its words made
// elsewhere, the unknown key's, which FuzzDecode holds to the strict decoder: a
// second is one to look at, and fails here.
func TestEveryRefusalOfDecodesOwnIsListed(t *testing.T) {
	t.Parallel()

	source, err := parser.ParseFile(
		token.NewFileSet(), filepath.Join("..", "..", "exact.go"), nil, parser.SkipObjectResolution,
	)
	if err != nil {
		t.Fatal(err)
	}

	var worded, passed int

	ast.Inspect(source, func(node ast.Node) bool {
		call, isCall := node.(*ast.CallExpr)
		if !isCall || len(call.Args) != 1 {
			return true
		}

		if method, isMethod := call.Fun.(*ast.SelectorExpr); !isMethod || method.Sel.Name != "refuse" {
			return true
		}

		// The words a refusal starts with: the leftmost of what is joined.
		said := call.Args[0]

		for {
			sum, isSum := said.(*ast.BinaryExpr)
			if !isSum {
				break
			}

			said = sum.X
		}

		literal, isLiteral := said.(*ast.BasicLit)
		if !isLiteral {
			passed++

			return true
		}

		words, err := strconv.Unquote(literal.Value)
		if err != nil {
			t.Fatalf("a refusal of %s: %v", literal.Value, err)
		}

		worded++

		if !strings.HasPrefix(words, "the same key as ") &&
			!slices.ContainsFunc(own(), func(prefix string) bool { return strings.HasPrefix(words, prefix) }) {
			t.Errorf("Decode refuses with %q, which FuzzDecode does not take for a refusal of its own", words)
		}

		return true
	})

	if worded == 0 || passed != 1 {
		t.Fatalf("exact.go words %d refusals and passes %d on, want some and 1", worded, passed)
	}
}

// FuzzDecode holds Decode to the decoder's own strict mode, which it does not use,
// on what a key with no field is: Decode refuses a document for an unknown key
// when, and only when, the strict decoder does, unless it refuses it first for what
// that decoder lets through. Of those refusals, the one of two keys that are one
// key of a map is held to the decoder too: Decode makes it when, and only when, the
// decoder reads two keys of a table into one key of the map.
func FuzzDecode(f *testing.F) {
	seed(f)

	for _, document := range []string{
		"1 = true\n6 = ['a', 'b']\n7 = 1979-05-27T07:32:00Z\n9 = 'x'\n[2]\n1 = false\n[[3]]\n9 = 'y'\n" +
			"[4.k]\n1 = true\n[8.1]\n1 = true\n[5]\nx = 1\n",
		"0 = 1\n[2]\n0 = 1\n[2.0]\n[[3]]\n0.0 = 1\n[4.k]\n0 = { 1 = 1 }\n",
		"2 = { 1 = true, 0 = 1 }\n3 = [{ 0 = 1 }, { 1 = true }]\n",
		"[3]\n1 = true\n",
		"6 = ['a', 'b', 'c']\n0 = 1\n",
		"0 = 1\n7 = 1979-05-27\n",
		"1 = 1\n0 = 1\n",
		"[8.1]\n3 = [{}, {}, { 0 = 1 }]\n[8.01]\n3 = [{}]\n",
		"[8.1]\n5 = { 0 = 1 }\n[8.01]\n5 = [1, 2]\n",
		"[8.1]\n5 = 1979-05-27\n[8.01]\n5 = 1979-05-27T07:32:00Z\n",
		"[8.1]\n0 = 1\n[8.\"+1\"]\n[2.8.7]\n[2.8.07]\n",
		"3 = [{ 8 = { 1 = {}, 2 = {} } }, { 8 = { 0 = {}, -0 = {} } }]\n",
		"[4.k.8.1]\n[4.k.8.01]\n[8.2.8.3]\n",
		"[8.1.8.2]\n[8.2.8.1]\n[5.8.1]\n[5.8.01]\n",
		"7={}",
	} {
		f.Add([]byte(document))
	}

	f.Fuzz(func(t *testing.T, input []byte) {
		var read map[string]any
		if err := gotoml.Unmarshal(input, &read); err != nil {
			read = nil
		}

		// The second is read as the document is, into no map keyed by an integer.
		for at, fresh := range []func() any{
			func() any { return new(digits) },
			func() any { held := any(new(digits)); return &held },
		} {
			again := at == 0 && repeats(read)

			strict := gotoml.NewDecoder(bytes.NewReader(input))
			strict.DisallowUnknownFields()

			want := strict.Decode(fresh())
			_, missing := errors.AsType[*gotoml.StrictMissingError](want)

			err := toml.Decode(input, fresh())
			if errors.Is(err, toml.ErrInvalid) {
				continue
			}

			var said string
			if refusal, ok := errors.AsType[*toml.Error](err); ok {
				said = refusal.Msg
			}

			unknown := strings.HasPrefix(said, "unknown key")
			same := strings.HasPrefix(said, "the same key as ")
			ours := same ||
				slices.ContainsFunc(own(), func(prefix string) bool { return strings.HasPrefix(said, prefix) })

			switch {
			case same && !again:
				t.Fatalf(
					"Decode refuses %q with %v, the decoder reads no two keys of it into one key of a map",
					input,
					err,
				)
			case again && err == nil:
				t.Fatalf("the decoder reads two keys of %q into one key of a map, Decode reads it", input)
			case want != nil && err == nil:
				t.Fatalf("the strict decoder refuses %q with %v, Decode reads it", input, want)
			case want == nil && err != nil && !ours:
				t.Fatalf("the strict decoder reads %q, Decode refuses it with %v", input, err)
			case missing != unknown && !ours:
				t.Fatalf("an unknown key in %q: the strict decoder says %v, Decode says %v", input, want, err)
			}
		}
	})
}
