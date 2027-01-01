package toml

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	gotoml "github.com/pelletier/go-toml/v2"

	"go.farcloser.world/toml/internal/edit"
	"go.farcloser.world/toml/internal/format"
	"go.farcloser.world/toml/internal/order"
	"go.farcloser.world/toml/internal/render"
	"go.farcloser.world/toml/internal/syntax"
)

var (
	// ErrNotFound is wrapped by the error about a path that names nothing the edit
	// needs: a value to delete, an element past an array's end.
	ErrNotFound = errors.New("nothing at the path")
	// ErrConflict is wrapped by the error about an edit the document's shape does not
	// allow: a key under a value that is not a table, a section under an inline
	// table, a value replacing a table written as sections.
	ErrConflict = errors.New("the path does not fit the document")
	// ErrValue is wrapped by the error about a Go value TOML cannot hold: nil, as the
	// value, an element or a member of it (a field that is a nil pointer, a nil
	// interface or a nil map is a key left out), an unsigned integer past int64, a
	// channel, a string that is not valid UTF-8, in the value or as a key of the path
	// it is written at, a time in a zone that is not whole minutes from UTC, a date or
	// a time in no zone that is none (a thirtieth of February, nanoseconds past a
	// second, a precision past nine digits), a value
	// that holds itself, a value one of whose own methods panics as it is written, a
	// value that would leave the document with tables and arrays nested more than a
	// hundred deep. It is the error too about a struct of a type
	// that Decode would not read back from the keys an edit writes, as the package
	// comment says.
	ErrValue = render.ErrValue
)

// Path names a value of a document: keys, and the elements of arrays, arrays of
// tables included, by index.
type Path struct {
	steps []step
}

type step struct {
	key   string
	index int
	isKey bool
}

// Key returns the path of the keys, from the root.
func Key(names ...string) Path {
	return Path{}.Key(names...)
}

// Key returns the path extended by keys.
func (p Path) Key(names ...string) Path {
	steps := slices.Clip(p.steps)

	for _, name := range names {
		steps = append(steps, step{key: name, isKey: true})
	}

	return Path{steps: steps}
}

// Index returns the path extended by an array's element.
func (p Path) Index(index int) Path {
	return Path{steps: append(slices.Clip(p.steps), step{index: index})}
}

// String returns the path as TOML spells keys, an index in brackets.
func (p Path) String() string {
	var out strings.Builder

	for i, each := range p.steps {
		switch {
		case !each.isKey:
			fmt.Fprintf(&out, "[%d]", each.index)
		case i > 0:
			out.WriteString("." + format.Name(each.key))
		default:
			out.WriteString(format.Name(each.key))
		}
	}

	return out.String()
}

// names returns the path's steps as the tree names them: an index in decimal.
func (p Path) names() []string {
	result := make([]string, 0, len(p.steps))

	for _, each := range p.steps {
		if each.isKey {
			result = append(result, each.key)
		} else {
			result = append(result, strconv.Itoa(each.index))
		}
	}

	return result
}

// keys returns the path's keys, its indices left out: a header's key.
func (p Path) keys() []string {
	result := make([]string, 0, len(p.steps))

	for _, each := range p.steps {
		if each.isKey {
			result = append(result, each.key)
		}
	}

	return result
}

func (p Path) last() step {
	return p.steps[len(p.steps)-1]
}

func (p Path) parent() Path {
	return Path{steps: p.steps[:len(p.steps)-1]}
}

// Set writes value at path as a key-value. The key-value written at path, if any,
// keeps its key, its comments and its place: only its value's bytes change. A new
// key-value goes in its table: the table's section, the run of dotted keys that
// defines it, or the inline table that holds it, after the last of its key-values,
// or where the order [WithOrder] gives puts it; a table known only through the
// headers of tables under it gets a header of its own, before them. A table value
// is written as an inline table. A table written as sections is not a value to set:
// [Document.SetTable] replaces it.
func (d *Document) Set(path Path, value any, opts ...Option) error {
	return d.edit(path, opts, func(change *editing) error {
		node, read, err := change.rendered(value)
		if err != nil {
			return change.fail(err, "")
		}

		if err := change.expect(path, read); err != nil {
			return err
		}

		return change.set(path, node)
	})
}

// SetTable writes value, a table, at path as a section: a header of its own and
// its members as key-values, tables among them inline. A table at path is replaced:
// its own section in its place, everything else defining it removed. A new section
// goes after the sections of its parent table, or where the order [WithOrder] gives
// puts it among its siblings; at the end of the document when its parent has none.
// path may end with an index, an array of tables' element, to replace that element.
func (d *Document) SetTable(path Path, value any, opts ...Option) error {
	return d.edit(path, opts, func(change *editing) error {
		node, read, err := change.rendered(value)
		if err != nil {
			return change.fail(err, "")
		}

		if _, ok := read.(map[string]any); !ok {
			return change.fail(ErrConflict, "SetTable writes a table, not a "+kindOf(read))
		}

		if err := change.expect(path, read); err != nil {
			return err
		}

		return change.setTable(path, node)
	})
}

// Append adds value at the end of the array at path: an array of tables gets a
// section for it, an array written inline an element. An array that does not exist
// yet is written as an array of tables when value is a table, as an array holding
// value otherwise.
func (d *Document) Append(path Path, value any, opts ...Option) error {
	return d.edit(path, opts, func(change *editing) error {
		node, read, err := change.rendered(value)
		if err != nil {
			return change.fail(err, "")
		}

		existing, found, err := lookup(change.before, path)
		if err != nil {
			return change.fail(err, "")
		}

		array, isArray := existing.([]any)
		if found && !isArray {
			return change.fail(ErrConflict, "Append adds to an array, not a "+kindOf(existing))
		}

		if found {
			err = change.expect(path.Index(len(array)), read)
		} else {
			err = change.expect(path, []any{read})
		}

		if err != nil {
			return err
		}

		return change.append(path, len(array), node, read, found)
	})
}

// Delete removes what path names, and everything written under it: its sections,
// with the comments above their headers; its key-values, with the comments above
// them; its elements of inline tables and arrays.
//
// A table or an array the deletion empties stays, empty, when the document still
// writes it: a table by its header, an inline table or an array by its key-value. A
// table that only its dotted keys or the headers of tables under it wrote, and an
// array of tables, go with the last of what they held, and so does each table above
// that this leaves in the same case: nothing is written to keep them.
func (d *Document) Delete(path Path) error {
	return d.edit(path, nil, func(change *editing) error {
		var err error

		if change.expected, err = deleteValue(change.before, path); err != nil {
			return change.fail(err, "")
		}

		change.splice(change.index.Delete(path.names(), -1))

		return nil
	})
}

// editing is one edit under way: the document as it was, decoded, what it must
// decode to after, and the bytes as edited so far.
type editing struct {
	path     Path
	src      []byte
	root     *syntax.Node
	index    *edit.Document
	before   map[string]any
	expected map[string]any
	asked    options
	// sort is the order asked for the keys of expected: nil when none is, and
	// until expected is known.
	sort order.Sorter
}

// edit runs an edit and holds it to its meaning: the document after must parse and
// decode to expected. The document changes only when it does.
func (d *Document) edit(path Path, opts []Option, run func(*editing) error) error {
	if len(path.steps) == 0 {
		return &Error{Err: ErrConflict, Msg: "the root is not a value to edit"}
	}

	src := d.Bytes()
	root := d.tree()

	var before map[string]any
	if err := gotoml.Unmarshal(src, &before); err != nil {
		return wrap(src, err, ErrInvalid)
	}

	change := &editing{
		path:   path,
		src:    src,
		root:   root,
		index:  edit.New(src, root),
		before: before,
		asked:  chosen(opts),
	}

	if err := run(change); err != nil {
		return err
	}

	after, err := Parse(change.src)
	if err != nil {
		return &Error{
			Err: ErrInternal,
			Key: path.names(),
			Msg: "the edit made a document that is not TOML: " + err.Error(),
		}
	}

	var decoded map[string]any
	if err := gotoml.Unmarshal(change.src, &decoded); err != nil {
		return &Error{Err: ErrInternal, Key: path.names(), Msg: err.Error()}
	}

	prune(change.expected, decoded, path.names())

	if !equal(change.expected, decoded) {
		return &Error{Err: ErrInternal, Key: path.names(), Msg: "the edit changed the document beyond the edit"}
	}

	d.root = after.root

	return nil
}

// rendered returns value as TOML writes it and as the decoder reads it back, for an
// edit at a path a document can spell: a key that is not valid UTF-8 is none.
func (e *editing) rendered(value any) (*syntax.Node, any, error) {
	for _, key := range e.path.keys() {
		if !utf8.ValidString(key) {
			return nil, nil, fmt.Errorf("%w: a key of the path is not valid UTF-8", ErrValue)
		}
	}

	return render.Value(value)
}

// expect holds the edit to the document as it was with value at path, which may
// nest no deeper than a document read does.
func (e *editing) expect(path Path, value any) error {
	expected, err := setValue(e.before, path, value)
	if err != nil {
		return e.fail(err, "")
	}

	if tooDeep(expected) {
		return e.fail(ErrValue, errDeep)
	}

	e.expected = expected

	if e.asked.order != nil {
		// The copy is the caller's to change: expected is what the edit is held to.
		e.sort = order.Held(e.asked.order(cloneTable(expected)))
	}

	return nil
}

func (e *editing) fail(err error, msg string) error {
	sentinel := err
	for _, known := range []error{ErrNotFound, ErrConflict, ErrValue} {
		if errors.Is(err, known) {
			sentinel = known
		}
	}

	if msg == "" {
		msg = strings.TrimPrefix(err.Error(), sentinel.Error()+": ")
	}

	return &Error{Err: sentinel, Key: e.path.names(), Msg: msg}
}

// splice applies splices to the bytes and indexes the result.
func (e *editing) splice(splices []edit.Splice) {
	e.src = edit.Apply(e.src, splices)

	root, err := syntax.Parse(e.src)
	if err != nil {
		// The meaning check reports it: the bytes are what they are.
		return
	}

	e.root = root
	e.index = edit.New(e.src, root)
}

// element is node, the value at path, as an element of a collection: after prefix,
// its key when it is a member of an inline table, and laid out for where it lands.
func (e *editing) element(prefix string, path Path, node *syntax.Node) edit.Element {
	node = e.ordered(path.names(), node)

	return func(indent, column, after int) string {
		return prefix + format.ValueAt(node, indent, column+utf8.RuneCountInString(prefix), after)
	}
}

// set writes node, a rendered value, at path as a key-value.
func (e *editing) set(path Path, node *syntax.Node) error {
	names := path.names()

	if exact, ok := e.index.Exact(names); ok {
		indent, column, after := e.index.Place(exact)
		e.splice([]edit.Splice{e.index.Replace(exact, format.ValueAt(e.ordered(names, node), indent, column, after))})

		return nil
	}

	if e.index.Sections(names) {
		return e.fail(ErrConflict, path.String()+" is a table written as sections: SetTable replaces it")
	}

	if _, found, _ := lookup(e.before, path); found {
		e.splice(e.index.Delete(names, -1))
	}

	return e.insert(path, node)
}

// insert writes node at path, which the document does not hold, as a key-value of
// the nearest table it holds.
func (e *editing) insert(path Path, node *syntax.Node) error {
	var current map[string]any
	if err := gotoml.Unmarshal(e.src, &current); err != nil {
		return e.fail(err, "")
	}

	table := path.parent()
	for len(table.steps) > 0 {
		if _, found, _ := lookup(current, table); found {
			break
		}

		table = table.parent()
	}

	rest := Path{steps: path.steps[len(table.steps):]}
	tableNames := table.names()
	container := e.index.ContainerOf(tableNames)

	if !rest.steps[0].isKey {
		return e.addElement(container, path, node)
	}

	for _, each := range rest.steps {
		if !each.isKey {
			return e.fail(ErrNotFound, "no array at "+Path{steps: path.steps[:len(path.steps)-1]}.String())
		}
	}

	if container.Collection != nil {
		if container.Collection.Kind != syntax.KindInlineTable {
			return e.fail(ErrConflict, table.String()+" is an array")
		}

		key := append(slices.Clone(container.Prefix), rest.keys()...)
		before := edit.InlineBefore(container.Collection, container.Prefix, key[len(container.Prefix)], tableNames,
			e.sort)
		e.splice(e.index.AddElement(container.Collection, e.element(format.Names(key)+" = ", path, node), before))

		return nil
	}

	if container.Implied {
		header := "[" + format.Names(table.keys()) + "]\n"
		e.splice(
			[]edit.Splice{e.index.SectionBefore(container.Section, header+e.pairText(rest.keys(), path.names(), node))},
		)

		return nil
	}

	key := append(slices.Clone(container.Prefix), rest.keys()...)
	e.splice([]edit.Splice{e.index.AddPair(container.Section, container.Prefix, key[len(container.Prefix)],
		e.pairText(key, path.names(), node), e.sort)})

	return nil
}

// addElement writes node as the element at path, past the end of an inline array.
func (e *editing) addElement(container edit.Container, path Path, node *syntax.Node) error {
	if container.Collection == nil || container.Collection.Kind != syntax.KindArray {
		return e.fail(ErrConflict, path.parent().String()+" is an array of tables: Append adds to it")
	}

	if path.last().index != edit.Count(container.Collection) {
		return e.fail(
			ErrNotFound,
			fmt.Sprintf("%s has %d elements", path.parent(), edit.Count(container.Collection)),
		)
	}

	e.splice(e.index.AddElement(container.Collection, e.element("", path, node), edit.Count(container.Collection)))

	return nil
}

// setTable writes node, a rendered table, at path as a section.
func (e *editing) setTable(path Path, node *syntax.Node) error {
	names := path.names()
	text := e.sectionText(path, node, false)

	if keep, splice, ok := e.index.Own(names, text); ok {
		e.splice(append(e.index.Delete(names, keep), splice))

		return nil
	}

	_, found, _ := lookup(e.before, path)

	switch {
	case !path.last().isKey && found:
		return e.fail(ErrConflict, path.parent().String()+" is written inline: a section cannot be its element")
	case !path.last().isKey:
		return e.fail(ErrNotFound, "no element "+path.String())
	case found:
		e.splice(e.index.Delete(names, -1))
	}

	return e.addSection(path, text)
}

// addSection writes a new section for the table at path.
func (e *editing) addSection(path Path, text string) error {
	parent := path.parent().names()

	var current map[string]any
	if err := gotoml.Unmarshal(e.src, &current); err != nil {
		return e.fail(err, "")
	}

	for ancestor := path.parent(); len(ancestor.steps) > 0; ancestor = ancestor.parent() {
		if _, found, _ := lookup(current, ancestor); !found {
			continue
		}

		if container := e.index.ContainerOf(ancestor.names()); container.Collection != nil {
			return e.fail(ErrConflict, ancestor.String()+" is written inline: a section cannot extend it")
		}

		break
	}

	e.splice(
		[]edit.Splice{e.index.AddSection(append(slices.Clone(parent), path.names()[len(parent)]), text, e.sort)},
	)

	return nil
}

// append writes node as the element at index of the array at path.
func (e *editing) append(path Path, index int, node *syntax.Node, read any, found bool) error {
	element := path.Index(index)
	_, table := read.(map[string]any)

	if found {
		if exact, ok := e.index.Exact(path.names()); ok {
			e.splice(e.index.AddElement(exact, e.element("", element, node), index))

			return nil
		}

		if !table {
			return e.fail(ErrConflict, path.String()+" is an array of tables: what it holds is tables")
		}

		splice, ok := e.index.ArrayEnd(path.names(), e.sectionText(element, node, true))
		if !ok {
			return e.fail(ErrConflict, path.String()+" is not written as an array")
		}

		e.splice([]edit.Splice{splice})

		return nil
	}

	if !table {
		return e.insert(path, &syntax.Node{Kind: syntax.KindArray, Children: []*syntax.Node{
			{Kind: syntax.KindOpenBracket, Text: []byte("[")}, node, {Kind: syntax.KindCloseBracket, Text: []byte("]")},
		}})
	}

	if !path.last().isKey {
		return e.fail(ErrConflict, path.String()+" is an element: an array of tables cannot be one")
	}

	return e.addSection(path, e.sectionText(element, node, true))
}

// ordered returns node, the value at path, with the keys of its tables in the
// order asked for, if one is.
func (e *editing) ordered(path []string, node *syntax.Node) *syntax.Node {
	sort := e.sort
	if sort == nil {
		return node
	}

	fragment, err := syntax.Parse([]byte("v = " + write(node) + "\n"))
	if err != nil {
		return node
	}

	fragment = order.Keys(fragment, func(at, keys []string) []string {
		if len(at) == 0 {
			return keys
		}

		return sort(append(slices.Clone(path), at[1:]...), keys)
	})

	for _, child := range fragment.Children {
		if child.Kind == syntax.KindKeyValue {
			return child.Value()
		}
	}

	return node
}

// pairText returns the canonical lines of a key-value of key, relative to its
// section, and the value node at path.
func (e *editing) pairText(key, path []string, node *syntax.Node) string {
	return canonicalLines(format.Names(key) + " = " + write(e.ordered(path, node)) + "\n")
}

// sectionText returns the canonical lines of a section for the table node at path:
// its header, a table's or an array of tables' element, and its members.
func (e *editing) sectionText(path Path, node *syntax.Node, element bool) string {
	header := "[" + format.Names(path.keys()) + "]\n"
	if element || !path.last().isKey {
		header = "[[" + format.Names(path.keys()) + "]]\n"
	}

	ordered := e.ordered(path.names(), node)

	var body strings.Builder

	for _, child := range ordered.Children {
		if child.Kind == syntax.KindKeyValue {
			body.WriteString(write(child) + "\n")
		}
	}

	return header + canonicalLines(body.String())
}

// canonicalLines returns lines of key-values in the canonical layout.
func canonicalLines(text string) string {
	root, err := syntax.Parse([]byte(text))
	if err != nil {
		return text
	}

	return string(format.Document(root))
}

func write(node *syntax.Node) string {
	var buf bytes.Buffer

	node.Write(&buf)

	return buf.String()
}

func kindOf(value any) string {
	switch value.(type) {
	case map[string]any:
		return "table"
	case []any:
		return "array"
	case string:
		return "string"
	default:
		return fmt.Sprintf("%T", value)
	}
}
