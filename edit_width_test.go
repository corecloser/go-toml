package toml_test

import (
	"fmt"
	"strings"
	"testing"

	"go.farcloser.world/toml"
)

// TestEditWidthOfAnElement: an edit lays a collection out at the width as Format
// does: on one line while its line fits with what follows it there, the comma of
// an element, and one element per line once it does not. So Format changes nothing
// of what the edit wrote.
func TestEditWidthOfAnElement(t *testing.T) {
	t.Parallel()

	const width = 100

	// source is the document, edit what writes value in it, oneLine what the
	// document is then while the value fits, and wrapped once it does not; %s is
	// what makes the value as long as asked.
	shapes := map[string]struct {
		source           string
		edit             func(doc *toml.Document, value any) error
		oneLine, wrapped string
	}{
		"an element set": {
			source:  "a = [\n  1,\n]\n",
			edit:    func(doc *toml.Document, value any) error { return doc.Set(toml.Key("a").Index(0), value) },
			oneLine: "a = [\n  [\"%s\", 1],\n]\n",
			wrapped: "a = [\n  [\n    \"%s\",\n    1,\n  ],\n]\n",
		},
		"an element appended": {
			source:  "a = [\n  1,\n]\n",
			edit:    func(doc *toml.Document, value any) error { return doc.Append(toml.Key("a"), value) },
			oneLine: "a = [\n  1,\n  [\"%s\", 1],\n]\n",
			wrapped: "a = [\n  1,\n  [\n    \"%s\",\n    1,\n  ],\n]\n",
		},
		"a member set": {
			source:  "a = {\n  k = 1,\n}\n",
			edit:    func(doc *toml.Document, value any) error { return doc.Set(toml.Key("a", "k"), value) },
			oneLine: "a = {\n  k = [\"%s\", 1],\n}\n",
			wrapped: "a = {\n  k = [\n    \"%s\",\n    1,\n  ],\n}\n",
		},
		"a member added": {
			source:  "a = {\n  k = 1,\n}\n",
			edit:    func(doc *toml.Document, value any) error { return doc.Set(toml.Key("a", "l"), value) },
			oneLine: "a = {\n  k = 1,\n  l = [\"%s\", 1],\n}\n",
			wrapped: "a = {\n  k = 1,\n  l = [\n    \"%s\",\n    1,\n  ],\n}\n",
		},
		"an element under an array of tables": {
			source: "[[a]]\nb = [\n  [\n    1,\n  ],\n]\n",
			edit: func(doc *toml.Document, value any) error {
				return doc.Append(toml.Key("a").Index(0).Key("b").Index(0), value)
			},
			oneLine: "[[a]]\nb = [\n  [\n    1,\n    [\"%s\", 1],\n  ],\n]\n",
			wrapped: "[[a]]\nb = [\n  [\n    1,\n    [\n      \"%s\",\n      1,\n    ],\n  ],\n]\n",
		},
		"a value no comma follows": {
			source:  "a = 1\n",
			edit:    func(doc *toml.Document, value any) error { return doc.Set(toml.Key("a"), value) },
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

				doc := parse(t, []byte(shape.source))

				if err := shape.edit(doc, []any{fill, 1}); err != nil {
					t.Fatalf("the edit: %v", err)
				}

				got := string(doc.Bytes())
				if got != want {
					t.Fatalf("the edit wrote:\n%s\nwant:\n%s", got, want)
				}

				if again := string(formatted(t, doc.Bytes())); again != got {
					t.Errorf("Format changes what the edit wrote:\n%s\nto:\n%s", got, again)
				}
			})
		}
	}
}
