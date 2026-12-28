package toml

import (
	"cmp"
	"encoding"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.farcloser.world/toml/internal/keys"
	"go.farcloser.world/toml/internal/locate"
	"go.farcloser.world/toml/internal/syntax"
)

// exact holds a document decoded into a value to what the decoder underneath was not
// asked for or is loose about, and refuses each, the first in the document reported:
//   - a key no field takes;
//   - a key matched to a field whatever the case of either, so that two keys of a
//     document fill one field;
//   - a table that is not written inline, read into a slice or an array as an
//     element;
//   - a table read into a date, a time or a value that reads a text, which it left
//     as it was or filled as no text of its own would;
//   - an array of more elements than the Go array it is read into, cut to it;
//   - a date or a time in no zone, read into a time.Time in the zone of the machine;
//   - two keys that are one key of the map they are read into, the later read over
//     the earlier.
func exact(src []byte, read map[string]any, into any) error {
	held := checker{src: src, keys: map[reflect.Type]map[string][]int{}}

	held.check(read, reflect.ValueOf(into))

	switch {
	case held.failed != nil:
		return held.failed
	case held.first != nil:
		if others := held.unknowns - 1; held.unknown && others > 0 {
			held.first.Msg += ", and " + plural(others, "other")
		}

		return held.first
	default:
		return nil
	}
}

// checker walks a document, decoded into an untyped value, beside the value it was
// decoded into, and keeps the first refusal in the document. It keeps no other:
// a document may hold as many as it has values.
type checker struct {
	src []byte
	// index finds the place of a refusal; it is made for the first.
	index *locate.Index
	// failed is the syntax tree failing on the document, which ends the walk.
	failed error
	first  *Error
	// unknown is whether first is a key that is no field's, and unknowns how many
	// such keys the document holds.
	unknown  bool
	unknowns int
	// path leads to the value being checked, an array's element by its index; key
	// is path without the indices, which is how the decoder's own errors name a key.
	path, key []string
	// keys are the keys of the fields of each struct type met.
	keys map[reflect.Type]map[string][]int
}

// unknownKey refuses the key being checked, which is no field's, and counts it.
func (c *checker) unknownKey(msg string) {
	c.unknowns++

	if c.refuse(msg) {
		c.unknown = true
	}
}

// place is where the document writes the value being checked. It is nowhere once
// the syntax tree has failed on the document.
func (c *checker) place() (line, column int, found bool) {
	if c.failed != nil {
		return 0, 0, false
	}

	if c.index == nil {
		root, err := syntax.Parse(c.src)
		if err != nil {
			c.failed = internal(err)

			return 0, 0, false
		}

		c.index = locate.New(root)
	}

	line, column = c.index.First(c.path)

	return line, column, true
}

// refuse keeps the value being checked as the refusal to report, when no refusal
// kept so far comes before it in the document, and tells whether it kept it.
func (c *checker) refuse(msg string) bool {
	line, column, found := c.place()
	if !found {
		return false
	}

	if c.first != nil && cmp.Or(
		cmp.Compare(c.first.Line, line), cmp.Compare(c.first.Column, column), slices.Compare(c.first.Key, c.key),
	) <= 0 {
		return false
	}

	c.first, c.unknown = &Error{Err: ErrDecode, Line: line, Column: column, Key: slices.Clone(c.key), Msg: msg}, false

	return true
}

// check finds what is refused in read, a part of a document decoded into an untyped
// value, as it was decoded into the value into.
func (c *checker) check(read any, into reflect.Value) {
	into = reached(into)
	if !into.IsValid() {
		return
	}

	arrayed := into.Kind() == reflect.Slice || into.Kind() == reflect.Array

	switch held := read.(type) {
	case map[string]any:
		switch {
		case arrayed:
			c.refuse("a table does not fit an array")
		case dated(into.Type()):
			c.refuse("a table does not fit a date or a time")
		case c.textual(into.Type()):
			c.refuse("a table does not fit a value read from a text")
		default:
			c.checkTable(held, into)
		}
	case []any:
		if arrayed {
			c.checkArray(held, into)
		}
	case LocalDateTime:
		c.zoneless(into, "date-time")
	case LocalDate:
		c.zoneless(into, "date")
	case LocalTime:
		c.zoneless(into, "time")
	}
}

// dated is whether a type is a date or a time, which the decoder underneath fills
// from a table as it does any struct: a time.Time with nothing, a date with numbers
// no date has.
func dated(held reflect.Type) bool {
	switch held {
	case reflect.TypeFor[time.Time](), reflect.TypeFor[LocalDate](),
		reflect.TypeFor[LocalTime](), reflect.TypeFor[LocalDateTime]():
		return true
	default:
		return false
	}
}

// textual is whether a type is a struct that reads a text and has no field a key
// is read into: a table leaves it as it was. A struct with such fields is its
// author's to read either way.
func (c *checker) textual(held reflect.Type) bool {
	return held.Kind() == reflect.Struct && len(c.fields(held)) == 0 &&
		reflect.PointerTo(held).Implements(reflect.TypeFor[encoding.TextUnmarshaler]())
}

// reached is the value a pointer or an interface leads to, through as many as there
// are. A pointer to nothing leads to what its type would hold: the value is then
// checked as its type.
func reached(into reflect.Value) reflect.Value {
	for into.IsValid() && (into.Kind() == reflect.Pointer || into.Kind() == reflect.Interface) {
		if into.Kind() == reflect.Pointer && into.IsNil() {
			into = reflect.Zero(into.Type().Elem())
		} else {
			into = into.Elem()
		}
	}

	return into
}

// checkTable checks each member of a table as it was decoded into a struct or a
// map.
func (c *checker) checkTable(table map[string]any, into reflect.Value) {
	again, shared := c.repeated(table, into), c.shared(table, into)

	for name, member := range table {
		// Keys that are one key of the map were read into one entry, the later
		// over the earlier: what it holds is neither's, and no check of what is
		// under them can be right.
		if again[name] {
			continue
		}

		c.path, c.key = append(c.path, name), append(c.key, name)

		if entry, known := c.memberOf(into, name); known {
			// A field two keys were read into holds neither's value: what is
			// under its own key is checked against its type alone.
			if shared[name] {
				entry = reflect.Zero(entry.Type())
			}

			c.check(member, entry)
		}

		c.path, c.key = c.path[:len(c.path)-1], c.key[:len(c.key)-1]
	}
}

// shared are the keys of a table that are a field's and that another key of the
// table, no field's, equals in lower case: the decoder underneath read both into
// the field, the later over the earlier. That other key is refused as it is met.
func (c *checker) shared(table map[string]any, into reflect.Value) map[string]bool {
	if into.Kind() != reflect.Struct {
		return nil
	}

	var (
		fields = c.fields(into.Type())
		shared map[string]bool
	)

	for name := range table {
		if _, own := fields[name]; own {
			continue
		}

		for _, field := range folded(fields, name) {
			if _, written := table[field]; written {
				if shared == nil {
					shared = map[string]bool{}
				}

				shared[field] = true
			}
		}
	}

	return shared
}

// repeated refuses the keys of a table that are, in the map the table was read into,
// a key the document wrote before: 01 after 1, into a map keyed by an integer. It
// returns every key that is one of several. A map keyed by a string has none, and
// keys that make two entries are not one key: nan twice, or pointers.
func (c *checker) repeated(table map[string]any, into reflect.Value) map[string]bool {
	if into.Kind() != reflect.Map || into.Type().Key().Kind() == reflect.String {
		return nil
	}

	made := make(map[any][]string, len(table))

	for name := range table {
		if entry, known := entryKey(into.Type().Key(), name); known {
			made[entry.Interface()] = append(made[entry.Interface()], name)
		}
	}

	var again map[string]bool

	for _, names := range made {
		if len(names) > 1 {
			if again == nil {
				again = map[string]bool{}
			}

			c.refuseAfterFirst(names, again)
		}
	}

	return again
}

// refuseAfterFirst refuses each of names, keys of the table being checked that are
// one key of a map, but the first the document writes, and marks them all.
func (c *checker) refuseAfterFirst(names []string, again map[string]bool) {
	type written struct {
		name         string
		line, column int
	}

	places := make([]written, 0, len(names))

	for _, name := range names {
		again[name] = true

		c.path = append(c.path, name)
		line, column, found := c.place()
		c.path = c.path[:len(c.path)-1]

		if !found {
			return
		}

		places = append(places, written{name: name, line: line, column: column})
	}

	slices.SortFunc(places, func(a, b written) int {
		return cmp.Or(cmp.Compare(a.line, b.line), cmp.Compare(a.column, b.column), cmp.Compare(a.name, b.name))
	})

	for _, key := range places[1:] {
		c.path, c.key = append(c.path, key.name), append(c.key, key.name)

		c.refuse("the same key as " + named(places[0].name) + " in the map it is read into")

		c.path, c.key = c.path[:len(c.path)-1], c.key[:len(c.key)-1]
	}
}

// checkArray checks each element of an array as it was decoded into a slice or an
// array.
func (c *checker) checkArray(array []any, into reflect.Value) {
	if into.Kind() == reflect.Array && len(array) > into.Len() {
		c.refuse(
			"an array of " + strconv.Itoa(len(array)) + " elements does not fit one of " + strconv.Itoa(into.Len()),
		)
	}

	for place, element := range array {
		c.path = append(c.path, strconv.Itoa(place))

		// An element the value does not have was read into the entry of a map that
		// this walk does not find again: it is checked as its type.
		if place < into.Len() {
			c.check(element, into.Index(place))
		} else {
			c.check(element, reflect.Zero(into.Type().Elem()))
		}

		c.path = c.path[:len(c.path)-1]
	}
}

// zoneless refuses a date or a time in no zone that was read into a time.Time.
func (c *checker) zoneless(into reflect.Value, what string) {
	if into.Type() == reflect.TypeFor[time.Time]() {
		c.refuse("a local " + what + " is in no zone: a time.Time cannot hold it")
	}
}

// memberOf returns what the key of a table was decoded into: the field of a struct
// or the entry of a map. A key that is not exactly a field's is refused.
func (c *checker) memberOf(table reflect.Value, name string) (reflect.Value, bool) {
	switch table.Kind() { //nolint:exhaustive // a table is decoded into a struct or a map, and into nothing else
	case reflect.Struct:
		fields := c.fields(table.Type())

		field, known := fields[name]
		if !known {
			msg := "unknown key"
			if meant := folded(fields, name); len(meant) > 0 {
				msg += ": the field's key is " + strings.Join(meant, " or ")
			}

			c.unknownKey(msg)

			return reflect.Value{}, false
		}

		for _, step := range field {
			table = reached(table).Field(step)
		}

		return table, true
	case reflect.Map:
		if entry, known := entryKey(table.Type().Key(), name); known {
			if held := table.MapIndex(entry); held.IsValid() {
				return held, true
			}
		}

		// An entry whose key is a pointer is not found again: no other pointer is it.
		return reflect.Zero(table.Type().Elem()), true
	default:
		return reflect.Value{}, false
	}
}

// fields are the keys of the fields of a struct type, each with the index of its
// field.
func (c *checker) fields(structure reflect.Type) map[string][]int {
	fields, met := c.keys[structure]
	if !met {
		fields = keys.Of(structure)
		c.keys[structure] = fields
	}

	return fields
}

// folded are the keys of the fields a key that is none of them was taken for, in
// order. The decoder underneath compares the two in lower case, which is not what
// strings.EqualFold does.
func folded(fields map[string][]int, key string) []string {
	var (
		names   []string
		lowered = strings.ToLower(key)
	)

	for name := range fields {
		//nolint:gocritic // equalFold: the decoder compares lower cases, which strings.EqualFold does not.
		if strings.ToLower(name) == lowered {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	return names
}

// entryKey is the key of a table as the key of a map, made as the decoder underneath
// makes it.
func entryKey(keyed reflect.Type, key string) (reflect.Value, bool) {
	entry := reflect.New(keyed).Elem()

	switch keyed.Kind() { //nolint:exhaustive // the kinds the decoder makes a key of; any other reads a text, or is no key
	case reflect.String:
		entry.SetString(key)

		return entry, true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		number, err := strconv.ParseInt(key, 10, 64)
		entry.SetInt(number)

		return entry, err == nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		number, err := strconv.ParseUint(key, 10, 64)
		entry.SetUint(number)

		return entry, err == nil
	case reflect.Float32, reflect.Float64:
		number, err := strconv.ParseFloat(key, 64)
		entry.SetFloat(number)

		return entry, err == nil
	case reflect.Pointer:
		return entry, false
	default:
		text, reads := reflect.TypeAssert[encoding.TextUnmarshaler](entry.Addr())

		return entry, reads && text.UnmarshalText([]byte(key)) == nil
	}
}
