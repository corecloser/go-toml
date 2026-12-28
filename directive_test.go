package toml_test

import (
	"strings"
	"testing"

	"go.farcloser.world/toml"
)

// TestAnEditWritesBelowTheSchemaDirective holds each edit that writes or removes
// what is next to the directive to leaving it where it is: the directive is the
// document's, and no key's or table's comment.
func TestAnEditWritesBelowTheSchemaDirective(t *testing.T) {
	t.Parallel()

	sorted := toml.WithOrder(ascending)

	runEdits(t, []editCase{
		{
			name:   "a key, the directive under a blank line and above a header",
			source: "\n#:schema a.json\n[t]\nk = 1\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("a"), 1) },
			want:   "\n#:schema a.json\na = 1\n\n[t]\nk = 1\n",
		},
		{
			name:   "a dotted key, the directive under a blank line and above a header",
			source: "\n#:schema a.json\n[t]\nk = 1\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("x", "y"), 1) },
			want:   "\n#:schema a.json\nx.y = 1\n\n[t]\nk = 1\n",
		},
		{
			name:   "an array's first element, the directive under a blank line and above a header",
			source: "\n#:schema a.json\n[t]\nk = 1\n",
			edit:   func(d *toml.Document) error { return d.Append(toml.Key("arr"), 1) },
			want:   "\n#:schema a.json\narr = [1]\n\n[t]\nk = 1\n",
		},
		{
			name:   "a key, the directive indented under blank lines",
			source: "\n \t\n\t #:schema a.json\n[t]\nk = 1\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("a"), 1) },
			want:   "\n \t\n\t #:schema a.json\na = 1\n\n[t]\nk = 1\n",
		},
		{
			name:   "a key, the directive the whole document and its line not ended",
			source: "#:schema a.json",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("a"), 1) },
			want:   "#:schema a.json\na = 1",
		},
		{
			name:   "a key the order puts first",
			source: "#:schema a.json\nb = 1\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("a"), 1, sorted) },
			want:   "#:schema a.json\na = 1\nb = 1\n",
		},
		{
			name:   "a key the order puts first, above a key with a comment",
			source: "#:schema a.json\n# about b\nb = 1\n",
			edit:   func(d *toml.Document) error { return d.Set(toml.Key("a"), 1, sorted) },
			want:   "#:schema a.json\na = 1\n# about b\nb = 1\n",
		},
		{
			name:   "an array the order puts first",
			source: "#:schema a.json\nb = 1\n",
			edit:   func(d *toml.Document) error { return d.Append(toml.Key("a"), 1, sorted) },
			want:   "#:schema a.json\na = [1]\nb = 1\n",
		},
		{
			name:   "a table the order puts first",
			source: "#:schema a.json\n[t]\nk = 1\n",
			edit: func(d *toml.Document) error {
				return d.SetTable(toml.Key("a"), map[string]any{"v": 1}, sorted)
			},
			want: "#:schema a.json\n\n[a]\nv = 1\n\n[t]\nk = 1\n",
		},
		{
			name:   "an array of tables the order puts first",
			source: "#:schema a.json\n[t]\nk = 1\n",
			edit: func(d *toml.Document) error {
				return d.Append(toml.Key("a"), map[string]any{"v": 1}, sorted)
			},
			want: "#:schema a.json\n\n[[a]]\nv = 1\n\n[t]\nk = 1\n",
		},
		{
			name:   "the first table written anew",
			source: "#:schema a.json\n[t]\nk = 1\n",
			edit:   func(d *toml.Document) error { return d.SetTable(toml.Key("t"), map[string]any{"v": 2}) },
			want:   "#:schema a.json\n[t]\nv = 2\n",
		},
		{
			name:   "the first key removed",
			source: "#:schema a.json\nb = 1\nc = 2\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("b")) },
			want:   "#:schema a.json\nc = 2\n",
		},
		{
			name:   "the first key removed with the comment above it",
			source: "#:schema a.json\n# about b\nb = 1\nc = 2\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("b")) },
			want:   "#:schema a.json\nc = 2\n",
		},
		{
			name:   "the only key removed",
			source: "#:schema a.json\nb = 1\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("b")) },
			want:   "#:schema a.json\n",
		},
		{
			name:   "the first table removed",
			source: "#:schema a.json\n[t]\nk = 1\n\n[u]\nk = 2\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("t")) },
			want:   "#:schema a.json\n[u]\nk = 2\n",
		},
		{
			name:   "the first table removed with the comment above it",
			source: "#:schema a.json\n# about t\n[t]\nk = 1\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("t")) },
			want:   "#:schema a.json\n",
		},
		{
			name:   "the first array of tables removed, the directive under a blank line",
			source: "\n#:schema a.json\n[[list]]\nn = 1\n",
			edit:   func(d *toml.Document) error { return d.Delete(toml.Key("list")) },
			want:   "\n#:schema a.json\n",
		},
	})
}

// TestSchemaDirective holds the directive to the document's first line that is not
// blank, wherever on it, and to its exact spelling.
func TestSchemaDirective(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"#:schema ./a.json\n":               "./a.json",
		"#:schema  a b.json  \n":            "a b.json",
		"#:schema\n":                        "",
		"#:schemata a.json\n":               "",
		"a = 1\n#:schema a.json\n":          "",
		" #:schema a.json\n":                "a.json",
		"\n#:schema a.json\n":               "a.json",
		"\n \t\n\t #:schema a.json":         "a.json",
		"\r\n#:schema a.json\r\n":           "a.json",
		"# a banner\n#:schema a.json\n":     "",
		"\n# a banner\n\n#:schema a.json\n": "",
		"[t]\n#:schema a.json\n":            "",
		"\n":                                "",
		"":                                  "",
	}

	for source, want := range cases {
		doc, err := toml.Parse([]byte(source))
		if err != nil {
			t.Fatalf("Parse(%q): %v", source, err)
		}

		if got, ok := doc.SchemaDirective(); got != want || ok != (want != "") {
			t.Errorf("SchemaDirective of %q = %q, %t, want %q", source, got, ok, want)
		}

		// Formatting neither makes a directive of a line that was none, nor
		// unmakes one.
		formatted, err := doc.Format()
		if err != nil {
			t.Fatalf("Format(%q): %v", source, err)
		}

		again, err := toml.Parse(formatted)
		if err != nil {
			t.Fatalf("Parse(%q): %v", formatted, err)
		}

		if got, _ := again.SchemaDirective(); got != want {
			t.Errorf("SchemaDirective of %q formatted, %q, = %q, want %q", source, formatted, got, want)
		}
	}
}

// TestNoEditDisplacesTheSchemaDirective holds every edit, of every shape of
// document that has a directive, to leaving the document's lines down to the
// directive's as they were: the schema it names is still named, on the same line.
func TestNoEditDisplacesTheSchemaDirective(t *testing.T) {
	t.Parallel()

	sorted := toml.WithOrder(ascending)
	table := map[string]any{"v": 1}

	edits := map[string]func(*toml.Document) error{
		"set a key":                 func(d *toml.Document) error { return d.Set(toml.Key("a"), 1) },
		"set a key, sorted":         func(d *toml.Document) error { return d.Set(toml.Key("a"), 1, sorted) },
		"set the first key":         func(d *toml.Document) error { return d.Set(toml.Key("b"), 2) },
		"set a dotted key":          func(d *toml.Document) error { return d.Set(toml.Key("a", "y"), 1) },
		"set a dotted key, sorted":  func(d *toml.Document) error { return d.Set(toml.Key("a", "y"), 1, sorted) },
		"set a table":               func(d *toml.Document) error { return d.SetTable(toml.Key("a"), table) },
		"set a table, sorted":       func(d *toml.Document) error { return d.SetTable(toml.Key("a"), table, sorted) },
		"set the first table":       func(d *toml.Document) error { return d.SetTable(toml.Key("t"), table) },
		"append a value":            func(d *toml.Document) error { return d.Append(toml.Key("a"), 1) },
		"append a value, sorted":    func(d *toml.Document) error { return d.Append(toml.Key("a"), 1, sorted) },
		"append a table":            func(d *toml.Document) error { return d.Append(toml.Key("a"), table) },
		"append a table, sorted":    func(d *toml.Document) error { return d.Append(toml.Key("a"), table, sorted) },
		"append to the first array": func(d *toml.Document) error { return d.Append(toml.Key("list"), map[string]any{"n": 2}) },
		"delete the first key":      func(d *toml.Document) error { return d.Delete(toml.Key("b")) },
		"delete the first table":    func(d *toml.Document) error { return d.Delete(toml.Key("t")) },
		"delete the first array":    func(d *toml.Document) error { return d.Delete(toml.Key("list")) },
	}

	for _, above := range []string{"", "\n", "\n \t\n", "\r\n"} {
		for _, directive := range []string{"#:schema a.json", "\t #:schema  a.json "} {
			for _, below := range []string{
				"",
				"\n",
				"\nb = 1\nc = 2\n",
				"\n# about b\nb = 1\n",
				"\n\nb = 1\n\n[t]\nk = 1\n",
				"\n[t]\nk = 1\n\n[u]\nk = 2\n",
				"\n# about t\n[t]\nk = 1\n",
				"\n[[list]]\nn = 1\n",
				"\n# about the list\n[[list]]\nn = 1\n\n[[list]]\nn = 3",
			} {
				kept, source := above+directive, above+directive+below

				for name, edit := range edits {
					doc, err := toml.Parse([]byte(source))
					if err != nil {
						t.Fatalf("Parse(%q): %v", source, err)
					}

					// An edit that finds nothing to do says so, and that is
					// held to the same: the document as it was.
					failed := edit(doc)
					got := string(doc.Bytes())

					if !strings.HasPrefix(got, kept) ||
						(len(got) > len(kept) && got[len(kept)] != '\n' && got[len(kept)] != '\r') {
						t.Errorf("%s (%v) on %q gives %q: the lines down to the directive are not as they were",
							name, failed, source, got)
					}

					for where, read := range map[string]*toml.Document{"edited": doc, "read anew": reparsed(t, got)} {
						if location, ok := read.SchemaDirective(); !ok || location != "a.json" {
							t.Errorf("%s (%v) on %q gives %q: the document %s names %q, %v",
								name, failed, source, got, where, location, ok)
						}
					}
				}
			}
		}
	}
}

func reparsed(t *testing.T, source string) *toml.Document {
	t.Helper()

	doc, err := toml.Parse([]byte(source))
	if err != nil {
		t.Fatalf("Parse(%q): %v", source, err)
	}

	return doc
}
