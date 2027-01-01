// Package render writes a Go value as a TOML value in the canonical spelling: what
// go-toml's encoder makes of it (a struct's fields in their order, a map's keys
// sorted, tables inline), each string a basic string, each float in its shortest
// form, each key bare where TOML allows it.
package render

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	gotoml "github.com/pelletier/go-toml/v2"

	"go.farcloser.world/toml/internal/format"
	"go.farcloser.world/toml/internal/syntax"
)

// ErrValue is wrapped by the error about a Go value TOML cannot hold.
var ErrValue = errors.New("no TOML value for it")

var (
	errNil     = errors.New("nil")
	errNotText = errors.New("a string that is not valid UTF-8")
	errZone    = errors.New("a time in a zone that is not whole minutes from UTC")
	errTime    = errors.New("a time of nanoseconds or of a precision that no time has")
	errDeep    = errors.New("a value that holds itself, or nests past a thousand times")
	errParted  = errors.New("a struct that does not read back as it is written")
	errPanic   = errors.New("writing it panicked")
)

// deepest is how far into a value the encoder is let: one that holds itself has no
// end, and the encoder follows it until the stack gives out, which ends the process.
// It is counted in what a value can hold itself through, an array, a table and a
// pointer: what an interface holds is no deeper than the interface.
const deepest = 1000

// Value returns the value of v as a syntax tree, and as the decoder reads it back.
func Value(value any) (*syntax.Node, any, error) {
	if err := writable(reflect.ValueOf(value), 0); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrValue, err)
	}

	text, err := encoded(value)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrValue, err)
	}

	var decoded map[string]any
	if err = gotoml.Unmarshal(text, &decoded); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrValue, err)
	}

	read, ok := decoded["v"]
	if !ok {
		return nil, nil, fmt.Errorf("%w: %w", ErrValue, errNil)
	}

	root, err := syntax.Parse(text)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrValue, err)
	}

	if replaced(root) {
		return nil, nil, fmt.Errorf("%w: %w", ErrValue, errNotText)
	}

	for _, child := range root.Children {
		if child.Kind == syntax.KindKeyValue {
			return canonical(child.Value(), read), read, nil
		}
	}

	return nil, nil, fmt.Errorf("%w: %w", ErrValue, errNil)
}

// encoded is the encoder's text of a table whose one member is value. A panic is
// the refusal of the value: the encoder panics on a time in no zone of a precision
// past nine digits wherever a method of the value hands it one, behind a key, an
// embedded field or an interface, and writable cannot see into a method.
func encoded(value any) (text []byte, err error) {
	defer func() {
		if caught := recover(); caught != nil {
			text, err = nil, fmt.Errorf("%w: %v", errPanic, caught)
		}
	}()

	var written bytes.Buffer

	encoder := gotoml.NewEncoder(&written)
	encoder.SetTablesInline(true)

	if err = encoder.Encode(map[string]any{"v": value}); err != nil {
		return nil, err //nolint:wrapcheck // Value wraps it in ErrValue, the one caller.
	}

	return written.Bytes(), nil
}

// writable refuses what the encoder writes as another value with no word of it: a
// time in a zone with seconds to its offset, which TOML has no way to write and
// the encoder drops, moving the instant. It refuses a value that has no end too,
// before the encoder is given it, and a nil that is the value, an element or a
// member, for which TOML has nothing, and a struct that the decoder reads from
// other keys than the encoder writes it under. It looks where the encoder does:
// through pointers, in the fields of a struct that it writes, the members of a map
// and the elements of an array, and not inside what writes itself as text.
func writable(value reflect.Value, depth int) error {
	switch {
	case !value.IsValid():
		return errNil
	case depth > deepest:
		return errDeep
	}

	// A pointer to a time is a time, and to what writes itself as text, text. A
	// pointer to nothing the encoder writes as the zero of what it could point at,
	// in an array, and leaves out of a table.
	if value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return errNil
		}

		if value.Kind() == reflect.Pointer {
			depth++
		}

		return writable(value.Elem(), depth)
	}

	if whole, err := atomic(value); whole || err != nil {
		return err
	}

	within, err := inside(value)
	if err != nil {
		return err
	}

	for _, held := range within {
		if err := writable(held, depth+1); err != nil {
			return err
		}
	}

	return nil
}

// atomic tells whether a value is one the encoder writes with nothing in it to
// look at, a time or what writes itself as text, and refuses a time in a zone it
// cannot write, and a time in no zone that it writes as another or not at all.
func atomic(value reflect.Value) (bool, error) {
	if at, isTime := reflect.TypeAssert[time.Time](value); isTime {
		if _, offset := at.Zone(); offset%int(time.Minute/time.Second) != 0 {
			return true, errZone
		}

		return true, nil
	}

	if at, isTime := local(value); isTime {
		return true, fractional(at)
	}

	return textual(value.Type()), nil
}

// local is the time of day of a value that is a time, or a date and a time, in no
// zone. It is read field by field, which a value under a field that is not
// exported allows.
func local(value reflect.Value) (reflect.Value, bool) {
	switch value.Type() {
	case reflect.TypeFor[gotoml.LocalTime]():
		return value, true
	case reflect.TypeFor[gotoml.LocalDateTime]():
		return value.FieldByName("LocalTime"), true
	default:
		return reflect.Value{}, false
	}
}

// fractional refuses a time whose fraction of a second the encoder does not write
// as it is: nanoseconds past a second it writes as another time, negative ones it
// leaves out, and a precision past nine digits it panics on. A precision under
// none it writes as it writes none. The rest of a time, and a date, it writes as
// given, and what it wrote is refused when it is read back.
func fractional(at reflect.Value) error {
	const digits = 9

	nanosecond, precision := at.FieldByName("Nanosecond").Int(), at.FieldByName("Precision").Int()
	if nanosecond < 0 || nanosecond >= int64(time.Second) || precision > digits {
		return errTime
	}

	return nil
}

// inside is what a struct, a map or an array holds that the encoder writes, the
// keys of a map among it: a key is written by its own method.
func inside(value reflect.Value) ([]reflect.Value, error) {
	var within []reflect.Value

	switch value.Kind() { //nolint:exhaustive // every other kind holds nothing.
	case reflect.Struct:
		return held(value)
	case reflect.Map:
		for members := value.MapRange(); members.Next(); {
			within = append(within, members.Key(), members.Value())
		}
	case reflect.Slice, reflect.Array:
		for index := range value.Len() {
			within = append(within, value.Index(index))
		}
	}

	return within, nil
}

// replaced reports whether the encoder wrote a string, a key among them, in place
// of one that is not valid UTF-8. It writes each byte that is no character as the
// escape of the character of that number, and decodes as that other string; it
// writes no character from U+0080 on as an escape otherwise.
func replaced(node *syntax.Node) bool {
	// The encoder writes no string on several lines inside an inline table, which
	// is where every value it is given here goes.
	if node.Kind != syntax.KindBasicString {
		return slices.ContainsFunc(node.Children, replaced)
	}

	const escape = len(`\u0000`)

	for place := 0; place < len(node.Text)-1; place++ {
		if node.Text[place] != '\\' {
			continue
		}

		if node.Text[place+1] == 'u' && place+escape <= len(node.Text) {
			code, err := strconv.ParseUint(string(node.Text[place+2:place+escape]), 16, 16)
			if err == nil && code >= utf8.RuneSelf {
				return true
			}
		}

		// What follows a backslash is not the start of an escape.
		place++
	}

	return false
}

// canonical respells the value node, which decodes as read: its scalars and keys.
func canonical(node *syntax.Node, read any) *syntax.Node {
	switch node.Kind { //nolint:exhaustive // the kinds that can occur here are named; default is every other by design
	case syntax.KindArray:
		return canonicalArray(node, read)
	case syntax.KindInlineTable:
		return canonicalTable(node, read)
	default:
		return &syntax.Node{Kind: node.Kind, Text: []byte(Scalar(read))}
	}
}

func canonicalArray(node *syntax.Node, read any) *syntax.Node {
	elements, ok := read.([]any)
	if !ok {
		return node
	}

	children := make([]*syntax.Node, 0, len(node.Children))
	index := 0

	for _, child := range node.Children {
		if syntax.IsElement(child) && index < len(elements) {
			child = canonical(child, elements[index])
			index++
		}

		children = append(children, child)
	}

	return &syntax.Node{Kind: node.Kind, Children: children}
}

func canonicalTable(node *syntax.Node, read any) *syntax.Node {
	members, ok := read.(map[string]any)
	if !ok {
		return node
	}

	children := make([]*syntax.Node, 0, len(node.Children))

	for _, child := range node.Children {
		if child.Kind == syntax.KindKeyValue {
			child = member(child, members)
		}

		children = append(children, child)
	}

	return &syntax.Node{Kind: node.Kind, Children: children}
}

// member respells a key-value of an inline table holding members.
func member(pair *syntax.Node, members map[string]any) *syntax.Node {
	names := pair.Key().Names()

	var read any = members

	for _, name := range names {
		if table, ok := read.(map[string]any); ok {
			read = table[name]
		}
	}

	key := &syntax.Node{Kind: syntax.KindKey, Children: []*syntax.Node{
		{Kind: syntax.KindBareKey, Text: []byte(format.Names(names))},
	}}

	children := make([]*syntax.Node, 0, len(pair.Children))

	for _, child := range pair.Children {
		switch child {
		case pair.Key():
			child = key
		case pair.Value():
			child = canonical(child, read)
		}

		children = append(children, child)
	}

	return &syntax.Node{Kind: pair.Kind, Children: children}
}

// Scalar spells a decoded scalar: a string, an integer, a float, a boolean, a date
// or a time.
func Scalar(read any) string {
	switch typed := read.(type) {
	case string:
		return format.Quote(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return float(typed)
	case bool:
		return strconv.FormatBool(typed)
	case time.Time:
		return typed.Format(time.RFC3339Nano)
	case fmt.Stringer:
		return typed.String()
	default:
		return fmt.Sprint(typed)
	}
}

func float(value float64) string {
	switch {
	case math.IsNaN(value):
		return "nan"
	case math.IsInf(value, 1):
		return "inf"
	case math.IsInf(value, -1):
		return "-inf"
	}

	text := strconv.FormatFloat(value, 'g', -1, 64)
	if !strings.ContainsAny(text, ".e") {
		text += ".0"
	}

	return text
}
