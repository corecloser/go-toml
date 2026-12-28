package toml_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.farcloser.world/toml"
)

// formatted parses input, formats it, and checks the result is a fixed point.
func formatted(t *testing.T, input []byte) []byte {
	t.Helper()

	doc, err := toml.Parse(input)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	once, err := doc.Format()
	if err != nil {
		t.Fatalf("Format: %v\ninput:\n%s", err, input)
	}

	again, err := toml.Parse(once)
	if err != nil {
		t.Fatalf("Parse of the formatted document: %v\nformatted:\n%s", err, once)
	}

	twice, err := again.Format()
	if err != nil {
		t.Fatalf("Format of the formatted document: %v", err)
	}

	if !bytes.Equal(once, twice) {
		t.Fatalf("Format is not idempotent:\nonce:\n%s\ntwice:\n%s", once, twice)
	}

	return once
}

// TestFormatGolden holds each layout rule to an input and the output it must give, in
// testdata/format: <name>.toml formats to <name>.formatted.toml.
func TestFormatGolden(t *testing.T) {
	t.Parallel()

	inputs, err := filepath.Glob(filepath.Join("testdata", "format", "*.toml"))
	if err != nil {
		t.Fatalf("list the golden files: %v", err)
	}

	for _, input := range inputs {
		if strings.HasSuffix(input, ".formatted.toml") {
			continue
		}

		name := strings.TrimSuffix(filepath.Base(input), ".toml")

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			source, err := os.ReadFile(input)
			if err != nil {
				t.Fatalf("read: %v", err)
			}

			want, err := os.ReadFile(strings.TrimSuffix(input, ".toml") + ".formatted.toml")
			if err != nil {
				t.Fatalf("read the expected output: %v", err)
			}

			if got := formatted(t, source); !bytes.Equal(got, want) {
				t.Fatalf("Format:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// TestFormatWhitespace covers what golden files cannot hold without an editor or a
// linter undoing it: tabs, trailing spaces, CRLF line endings, and the end of input.
func TestFormatWhitespace(t *testing.T) {
	t.Parallel()

	cases := map[string]struct{ input, want string }{
		"empty":                  {"", ""},
		"blank lines only":       {"\n\n\n", ""},
		"only a comment":         {"# c", "# c\n"},
		"final newline added":    {"a = 1", "a = 1\n"},
		"trailing blank lines":   {"a = 1\n\n\n", "a = 1\n"},
		"tabs":                   {"\ta\t=\t1\t#\tc\n", "a = 1 #\tc\n"},
		"trailing spaces":        {"a = 1   \n[t]   \n", "a = 1\n\n[t]\n"},
		"crlf":                   {"a = 1\r\n# c\r\n[t]\r\n", "a = 1\n\n# c\n[t]\n"},
		"crlf in a string, kept": {"a = \"\"\"x\r\ny\"\"\"\r\n", "a = \"\"\"x\r\ny\"\"\"\n"},
		"blank lines of spaces and tabs in an array": {
			"a = [\n  1,\n \t \n\t\n  2,\n]\n",
			"a = [\n  1,\n\n  2,\n]\n",
		},
		"blank lines in an inline table, crlf": {
			"a = {\r\nb = 1,\r\n\r\n\r\nc = 2,\r\n}\r\n",
			"a = {\n  b = 1,\n\n  c = 2,\n}\n",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := string(formatted(t, []byte(tc.input))); got != tc.want {
				t.Fatalf("Format(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestFormatEndsAComment holds a comment to ending at its last character that is
// neither a space nor a tab, wherever the comment stands, a tab before that
// character kept, and the schema directive to reading the same once formatted.
func TestFormatEndsAComment(t *testing.T) {
	t.Parallel()

	cases := map[string]struct{ input, want string }{
		"a line of its own":      {"# c \t \na = 1\n", "# c\na = 1\n"},
		"trailing a key-value":   {"a = 1 # c   \n", "a = 1 # c\n"},
		"trailing a header":      {"[t] # c\t\n", "[t] # c\n"},
		"the last line, open":    {"a = 1\n# c  ", "a = 1\n# c\n"},
		"crlf":                   {"# c \r\na = 1 # d\t\r\n", "# c\na = 1 # d\n"},
		"blanks only":            {"#  \n# \t\na = 1 #\t\n", "#\n#\na = 1 #\n"},
		"a tab inside, kept":     {"#\ta\tb\t\n", "#\ta\tb\n"},
		"other spaces, kept":     {"# c\u00a0\n# d\u3000 \n", "# c\u00a0\n# d\u3000\n"},
		"in a collection":        {"a = [ # c \n  1, # d\t\n  # e  \n]\n", "a = [ # c\n  1, # d\n  # e\n]\n"},
		"in an inline table":     {"a = { # c \n  b = 1, # d \n}\n", "a = { # c\n  b = 1, # d\n}\n"},
		"a directive":            {"#:schema a.json \t\na = 1\n", "#:schema a.json\na = 1\n"},
		"a directive, by a tab":  {"#:schema\ta b.json\t\n", "#:schema\ta b.json\n"},
		"a directive of no name": {"#:schema \t\na = 1\n", "#:schema\na = 1\n"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := formatted(t, []byte(tc.input))
			if string(got) != tc.want {
				t.Fatalf("Format(%q) = %q, want %q", tc.input, got, tc.want)
			}

			before, named := directive(t, []byte(tc.input))
			if after, still := directive(t, got); after != before || still != named {
				t.Fatalf("SchemaDirective of %q = %q, %t; formatted, %q, %t", tc.input, before, named, after, still)
			}
		})
	}
}

// directive returns what SchemaDirective says of a document.
func directive(t *testing.T, document []byte) (string, bool) {
	t.Helper()

	doc, err := toml.Parse(document)
	if err != nil {
		t.Fatalf("Parse(%q): %v", document, err)
	}

	return doc.SchemaDirective()
}

// TestFormatWidthOfAnElement holds a collection that is an element of another to
// the width with the comma after it counted: it stays on one line when that comma
// is at column 100 or before, and no further.
func TestFormatWidthOfAnElement(t *testing.T) {
	t.Parallel()

	const width = 100

	// source is the document, oneLine what it formats to while the element fits, and
	// wrapped once it does not; %s is what makes the element as long as asked.
	shapes := map[string]struct{ source, oneLine, wrapped string }{
		"an array in an array": {
			source:  "a = [[\"%s\", 1]]\n",
			oneLine: "a = [\n  [\"%s\", 1],\n]\n",
			wrapped: "a = [\n  [\n    \"%s\",\n    1,\n  ],\n]\n",
		},
		"an inline table in an array": {
			source:  "a = [{ k = \"%s\", l = 1 }]\n",
			oneLine: "a = [\n  { k = \"%s\", l = 1 },\n]\n",
			wrapped: "a = [\n  {\n    k = \"%s\",\n    l = 1,\n  },\n]\n",
		},
		"an array in an inline table": {
			source:  "a = { k = [\"%s\", 1] }\n",
			oneLine: "a = {\n  k = [\"%s\", 1],\n}\n",
			wrapped: "a = {\n  k = [\n    \"%s\",\n    1,\n  ],\n}\n",
		},
		"an array no comma follows": {
			source:  "a = [\"%s\", 1]\n",
			oneLine: "a = [\"%s\", 1]\n",
			wrapped: "a = [\n  \"%s\",\n  1,\n]\n",
		},
	}

	for name, shape := range shapes {
		for _, columns := range []int{width - 1, width, width + 1} {
			t.Run(fmt.Sprintf("%s, to column %d", name, columns), func(t *testing.T) {
				t.Parallel()

				fill := strings.Repeat("x", columns-longestLine(fmt.Sprintf(shape.oneLine, "")))

				want := fmt.Sprintf(shape.oneLine, fill)
				if columns > width {
					want = fmt.Sprintf(shape.wrapped, fill)
				}

				if got := string(formatted(t, fmt.Appendf(nil, shape.source, fill))); got != want {
					t.Fatalf("Format:\n%s\nwant:\n%s", got, want)
				}
			})
		}
	}
}

// longestLine returns the length of the longest line of text.
func longestLine(text string) int {
	longest := 0

	for line := range strings.SplitSeq(text, "\n") {
		longest = max(longest, len(line))
	}

	return longest
}
