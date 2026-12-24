package syntax

import (
	"bytes"
	"slices"
	"strings"
)

// Directive returns what the "#:schema" directive names, if the document's first line
// that is not blank is one: a comment that is "#:schema", whitespace, and the
// schema's location. Blank lines above it and whitespace before it do not count,
// as formatting removes both: the line that is first once formatted is the
// directive before.
func Directive(root *Node) (string, bool) {
	first := slices.IndexFunc(root.Children, func(child *Node) bool {
		return child.Kind != KindWhitespace && child.Kind != KindNewline
	})
	if first < 0 || root.Children[first].Kind != KindComment {
		return "", false
	}

	rest, ok := bytes.CutPrefix(root.Children[first].Text, []byte("#:schema"))
	if !ok || len(rest) == 0 || (rest[0] != ' ' && rest[0] != '\t') {
		return "", false
	}

	location := strings.TrimSpace(string(rest))

	return location, location != ""
}
