// Package locate finds where a document defines a value: the line and column of the
// key, header or element that holds it, for a path of keys and array indices.
package locate

import (
	"slices"
	"strconv"
	"strings"

	"go.farcloser.world/toml/internal/syntax"
)

// place is a line and a column, 1-based and in characters.
type place struct {
	line, column int
}

// Index is where a document defines each of its values. Its maps are keyed by a
// path, each part with its length before it, so that no two paths share a key
// whatever their parts hold.
type Index struct {
	// at is the first definition of a path: where its value is written.
	at map[string]place
	// inside is the first definition under a path: of a longer path that begins
	// with it.
	inside map[string]place
}

// New indexes the definitions of the document whose tree is root.
func New(root *syntax.Node) *Index {
	walk := &walker{line: 1, column: 1, index: &Index{at: map[string]place{}, inside: map[string]place{}}}
	walk.define(nil)

	var (
		tables  syntax.Tables
		section []string
	)

	for _, child := range root.Children {
		switch child.Kind { //nolint:exhaustive // the kinds that can occur here are named; default is every other by design
		case syntax.KindTable, syntax.KindArrayTable:
			section = tables.Path(child)
			walk.define(section)
			walk.skip(child)
		case syntax.KindKeyValue:
			walk.keyValue(section, child)
		default:
			walk.skip(child)
		}
	}

	return walk.index
}

// Find returns the line and column, 1-based and in characters, of the definition of
// path: where the value at path is written; else, for a table defined only through
// what it holds, the first definition inside it; else the definition of its nearest
// enclosing value.
func (x *Index) Find(path []string) (line, column int) {
	key, ends := keyOf(path)

	if found, ok := x.at[key]; ok {
		return found.line, found.column
	}

	if found, ok := x.inside[key]; ok {
		return found.line, found.column
	}

	// The last tried is the path of no part, the document's own, which New defines.
	for _, end := range slices.Backward(ends[:len(path)]) {
		if found, ok := x.at[key[:end]]; ok {
			return found.line, found.column
		}
	}

	return 1, 1
}

// First returns the line and column, 1-based and in characters, of the first place
// the document writes at path or under it. It is before the definition Find returns
// when a table under path has its header above path's own: [a.b] above [a]. A path
// the document writes nowhere is placed as Find places it.
func (x *Index) First(path []string) (line, column int) {
	key, _ := keyOf(path)

	// Only a header is under a path before the path's own definition, and a header
	// has its line: the lines alone tell which is first.
	at, defined := x.at[key]
	if under, held := x.inside[key]; held && (!defined || under.line < at.line) {
		return under.line, under.column
	}

	return x.Find(path)
}

// keyOf is a path as the key of an index, and where in it each of its beginnings
// ends: ends[n] is the length of the key of the path's first n parts.
func keyOf(path []string) (string, []int) {
	var key strings.Builder

	ends := make([]int, 1, len(path)+1)

	for _, part := range path {
		key.WriteString(strconv.Itoa(len(part)))
		key.WriteByte(':')
		key.WriteString(part)

		ends = append(ends, key.Len())
	}

	return key.String(), ends
}

// walker goes through the tree's tokens in order, keeping the line and column of the
// next one.
type walker struct {
	line, column int
	index        *Index
}

// define records the next token as the definition of path: the first of that path
// when there is none yet, and the first under each path it is longer than.
func (w *walker) define(path []string) {
	here := place{line: w.line, column: w.column}
	key, ends := keyOf(path)

	if _, defined := w.index.at[key]; !defined {
		w.index.at[key] = here
	}

	// A beginning that already has a definition under it had it given with every
	// shorter one: the first such ends the walk.
	for _, end := range slices.Backward(ends[:len(path)]) {
		if _, held := w.index.inside[key[:end]]; held {
			return
		}

		w.index.inside[key[:end]] = here
	}
}

// skip moves past every token of node.
func (w *walker) skip(node *syntax.Node) {
	if !node.IsToken() {
		for _, child := range node.Children {
			w.skip(child)
		}

		return
	}

	for _, r := range string(node.Text) {
		if r == '\n' {
			w.line++
			w.column = 1
		} else {
			w.column++
		}
	}
}

// keyValue defines each prefix of the key, at its part, and what the value holds.
func (w *walker) keyValue(table []string, pair *syntax.Node) {
	key, value := pair.Key(), pair.Value()
	path := slices.Clone(table)

	for _, child := range pair.Children {
		if child != key {
			if child == value {
				w.value(path, child)
			} else {
				w.skip(child)
			}

			continue
		}

		for _, part := range key.Children {
			if name, ok := syntax.Name(part); ok {
				path = append(slices.Clip(path), name)
				w.define(path)
			}

			w.skip(part)
		}
	}
}

// value defines what an array or an inline table holds, by index or key.
func (w *walker) value(path []string, value *syntax.Node) {
	switch value.Kind { //nolint:exhaustive // the kinds that can occur here are named; default is every other by design
	case syntax.KindArray:
		index := 0

		for _, child := range value.Children {
			if !syntax.IsElement(child) {
				w.skip(child)

				continue
			}

			element := append(slices.Clip(path), strconv.Itoa(index))
			w.define(element)
			w.value(element, child)

			index++
		}
	case syntax.KindInlineTable:
		for _, child := range value.Children {
			if child.Kind == syntax.KindKeyValue {
				w.keyValue(path, child)
			} else {
				w.skip(child)
			}
		}
	default:
		w.skip(value)
	}
}
