package toml_test

import (
	"bytes"
	"encoding"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	gotoml "github.com/pelletier/go-toml/v2"

	"go.farcloser.world/toml"
	"go.farcloser.world/toml/schema"
)

type editCase struct {
	name   string
	source string
	edit   func(*toml.Document) error
	want   string
}

func runEdits(t *testing.T, cases []editCase) {
	t.Helper()

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			doc, err := toml.Parse([]byte(test.source))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}

			if err := test.edit(doc); err != nil {
				t.Fatalf("edit: %v", err)
			}

			if got := string(doc.Bytes()); got != test.want {
				t.Fatalf("edit gave\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

// TestSet holds Set to changing the bytes of the value it replaces and nothing
// else, and to writing a new key-value where its table is.
func TestSet(t *testing.T) {
	t.Parallel()

	runEdits(t, []editCase{
		{
			name:   "replaces a value, keeping the key and comments",
			source: "# above\n'name'   =   \"old\"   # trailing\nnext = 1\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("name"), "new") },
			want:   "# above\n'name'   =   \"new\"   # trailing\nnext = 1\n",
		},
		{
			name:   "replaces a value in a section",
			source: "[tools.fmt]\nversion = \"v1\"\n\n[tools.query]\nversion = \"v2\"\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("tools", "query", "version"), "v3") },
			want:   "[tools.fmt]\nversion = \"v1\"\n\n[tools.query]\nversion = \"v3\"\n",
		},
		{
			name:   "replaces a value inside an inline table",
			source: "ext = { default = \"tar.gz\", windows = \"zip\" }\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("ext", "windows"), "7z") },
			want:   "ext = { default = \"tar.gz\", windows = \"7z\" }\n",
		},
		{
			name:   "replaces an array's element",
			source: "list = [1, 2, 3]\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("list").Index(1), 20) },
			want:   "list = [1, 20, 3]\n",
		},
		{
			name:   "adds a key after the section's last",
			source: "[a]\nx = 1\n# dangling\n\n[b]\ny = 2\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("a", "z"), true) },
			want:   "[a]\nx = 1\nz = true\n# dangling\n\n[b]\ny = 2\n",
		},
		{
			name:   "adds a key to the root, above the first header",
			source: "#:schema s.json\n[a]\nx = 1\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("top"), "t") },
			want:   "#:schema s.json\ntop = \"t\"\n\n[a]\nx = 1\n",
		},
		{
			name:   "adds a key to an empty document",
			source: "",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("a", "b"), 1) },
			want:   "a.b = 1\n",
		},
		{
			name:   "adds a key to a file without a final line ending",
			source: "a = 1",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("b"), 2) },
			want:   "a = 1\nb = 2",
		},
		{
			name:   "adds a dotted key next to its siblings",
			source: "[t]\na.x = 1\nother = 2\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("t", "a", "y"), 3) },
			want:   "[t]\na.x = 1\na.y = 3\nother = 2\n",
		},
		{
			name:   "adds a key to an inline table",
			source: "ext = { default = \"tar.gz\" }\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("ext", "windows"), "zip") },
			want:   "ext = { default = \"tar.gz\", windows = \"zip\" }\n",
		},
		{
			name:   "adds a key to a multi-line inline table",
			source: "t = {\n  a = 1,\n  b = 2\n}\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("t", "c"), 3) },
			want:   "t = {\n  a = 1,\n  b = 2,\n  c = 3,\n}\n",
		},
		{
			name:   "gives a table known only by its subtables a header",
			source: "[a.b]\nx = 1\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("a", "y"), 2) },
			want:   "[a]\ny = 2\n\n[a.b]\nx = 1\n",
		},
		{
			name:   "adds a key to an array of tables' element",
			source: "[[bin]]\nname = \"a\"\n\n[[bin]]\nname = \"b\"\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("bin").Index(0).Key("path"), "x") },
			want:   "[[bin]]\nname = \"a\"\npath = \"x\"\n\n[[bin]]\nname = \"b\"\n",
		},
		{
			name:   "appends to an inline array by index",
			source: "list = [1, 2]\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("list").Index(2), 3) },
			want:   "list = [1, 2, 3]\n",
		},
		{
			name:   "writes a table inline, in the canonical spelling",
			source: "",
			edit: func(d *toml.Document) error {
				return d.Set(
					toml.Key("source"),
					map[string]any{"repository": "acme/fmt", "id": 81234567, "tag": `v"1"`},
				)
			},
			want: "source = { id = 81234567, repository = \"acme/fmt\", tag = \"v\\\"1\\\"\" }\n",
		},
		{
			name:   "writes a struct's fields in their order",
			source: "",
			edit: func(d *toml.Document) error {
				type signer struct {
					Workflow string `toml:"workflow"`
					Runners  string `toml:"runners"`
				}

				return d.Set(toml.Key("signer"), signer{Workflow: "release.yaml", Runners: "hosted"})
			},
			want: "signer = { workflow = \"release.yaml\", runners = \"hosted\" }\n",
		},
		{
			name:   "writes floats, dates and quoted keys canonically",
			source: "",
			edit: func(d *toml.Document) error {
				return d.Set(toml.Key("darwin/arm64"), map[string]any{
					"big":  1e300,
					"one":  1.0,
					"when": time.Date(1979, time.May, 27, 7, 32, 0, 0, time.UTC),
					"day":  toml.LocalDate{Year: 2020, Month: 1, Day: 2},
				})
			},
			want: "\"darwin/arm64\" = { big = 1e+300, day = 2020-01-02, one = 1.0, when = 1979-05-27T07:32:00Z }\n",
		},
		{
			name:   "breaks a long value as the canonical layout does",
			source: "",
			edit: func(d *toml.Document) error {
				return d.Set(toml.Key("material"), []string{
					"toolchain-v2.1.0.darwin-arm64.tar.gz.minisig", "toolchain-v2.1.0.linux-amd64.tar.gz.minisig",
				})
			},
			want: "material = [\n  \"toolchain-v2.1.0.darwin-arm64.tar.gz.minisig\",\n" +
				"  \"toolchain-v2.1.0.linux-amd64.tar.gz.minisig\",\n]\n",
		},
		{
			name:   "replaces a table written by dotted keys",
			source: "a.x = 1\na.y = 2\nb = 3\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("a"), map[string]any{"z": 1}) },
			want:   "b = 3\na = { z = 1 }\n",
		},
	})
}

// TestSetTable holds SetTable to writing sections where they belong, and to
// replacing a table in its place.
func TestSetTable(t *testing.T) {
	t.Parallel()

	tool := map[string]any{"source": "github:acme/jq", "version": "v1.7"}

	runEdits(t, []editCase{
		{
			name:   "adds a section after its parent's",
			source: "schema = 1\n\n[tools.fmt]\nversion = \"v1\"\n\n[tools.fmt.resolved]\nx = 1\n\n[locations]\ntmp = \"t\"\n",
			edit:   func(d *toml.Document) error { return d.SetTable(toml.Key("tools", "jq"), tool) },
			want: "schema = 1\n\n[tools.fmt]\nversion = \"v1\"\n\n[tools.fmt.resolved]\nx = 1\n\n" +
				"[tools.jq]\nsource = \"github:acme/jq\"\nversion = \"v1.7\"\n\n[locations]\ntmp = \"t\"\n",
		},
		{
			name:   "adds a section at the end",
			source: "a = 1\n",
			edit:   func(d *toml.Document) error { return d.SetTable(toml.Key("tools", "jq"), tool) },
			want:   "a = 1\n\n[tools.jq]\nsource = \"github:acme/jq\"\nversion = \"v1.7\"\n",
		},
		{
			name:   "adds a section to an empty document",
			source: "",
			edit:   func(d *toml.Document) error { return d.SetTable(toml.Key("t"), map[string]any{}) },
			want:   "[t]\n",
		},
		{
			name: "replaces a section in its place, with the tables under it",
			source: "# about fmt\n[tools.fmt]\nversion = \"v1\"\n\n[tools.fmt.resolved]\nx = 1\n\n" +
				"[tools.query]\nversion = \"v2\"\n",
			edit: func(d *toml.Document) error { return d.SetTable(toml.Key("tools", "fmt"), tool) },
			want: "[tools.fmt]\nsource = \"github:acme/jq\"\nversion = \"v1.7\"\n\n[tools.query]\nversion = \"v2\"\n",
		},
		{
			name:   "replaces an array of tables' element",
			source: "[[bin]]\nname = \"a\"\n\n[[bin]]\nname = \"b\"\n\n[[bin]]\nname = \"c\"\n",
			edit:   func(d *toml.Document) error { return d.SetTable(toml.Key("bin").Index(1), map[string]any{"name": "B"}) },
			want:   "[[bin]]\nname = \"a\"\n\n[[bin]]\nname = \"B\"\n\n[[bin]]\nname = \"c\"\n",
		},
		{
			name:   "adds a subtable inside an array of tables' element",
			source: "[[bin]]\nname = \"a\"\n\n[[bin]]\nname = \"b\"\n",
			edit: func(d *toml.Document) error {
				return d.SetTable(toml.Key("bin").Index(0).Key("env"), map[string]any{"X": "1"})
			},
			want: "[[bin]]\nname = \"a\"\n\n[bin.env]\nX = \"1\"\n\n[[bin]]\nname = \"b\"\n",
		},
		{
			name:   "rewrites a table written inline as a section",
			source: "t = { a = 1 }\nu = 2\n",
			edit:   func(d *toml.Document) error { return d.SetTable(toml.Key("t"), map[string]any{"b": 2}) },
			want:   "u = 2\n\n[t]\nb = 2\n",
		},
	})
}

func TestAppend(t *testing.T) {
	t.Parallel()

	runEdits(t, []editCase{
		{
			name:   "adds an array of tables' element after the last",
			source: "[[include]]\npath = \"a\"\n\n[[include]]\npath = \"b\"\n\n[locations]\nx = 1\n",
			edit:   func(d *toml.Document) error { return d.Append(toml.Key("include"), map[string]any{"path": "c"}) },
			want:   "[[include]]\npath = \"a\"\n\n[[include]]\npath = \"b\"\n\n[[include]]\npath = \"c\"\n\n[locations]\nx = 1\n",
		},
		{
			name:   "starts an array of tables",
			source: "a = 1\n",
			edit:   func(d *toml.Document) error { return d.Append(toml.Key("include"), map[string]any{"path": "c"}) },
			want:   "a = 1\n\n[[include]]\npath = \"c\"\n",
		},
		{
			name:   "adds to an inline array",
			source: "pass-env = [\"A\", \"B\"] # vars\n",
			edit:   func(d *toml.Document) error { return d.Append(toml.Key("pass-env"), "C") },
			want:   "pass-env = [\"A\", \"B\", \"C\"] # vars\n",
		},
		{
			name:   "adds to a multi-line array",
			source: "a = [\n  1,\n  2, # two\n]\n",
			edit:   func(d *toml.Document) error { return d.Append(toml.Key("a"), 3) },
			want:   "a = [\n  1,\n  2, # two\n  3,\n]\n",
		},
		{
			name:   "adds to an empty array",
			source: "a = []\n",
			edit:   func(d *toml.Document) error { return d.Append(toml.Key("a"), 1) },
			want:   "a = [1]\n",
		},
		{
			name:   "starts an array of values",
			source: "",
			edit:   func(d *toml.Document) error { return d.Append(toml.Key("a"), "x") },
			want:   "a = [\"x\"]\n",
		},
	})
}

func TestDelete(t *testing.T) {
	t.Parallel()

	runEdits(t, []editCase{
		{
			name:   "removes a key-value with the comments above it",
			source: "a = 1\n# about b\nb = 2 # trailing\nc = 3\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("b")) },
			want:   "a = 1\nc = 3\n",
		},
		{
			name: "removes a table's sections, and the tables under it",
			source: "[tools.fmt]\nv = 1\n\n# about query\n[tools.query]\nv = 2\n\n[tools.query.resolved]\nx = 1\n\n" +
				"[locations]\ny = 1\n",
			edit: func(d *toml.Document) error { return d.Delete(toml.Key("tools", "query")) },
			want: "[tools.fmt]\nv = 1\n\n[locations]\ny = 1\n",
		},
		{
			name:   "removes the last section without leaving a blank line",
			source: "[a]\nx = 1\n\n[b]\ny = 2\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("b")) },
			want:   "[a]\nx = 1\n",
		},
		{
			name:   "removes an array of tables' element",
			source: "[[bin]]\nn = 1\n\n[[bin]]\nn = 2\n\n[bin.env]\nx = 1\n\n[[bin]]\nn = 3\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("bin").Index(1)) },
			want:   "[[bin]]\nn = 1\n\n[[bin]]\nn = 3\n",
		},
		{
			name:   "removes every dotted key of a table",
			source: "a.x = 1\nb = 2\na.y = 3\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a")) },
			want:   "b = 2\n",
		},
		{
			name:   "removes a dotted key, the implicit table with it",
			source: "a.x = 1\nb = 2\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a", "x")) },
			want:   "b = 2\n",
		},
		{
			name:   "removes an inline table's member",
			source: "t = { a = 1, b = 2, c = 3 }\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("t", "b")) },
			want:   "t = { a = 1, c = 3 }\n",
		},
		{
			name:   "removes an inline table's last member",
			source: "t = { a = 1, b = 2 }\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("t", "b")) },
			want:   "t = { a = 1 }\n",
		},
		{
			name:   "removes an inline table's only member",
			source: "t = { a = 1 }\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("t", "a")) },
			want:   "t = {}\n",
		},
		{
			name:   "removes a multi-line array's element with its comment",
			source: "a = [\n  1,\n  # about two\n  2, # two\n  3,\n]\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a").Index(1)) },
			want:   "a = [\n  1,\n  3,\n]\n",
		},
		{
			name:   "removes the only root key above a header",
			source: "a = 1\n\n[t]\nx = 1\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a")) },
			want:   "[t]\nx = 1\n",
		},
		{
			name:   "leaves a table its header writes, empty",
			source: "[t]\nx = 1\n\n[u]\ny = 1\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("t", "x")) },
			want:   "[t]\n\n[u]\ny = 1\n",
		},
		{
			name:   "leaves an inline array, empty",
			source: "a = [1]\nb = 2\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a").Index(0)) },
			want:   "a = []\nb = 2\n",
		},
		{
			name:   "removes a table only its last dotted key wrote, under a header that stays",
			source: "[t]\nu.x = 1\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("t", "u", "x")) },
			want:   "[t]\n",
		},
		{
			name:   "removes the tables only dotted keys wrote, each left empty",
			source: "a.b.c = 1\nd = 2\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a", "b", "c")) },
			want:   "d = 2\n",
		},
		{
			name:   "removes a table only the header of a table under it wrote",
			source: "[a.b]\nc = 1\n\n[d]\ne = 1\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a", "b")) },
			want:   "[d]\ne = 1\n",
		},
		{
			name:   "keeps a table that another of its tables still writes",
			source: "[a.b]\nc = 1\n\n[a.d]\ne = 1\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a", "b")) },
			want:   "[a.d]\ne = 1\n",
		},
		{
			name:   "removes an array of tables with its last element",
			source: "[[bin]]\nn = 1\n\n[t]\nx = 1\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("bin").Index(0)) },
			want:   "[t]\nx = 1\n",
		},
		{
			name:   "removes an element below a string's line that begins as a comment does",
			source: "a = [\n  \"\"\"\n# not a comment\"\"\",\n  2,\n]\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a").Index(1)) },
			want:   "a = [\n  \"\"\"\n# not a comment\"\"\",\n]\n",
		},
		{
			name:   "removes an element with the comment lines above it, in a document of other line endings",
			source: "a = [\r\n  1,\r\n  # two\r\n  2,\r\n]\r\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a").Index(1)) },
			want:   "a = [\r\n  1,\r\n]\r\n",
		},
		{
			name:   "keeps the comment of the element before",
			source: "a = [\n  1, # one\n  # about two\n  2,\n  3,\n]\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a").Index(1)) },
			want:   "a = [\n  1, # one\n  3,\n]\n",
		},
		{
			name:   "keeps a comment a blank line sets apart",
			source: "a = [\n  1,\n\n  # apart\n\n  2,\n  3,\n]\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a").Index(1)) },
			want:   "a = [\n  1,\n\n  # apart\n\n  3,\n]\n",
		},
		{
			name:   "keeps the comment after the element before, on its line",
			source: "a = [1, # one\n  2]\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a").Index(1)) },
			want:   "a = [1 # one\n  ]\n",
		},
		{
			name:   "keeps the comment after the element before, its comma a line below",
			source: "a = [\n  1,\n  2 # two\n  , 3\n]\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a").Index(2)) },
			want:   "a = [\n  1,\n  2 # two\n   \n]\n",
		},
		{
			name:   "keeps the comment after the member of an inline table before",
			source: "x = { a = 1, # one\n  b = 2 }\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("x", "b")) },
			want:   "x = { a = 1 # one\n   }\n",
		},
		{
			name:   "keeps the comment above the element after",
			source: "a = [1,\n  # about two\n  2,\n]\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a").Index(0)) },
			want:   "a = [\n  # about two\n  2,\n]\n",
		},
		{
			name:   "keeps a comment between the elements around it",
			source: "a = [1, 2, # two\n  3]\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a").Index(1)) },
			want:   "a = [1,  # two\n  3]\n",
		},
		{
			name:   "keeps a comment between the members of an inline table that go",
			source: "x = { a.b = 1, # one\n  a.c = 2, d = 3 }\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("x", "a")) },
			want:   "x = {  # one\n  d = 3 }\n",
		},
		{
			name:   "keeps the comment below the only element",
			source: "deps = [\n  \"a\",\n  # add more here\n]\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("deps").Index(0)) },
			want:   "deps = [\n  # add more here\n]\n",
		},
		{
			name:   "keeps the comment on the bracket of the only element",
			source: "deps = [ # keep sorted\n  \"a\",\n]\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("deps").Index(0)) },
			want:   "deps = [ # keep sorted\n]\n",
		},
		{
			name:   "keeps the comment on the bracket of the only element, on the last line",
			source: "a = [ # c\n  1 ]\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("a").Index(0)) },
			want:   "a = [ # c\n   ]\n",
		},
	})
}

// BenchmarkDeleteMembers measures Delete of all but one of the members of an inline
// table, those under one dotted key. Its time for eight times as many members is the
// reading: under a hundred times as long, and some hundreds when each member that
// goes looks for the kept one among all the others.
func BenchmarkDeleteMembers(b *testing.B) {
	for _, members := range []int{250, 2000} {
		b.Run(strconv.Itoa(members), func(b *testing.B) {
			var src strings.Builder

			src.WriteString("x = { ")

			for member := range members {
				src.WriteString("a.k" + strconv.Itoa(member) + " = 1, ")
			}

			src.WriteString("b = 1 }\n")

			for b.Loop() {
				b.StopTimer()

				doc, err := toml.Parse([]byte(src.String()))
				if err != nil {
					b.Fatalf("Parse = %v", err)
				}

				b.StartTimer()

				err = doc.Delete(toml.Key("x", "a"))
				if err != nil || string(doc.Bytes()) != "x = { b = 1 }\n" {
					b.Fatalf("Delete = %v, leaving %.40q; want the one member kept", err, doc.Bytes())
				}
			}
		})
	}
}

// clocked writes itself as the date and time it embeds does, by that one's method.
type clocked struct{ *toml.LocalDateTime }

// unwritten is of a type that cannot be asked for its text. It panics by its own
// word: a fault recovered, as a read through a nil pointer is, ends a test binary
// on some Windows hosts (https://github.com/golang/go/issues/81238).
type unwritten struct{}

func (unwritten) MarshalText() ([]byte, error) { panic("unwritten") }

// unasked is of a type that cannot be asked whether it is zero.
type unasked struct{ N int }

func (unasked) IsZero() bool { panic("unasked") }

// looped holds itself and writes itself as text.
type looped struct {
	*looped

	name string
}

func (l looped) MarshalText() ([]byte, error) { return []byte(l.name), nil }

// TestSetWritesWhatWritesItselfAsTextAndHoldsItself: nothing is looked at inside a
// value that writes itself as text, which may hold itself.
func TestSetWritesWhatWritesItselfAsTextAndHoldsItself(t *testing.T) {
	t.Parallel()

	held := &looped{name: "a"}
	held.looped = held

	doc := parse(t, nil)

	if err := doc.Set(toml.Key("z"), held); err != nil || string(doc.Bytes()) != "z = \"a\"\n" {
		t.Errorf("Set = %v, writing %q, want z = \"a\"", err, doc.Bytes())
	}
}

// TestSetWritesATimeInNoZoneAtItsBounds holds an edit to writing the last time in
// no zone that the encoder writes as it is, the one of the most nanoseconds and of
// the longest precision, and one of a precision under none, which is written as
// one of none.
func TestSetWritesATimeInNoZoneAtItsBounds(t *testing.T) {
	t.Parallel()

	last := toml.LocalTime{Hour: 23, Minute: 59, Second: 59, Nanosecond: 999_999_999, Precision: 9}
	day := toml.LocalDate{Year: 2026, Month: 1, Day: 2}

	for name, tc := range map[string]struct {
		value any
		want  string
	}{
		"a time":            {last, "z = 23:59:59.999999999\n"},
		"a date-time":       {toml.LocalDateTime{LocalDate: day, LocalTime: last}, "z = 2026-01-02T23:59:59.999999999\n"},
		"a time as a key":   {map[toml.LocalTime]int{last: 1}, "z = { \"23:59:59.999999999\" = 1 }\n"},
		"a time embedded":   {struct{ toml.LocalTime }{last}, "z = \"23:59:59.999999999\"\n"},
		"a precision under": {toml.LocalTime{Hour: 1, Nanosecond: 500, Precision: -1}, "z = 01:00:00.0000005\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := parse(t, nil)

			if err := doc.Set(toml.Key("z"), tc.value); err != nil || string(doc.Bytes()) != tc.want {
				t.Errorf("Set = %v, writing %q, want %q", err, doc.Bytes(), tc.want)
			}
		})
	}
}

// texted is a text of its own making, which an edit writes as a string.
type texted string

func (t texted) MarshalText() ([]byte, error) { return []byte(t), nil }

// lines holds a text the encoder is asked to write on several lines.
type lines struct {
	//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
	Text string `toml:",multiline"`
}

// TestSetWritesEveryCharacter holds Set to the string it is given, whatever valid
// characters it is made of: the ones an escape of four digits could spell among
// them, and what looks like such an escape.
func TestSetWritesEveryCharacter(t *testing.T) {
	t.Parallel()

	for _, text := range []string{
		"a\u00ffb",
		"\u0080\u00a0\ufffd",
		"\U0001f600 caf\u00e9",
		`\u00FF`,
		`a\\u00FFb`,
		"quoted \" \\u00FF",
		"a\x00\x1f\x7f\tb",
		"line\n\\u0080",
		"ends with a backslash \\",
		`\u00F`,
	} {
		for _, value := range []any{text, texted(text), map[string]any{text: text}, []string{text}} {
			doc := parse(t, []byte("keep = 1\n"))

			if err := doc.Set(toml.Key("v"), value); err != nil {
				t.Fatalf("Set(%q as %T) = %v", text, value, err)
			}

			var read struct {
				Keep int `toml:"keep"`
				V    any `toml:"v"`
			}

			if err := doc.Decode(&read); err != nil {
				t.Fatalf("Decode after Set(%q): %v", text, err)
			}

			switch held := read.V.(type) {
			case string:
				if held != text {
					t.Errorf("Set(%q as %T) wrote %q", text, value, held)
				}
			case map[string]any:
				if held[text] != text {
					t.Errorf("Set(%q as a member) wrote %v", text, held)
				}
			case []any:
				if len(held) != 1 || held[0] != text {
					t.Errorf("Set(%q as an element) wrote %v", text, held)
				}
			default:
				t.Errorf("Set(%q as %T) wrote a %T", text, value, read.V)
			}
		}
	}
}

// TestSetWritesATimeInItsZone holds Set to the instant and the offset of a time in
// each zone TOML writes, and to leaving alone a time it is not asked to write.
func TestSetWritesATimeInItsZone(t *testing.T) {
	t.Parallel()

	odd := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.FixedZone("odd", 5*60*60+1))

	for _, offset := range []int{0, 60, -60, 5*60*60 + 30*60, -12 * 60 * 60, 14 * 60 * 60} {
		when := time.Date(2026, time.January, 2, 3, 4, 5, 600, time.FixedZone("", offset))
		doc := parse(t, []byte("keep = 1\n"))

		if err := doc.Set(toml.Key("v"), when); err != nil {
			t.Fatalf("Set(a time %d seconds from UTC) = %v", offset, err)
		}

		var read struct {
			Keep int       `toml:"keep"`
			V    time.Time `toml:"v"`
		}

		if err := doc.Decode(&read); err != nil {
			t.Fatal(err)
		}

		if _, written := read.V.Zone(); !read.V.Equal(when) || written != offset {
			t.Errorf("Set(%v) wrote %v", when, read.V)
		}
	}

	// What is not written is not looked at: a field left out, one that is not
	// exported, and what writes itself as text.
	doc := parse(t, []byte("keep = 1\n"))

	if err := doc.Set(toml.Key("v"), struct {
		Out  time.Time `toml:"-"`
		in   time.Time
		Text stamped
		N    int
	}{Out: odd, in: odd, Text: stamped{odd}, N: 1}); err != nil {
		t.Fatalf("Set = %v", err)
	}

	if got, want := string(doc.Bytes()), "keep = 1\nv = { Text = \"odd\", N = 1 }\n"; got != want {
		t.Errorf("Set wrote\n%s, want\n%s", got, want)
	}
}

// TestSetWritesAValueThatNests holds Set to writing a value that nests and ends:
// only one with no end is refused as holding itself.
func TestSetWritesAValueThatNests(t *testing.T) {
	t.Parallel()

	var nested any = 1

	for range 20 {
		inner := nested
		nested = []any{&inner}
	}

	doc := parse(t, []byte("keep = 1\n"))

	if err := doc.Set(toml.Key("v"), nested); err != nil {
		t.Fatalf("Set = %v", err)
	}

	want := "keep = 1\nv = " + strings.Repeat("[", 20) + "1" + strings.Repeat("]", 20) + "\n"
	if got := string(doc.Bytes()); got != want {
		t.Errorf("Set wrote\n%s, want\n%s", got, want)
	}
}

// TestSetLeavesOutAFieldThatIsNotSet holds Set to what a struct says by a field
// that is a nil pointer or a nil map, a key that is not there, and to writing any
// other array and table that are nil as empty ones.
func TestSetLeavesOutAFieldThatIsNotSet(t *testing.T) {
	t.Parallel()

	name := "n"

	for want, value := range map[string]any{
		`{ Age = 3 }`:             person{Age: 3},
		`{ Name = "n", Age = 3 }`: person{Name: &name, Age: 3},
		`{ In = { Age = 0 } }`:    struct{ In person }{},
		`[]`:                      []int(nil),
		`{}`:                      map[string]int(nil),
		`{ List = [] }`: struct {
			List  []*int
			Table map[string]any
		}{},
		`{ Table = {} }`: struct{ Table map[string]any }{Table: map[string]any{}},
		`{ n = {} }`:     map[string]any{"n": map[string]any(nil)},
	} {
		doc := parse(t, []byte("keep = 1\n"))

		if err := doc.Set(toml.Key("v"), value); err != nil {
			t.Fatalf("Set(%#v) = %v", value, err)
		}

		if got := string(doc.Bytes()); got != "keep = 1\nv = "+want+"\n" {
			t.Errorf("Set(%#v) wrote\n%s, want v = %s", value, got, want)
		}
	}
}

// person has a name when it is set.
type person struct {
	Name *string
	Age  int
}

// chain is a value that can hold itself.
type chain struct {
	Next *chain
	N    int
}

// nest and web are an array and a table that can hold themselves with no pointer
// between.
type (
	nest []nest
	web  map[string]web
)

// loop is a pointer that can point at itself.
type loop *loop

// stamped holds a time and writes itself as text that is not the time.
type stamped struct{ At time.Time }

func (stamped) MarshalText() ([]byte, error) { return []byte("odd"), nil }

// TestEditRefuses holds every edit to its errors, and to leaving the document as it
// was when it fails.
func TestEditRefuses(t *testing.T) {
	t.Parallel()

	const source = "name = \"n\"\nlist = [1]\nt = { a = 1 }\n\n[s]\nx = 1\n\n[[bin]]\nn = 1\n"

	// Values that hold themselves: through a pointer, as a member, as an element,
	// and a pointer to itself.
	chained := &chain{N: 1}
	chained.Next = chained

	within := map[string]any{"n": 1}
	within["self"] = within

	among := []any{1}
	among[0] = among

	var pointed loop

	pointed = &pointed

	nested := nest{nil}
	nested[0] = nested

	webbed := web{}
	webbed["self"] = webbed

	// A second past five hours from UTC: no offset TOML writes.
	odd := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.FixedZone("odd", 5*60*60+1))

	cases := []struct {
		name string
		edit func(*toml.Document) error
		want error
	}{
		{
			"a key under a string",
			func(d *toml.Document) error { return d.Set(toml.Key("name", "x"), 1) },
			toml.ErrConflict,
		},
		{
			"a key under an array",
			func(d *toml.Document) error { return d.Set(toml.Key("list", "x"), 1) },
			toml.ErrConflict,
		},
		{
			"an index under a table",
			func(d *toml.Document) error { return d.Set(toml.Key("s").Index(0), 1) },
			toml.ErrConflict,
		},
		{
			"an element past the end",
			func(d *toml.Document) error { return d.Set(toml.Key("list").Index(5), 1) },
			toml.ErrNotFound,
		},
		{
			"a section's table set as a value",
			func(d *toml.Document) error { return d.Set(toml.Key("s"), 1) },
			toml.ErrConflict,
		},
		{"a section under an inline table", func(d *toml.Document) error {
			return d.SetTable(toml.Key("t", "u"), map[string]any{})
		}, toml.ErrConflict},
		{
			"a table that is not one",
			func(d *toml.Document) error { return d.SetTable(toml.Key("u"), 1) },
			toml.ErrConflict,
		},
		{
			"a value to an array of tables",
			func(d *toml.Document) error { return d.Append(toml.Key("bin"), 1) },
			toml.ErrConflict,
		},
		{
			"appending to a string",
			func(d *toml.Document) error { return d.Append(toml.Key("name"), 1) },
			toml.ErrConflict,
		},
		{"deleting nothing", func(d *toml.Document) error { return d.Delete(toml.Key("absent")) }, toml.ErrNotFound},
		{"nil", func(d *toml.Document) error { return d.Set(toml.Key("z"), nil) }, toml.ErrValue},
		{
			"an unsigned integer past int64",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), ^uint64(0)) },
			toml.ErrValue,
		},
		{"the root", func(d *toml.Document) error { return d.Delete(toml.Path{}) }, toml.ErrConflict},
		{
			"a string that is not valid UTF-8",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), "a\xffb") },
			toml.ErrValue,
		},
		{
			"a string that ends in half a character",
			func(d *toml.Document) error { return d.Append(toml.Key("list"), "caf\xc3") },
			toml.ErrValue,
		},
		{
			"a string of several lines that is not valid UTF-8",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), "a\nb\x80") },
			toml.ErrValue,
		},
		{
			"a string written on several lines that is not valid UTF-8",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), lines{Text: "a\nb\xff"}) },
			toml.ErrValue,
		},
		{
			"a member whose key is not valid UTF-8",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), map[string]any{"k\xff": 1}) },
			toml.ErrValue,
		},
		{
			"a table with a key that is not valid UTF-8",
			func(d *toml.Document) error { return d.SetTable(toml.Key("z"), map[string]int{"\xfe": 1}) },
			toml.ErrValue,
		},
		{
			"a text that is not valid UTF-8",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), texted("a\xffb")) },
			toml.ErrValue,
		},
		{
			"a string that is not valid UTF-8 among others",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), []any{"a", []string{"b", "\xa0"}}) },
			toml.ErrValue,
		},
		{
			"a time in a zone with seconds to it",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), odd) },
			toml.ErrValue,
		},
		{
			"a time in a zone with seconds to it, pointed at",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), &odd) },
			toml.ErrValue,
		},
		{
			"a time of more nanoseconds than a second has",
			func(d *toml.Document) error {
				return d.Set(toml.Key("z"), toml.LocalTime{Hour: 1, Nanosecond: 2_000_000_000})
			},
			toml.ErrValue,
		},
		{
			"a time of nanoseconds under none",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), toml.LocalTime{Hour: 1, Nanosecond: -5}) },
			toml.ErrValue,
		},
		{
			"a time of a precision past its nanoseconds",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), toml.LocalTime{Hour: 1, Precision: 10}) },
			toml.ErrValue,
		},
		{
			"a time of one nanosecond more than a second has",
			func(d *toml.Document) error {
				return d.Set(toml.Key("z"), toml.LocalTime{Hour: 1, Nanosecond: 1_000_000_000})
			},
			toml.ErrValue,
		},
		{
			"a time of a precision past its nanoseconds, as a key",
			func(d *toml.Document) error {
				return d.Set(toml.Key("z"), map[toml.LocalTime]int{{Hour: 1, Precision: 10}: 1})
			},
			toml.ErrValue,
		},
		{
			"a date-time of a precision past its nanoseconds, as a key",
			func(d *toml.Document) error {
				return d.SetTable(
					toml.Key("z"),
					map[toml.LocalDateTime]int{{Precision: 10}: 1},
				)
			},
			toml.ErrValue,
		},
		{
			"a time of a precision past its nanoseconds, embedded",
			func(d *toml.Document) error {
				return d.Set(toml.Key("z"), struct{ toml.LocalTime }{toml.LocalTime{Hour: 1, Precision: 10}})
			},
			toml.ErrValue,
		},
		{
			"a date-time of a precision past its nanoseconds, embedded twice and pointed at",
			func(d *toml.Document) error {
				return d.Append(
					toml.Key("list"),
					struct{ clocked }{clocked{&toml.LocalDateTime{Year: 2026, Month: 1, Day: 2, Precision: 10}}},
				)
			},
			toml.ErrValue,
		},
		{
			"a date-time of a precision past its nanoseconds, in a table",
			func(d *toml.Document) error {
				return d.Set(
					toml.Key("z"),
					map[string]any{"at": []toml.LocalDateTime{{Year: 2026, Month: 1, Day: 2, Precision: 12}}},
				)
			},
			toml.ErrValue,
		},
		{
			"a time of a precision past its nanoseconds, behind an interface a struct embeds",
			func(d *toml.Document) error {
				return d.Set(
					toml.Key("z"),
					struct{ encoding.TextMarshaler }{toml.LocalTime{Hour: 1, Precision: 10}},
				)
			},
			toml.ErrValue,
		},
		{
			"a value whose method to write itself panics",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), unwritten{}) },
			toml.ErrValue,
		},
		{
			"a field left out when zero, of a type whose IsZero panics",
			func(d *toml.Document) error {
				return d.Set(toml.Key("z"), struct {
					//revive:disable-next-line:struct-tag // go-toml's own option, which revive does not know.
					At unasked `toml:",omitzero"`
				}{})
			},
			toml.ErrValue,
		},
		{
			"a date no calendar has",
			func(d *toml.Document) error {
				return d.Set(toml.Key("z"), toml.LocalDate{Year: 2026, Month: 2, Day: 30})
			},
			toml.ErrValue,
		},
		{
			"a channel",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), make(chan int)) },
			toml.ErrValue,
		},
		{
			"a table as the element past an array of tables' last",
			func(d *toml.Document) error { return d.Append(toml.Key("bin").Index(1), map[string]any{"n": 2}) },
			toml.ErrConflict,
		},
		{
			"a section as the element of an array written inline",
			func(d *toml.Document) error { return d.SetTable(toml.Key("list").Index(0), map[string]any{"n": 2}) },
			toml.ErrConflict,
		},
		{
			"a section as an element past an array's last",
			func(d *toml.Document) error { return d.SetTable(toml.Key("list").Index(1), map[string]any{"n": 2}) },
			toml.ErrNotFound,
		},
		{
			"a time in a zone with seconds to it, in an array",
			func(d *toml.Document) error { return d.Append(toml.Key("list"), []any{1, []time.Time{odd}}) },
			toml.ErrValue,
		},
		{
			"a time in a zone with seconds to it, in a table",
			func(d *toml.Document) error { return d.SetTable(toml.Key("z"), map[string]any{"at": odd}) },
			toml.ErrValue,
		},
		{
			"a time in a zone with seconds to it, in a field",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), struct{ At any }{At: [1]*time.Time{&odd}}) },
			toml.ErrValue,
		},
		{
			"a pointer to nothing",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), (*int)(nil)) },
			toml.ErrValue,
		},
		{
			"a pointer to a pointer to nothing",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), new(*int)) },
			toml.ErrValue,
		},
		{
			"a pointer to nothing as an element",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), []*int{new(int), nil}) },
			toml.ErrValue,
		},
		{
			"nil as an element",
			func(d *toml.Document) error { return d.Append(toml.Key("list"), []any{nil}) },
			toml.ErrValue,
		},
		{
			"nil as a member",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), map[string]any{"a": nil}) },
			toml.ErrValue,
		},
		{
			"a pointer to nothing as a member",
			func(d *toml.Document) error { return d.SetTable(toml.Key("z"), map[string]*int{"a": nil}) },
			toml.ErrValue,
		},
		{
			"a pointer to nothing as an element of a field",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), struct{ A [1]*int }{}) },
			toml.ErrValue,
		},
		{
			"appending a pointer to nothing",
			func(d *toml.Document) error { return d.Append(toml.Key("list"), (*string)(nil)) },
			toml.ErrValue,
		},
		{
			"a struct that holds itself",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), chained) },
			toml.ErrValue,
		},
		{
			"a table that holds itself",
			func(d *toml.Document) error { return d.SetTable(toml.Key("z"), within) },
			toml.ErrValue,
		},
		{
			"an array that holds itself",
			func(d *toml.Document) error { return d.Append(toml.Key("list"), among) },
			toml.ErrValue,
		},
		{
			"an array of its own type that holds itself",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), nested) },
			toml.ErrValue,
		},
		{
			"a table of its own type that holds itself",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), webbed) },
			toml.ErrValue,
		},
		{
			"a pointer to itself",
			func(d *toml.Document) error { return d.Set(toml.Key("z"), pointed) },
			toml.ErrValue,
		},
		{
			"a path with a key that is not valid UTF-8",
			func(d *toml.Document) error { return d.Set(toml.Key("k\xff"), 1) },
			toml.ErrValue,
		},
		{
			"a path through a key that is not valid UTF-8",
			func(d *toml.Document) error { return d.SetTable(toml.Key("s", "k\xff", "u"), map[string]any{}) },
			toml.ErrValue,
		},
		{
			"appending at a key that is not valid UTF-8",
			func(d *toml.Document) error { return d.Append(toml.Key("\xff"), 1) },
			toml.ErrValue,
		},
		{
			"deleting at a key that is not valid UTF-8",
			func(d *toml.Document) error { return d.Delete(toml.Key("\xff")) },
			toml.ErrNotFound,
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			doc, err := toml.Parse([]byte(source))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}

			if err := test.edit(doc); !errors.Is(err, test.want) {
				t.Fatalf("edit = %v, want an error wrapping %v", err, test.want)
			}

			if got := string(doc.Bytes()); got != source {
				t.Fatalf("a failed edit changed the document to\n%s", got)
			}
		})
	}
}

// TestEditWithOrder holds edits to the order asked for: a new key-value, member or
// section goes where the order puts it among its siblings, and a new table's keys
// are in the order.
func TestEditWithOrder(t *testing.T) {
	t.Parallel()

	// The root's keys and each tool's are listed, any other after them as
	// written; the tools and each one's ext are sorted; so are the keys of each
	// element of include, listed.
	with := toml.WithOrder(func(map[string]any) func(table, keys []string) []string {
		return func(table, keys []string) []string {
			switch at := strings.Join(table, "."); {
			case at == "":
				return first(keys, "schema", "platforms", "tools", "include")
			case at == "tools", strings.HasSuffix(at, ".ext"):
				return sorted(keys)
			case strings.HasPrefix(at, "tools."):
				return first(keys, "source", "version", "asset", "ext")
			case strings.HasPrefix(at, "include."):
				return first(keys, "path", "exclude")
			default:
				return keys
			}
		}
	})

	runEdits(t, []editCase{
		{
			name:   "a key-value in its place",
			source: "schema = 1\n\n[tools.fmt]\nsource = \"s\"\nasset = \"a\"\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("tools", "fmt", "version"), "v1", with) },
			want:   "schema = 1\n\n[tools.fmt]\nsource = \"s\"\nversion = \"v1\"\nasset = \"a\"\n",
		},
		{
			name:   "a root key above the others",
			source: "# the platforms\nplatforms = []\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("schema"), 1, with) },
			want:   "schema = 1\n# the platforms\nplatforms = []\n",
		},
		{
			name:   "an inline member in its place",
			source: "[tools.fmt]\next = { a = 1, c = 3 }\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("tools", "fmt", "ext", "b"), 2, with) },
			want:   "[tools.fmt]\next = { a = 1, b = 2, c = 3 }\n",
		},
		{
			name:   "a section among its siblings, its keys in order",
			source: "[tools.fmt]\nsource = \"f\"\n\n[tools.query]\nsource = \"q\"\n",
			edit: func(d *toml.Document) error {
				return d.SetTable(
					toml.Key("tools", "jq"),
					map[string]any{"version": "v1", "source": "j", "zz": 1},
					with,
				)
			},
			want: "[tools.fmt]\nsource = \"f\"\n\n[tools.jq]\nsource = \"j\"\nversion = \"v1\"\nzz = 1\n\n" +
				"[tools.query]\nsource = \"q\"\n",
		},
		{
			name:   "an inline value's keys in order",
			source: "[tools.fmt]\nsource = \"f\"\n",
			edit: func(d *toml.Document) error {
				return d.Set(
					toml.Key("tools", "fmt", "ext"),
					map[string]any{"windows": "zip", "default": "tar.gz"},
					with,
				)
			},
			want: "[tools.fmt]\nsource = \"f\"\next = { default = \"tar.gz\", windows = \"zip\" }\n",
		},
		{
			name:   "an array of tables' element, its keys in order",
			source: "[[include]]\npath = \"a\"\n",
			edit: func(d *toml.Document) error {
				return d.Append(toml.Key("include"), map[string]any{"exclude": []string{"x"}, "path": "b"}, with)
			},
			want: "[[include]]\npath = \"a\"\n\n[[include]]\npath = \"b\"\nexclude = [\"x\"]\n",
		},
	})
}

// changed returns the part of before an edit replaced, and what replaced it: what
// lies between the longest prefix and suffix the two share.
func changed(before, after string) (removed, added string) {
	prefix := 0
	for prefix < len(before) && prefix < len(after) && before[prefix] == after[prefix] {
		prefix++
	}

	suffix := 0
	for suffix < len(before)-prefix && suffix < len(after)-prefix &&
		before[len(before)-1-suffix] == after[len(after)-1-suffix] {
		suffix++
	}

	return before[prefix : len(before)-suffix], after[prefix : len(after)-suffix]
}

// TestEditRealFiles holds edits, on files shaped as real ones are (testdata/edit),
// to every byte outside the edit: setting any value changes its line only, removing
// one takes a single run of bytes away.
func TestEditRealFiles(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob(filepath.Join("testdata", "edit", "*.toml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("list the files: %v", err)
	}

	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			t.Parallel()

			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("read: %v", err)
			}

			var decoded map[string]any
			if err := gotoml.Unmarshal(source, &decoded); err != nil {
				t.Fatalf("decode: %v", err)
			}

			var all []located

			paths(decoded, toml.Path{}, &all)

			for _, found := range all {
				path := found.path
				if isContainer(found.value) {
					continue
				}

				doc := parse(t, source)
				if err := doc.Set(path, "edited"); err != nil {
					t.Fatalf("Set(%s): %v", path, err)
				}

				if old, _ := changed(string(source), string(doc.Bytes())); strings.Contains(old, "\n") {
					t.Errorf("Set(%s) changed more than its line: %q", path, old)
				}

				doc = parse(t, source)
				if err := doc.Delete(path); err != nil {
					t.Fatalf("Delete(%s): %v", path, err)
				}

				if _, added := changed(string(source), string(doc.Bytes())); added != "" {
					t.Errorf("Delete(%s) wrote %q: it must only take bytes away, in one run", path, added)
				}
			}
		})
	}
}

func parse(t *testing.T, source []byte) *toml.Document {
	t.Helper()

	doc, err := toml.Parse(source)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	return doc
}

func isContainer(value any) bool {
	switch value.(type) {
	case map[string]any, []any:
		return true
	default:
		return false
	}
}

// TestEditsAreFormatted holds a document a program writes through edits, with a
// schema, to being what Format with the schema makes of it: a file written by a
// program and the same file formatted by tomlfmt are the same bytes.
func TestEditsAreFormatted(t *testing.T) {
	t.Parallel()

	manifest, err := schema.Load(filepath.Join("testdata", "edit", "manifest.schema.json"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	with := toml.WithOrder(manifest.Order)
	doc := parse(t, nil)

	type resolved struct {
		Digest string `toml:"digest"`
		Size   int64  `toml:"size"`
	}

	edits := []func() error{
		func() error { return doc.Set(toml.Key("platforms"), []string{"darwin/arm64", "linux/amd64"}, with) },
		func() error { return doc.Set(toml.Key("schema"), 1, with) },
		func() error {
			return doc.SetTable(
				toml.Key("tools", "query"),
				map[string]any{"version": "v0.9.0", "source": "github:acme/query"},
				with,
			)
		},
		func() error {
			return doc.SetTable(toml.Key("tools", "fmt"), map[string]any{
				"provides": []string{"fmt"}, "source": "github:acme/fmt", "version": "v1.4.2",
				"ext": map[string]string{"windows": "zip", "default": "tar.gz"},
			}, with)
		},
		func() error {
			return doc.SetTable(toml.Key("tools", "fmt", "resolved"), map[string]any{
				"version":      "v1.4.2",
				"linux/amd64":  resolved{"sha256:0c9d", 5361664},
				"darwin/arm64": resolved{"sha256:4be1", 5242880},
			}, with)
		},
		func() error {
			return doc.Set(toml.Key("tools", "fmt", "asset"), "fmt_{version}_{os}_{arch}.{ext}", with)
		},
		func() error {
			return doc.Append(toml.Key("include"), map[string]any{"path": ".hermetic/base.toml"}, with)
		},
		func() error { return doc.Set(toml.Key("tools", "query", "version"), "v0.9.1", with) },
	}

	for i, apply := range edits {
		if err = apply(); err != nil {
			t.Fatalf("edit %d: %v", i, err)
		}
	}

	formatted, err := doc.Format(with)
	if err != nil {
		t.Fatalf("Format: %v", err)
	}

	if !bytes.Equal(formatted, doc.Bytes()) {
		t.Fatalf("the edited document is not formatted:\n%s\nformatted:\n%s", doc.Bytes(), formatted)
	}

	want, err := os.ReadFile(filepath.Join("testdata", "edit", "manifest.written.toml"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	if !bytes.Equal(doc.Bytes(), want) {
		t.Fatalf("the edits wrote\n%s\nwant\n%s", doc.Bytes(), want)
	}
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

// TestARefusedEditIsAnError holds a refused edit to what Error documents: its Err is
// the sentinel itself, and its Key the path, an element as its index in decimal.
func TestARefusedEditIsAnError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		edit func(*toml.Document) error
		want error
		key  string
	}{
		{
			"nothing at the path",
			func(d *toml.Document) error { return d.Set(toml.Key("list").Index(5), 1) },
			toml.ErrNotFound,
			"list.5",
		},
		{
			"a path the document does not fit",
			func(d *toml.Document) error { return d.Set(toml.Key("name", "x"), 1) },
			toml.ErrConflict,
			"name.x",
		},
		{
			"a value TOML cannot hold",
			func(d *toml.Document) error { return d.Set(toml.Key("list").Index(0), nil) },
			toml.ErrValue,
			"list.0",
		},
		{"the root", func(d *toml.Document) error { return d.Delete(toml.Path{}) }, toml.ErrConflict, ""},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			doc, err := toml.Parse([]byte("name = \"n\"\nlist = [1]\n"))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}

			refusal, ok := errors.AsType[*toml.Error](test.edit(doc))
			if !ok {
				t.Fatal("the edit gave no *Error")
			}

			if refusal.Err != test.want { //nolint:err113,errorlint // Err is documented as the sentinel itself.
				t.Errorf("Err = %v, want %v itself", refusal.Err, test.want)
			}

			if got := strings.Join(refusal.Key, "."); got != test.key {
				t.Errorf("Key = %q, want %q", got, test.key)
			}
		})
	}
}

// TestAPathIsSpelledAsTOMLSpellsKeys holds String to a path a reader can find in the
// document: a key bare where TOML takes it bare and quoted where it does not, an
// index in brackets.
func TestAPathIsSpelledAsTOMLSpellsKeys(t *testing.T) {
	t.Parallel()

	for want, path := range map[string]toml.Path{
		"":                       toml.Key(),
		"a":                      toml.Key("a"),
		"a.b-c.d_1":              toml.Key("a", "b-c", "d_1"),
		`a."b c"[3].d`:           toml.Key("a", "b c").Index(3).Key("d"),
		`""`:                     toml.Key(""),
		`"a.b"."é"`:              toml.Key("a.b", "é"),
		`"say \"hi\"\n"`:         toml.Key("say \"hi\"\n"),
		"bin[0][12]":             toml.Key("bin").Index(0).Index(12),
		"[2].a":                  toml.Key().Index(2).Key("a"),
		`tools."go.mod".version`: toml.Key("tools").Key("go.mod", "version"),
	} {
		if got := path.String(); got != want {
			t.Errorf("String() = %s, want %s", got, want)
		}
	}
}
