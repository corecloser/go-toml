package render

import (
	"encoding"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"go.farcloser.world/toml/internal/keys"
)

// field is a field of a struct that go-toml's encoder writes as a key.
type field struct {
	name string
	// index leads to it from the struct, through the structs it is embedded in.
	index []int
	// omitZero is the option of its tag that leaves it out when zero.
	omitZero bool
}

// zeroer is what the encoder asks a field left out when zero, when its type
// answers.
type zeroer interface{ IsZero() bool }

// fieldsOf are the fields of a struct type that the encoder writes, chosen as it
// chooses them, which is not as encoding/json does. Of two fields of one name the
// less deeply embedded is written, and of two as deep, the first.
func fieldsOf(of reflect.Type) []field {
	var found []field

	gather(&found, of, nil, map[reflect.Type]bool{})

	first := make(map[string]int, len(found))

	for place := range found {
		named := found[place].name

		earlier, seen := first[named]
		if !seen {
			first[named] = place

			continue
		}

		if len(found[place].index) < len(found[earlier].index) {
			found[earlier].name, first[named] = "", place
		} else {
			found[place].name = ""
		}
	}

	return slices.DeleteFunc(found, func(hidden field) bool { return hidden.name == "" })
}

// gather adds the fields of a struct type, in their order. Only the tag "-" alone
// leaves a field out: "-," names it "-". A struct embedded under no name of its
// own, or a pointer to one, gives its fields in its place, whether its type is
// exported or not, and one already being gathered gives none. Any other field is
// written when it is exported, and an embedded interface whatever its type.
func gather(found *[]field, structure reflect.Type, through []int, gathering map[reflect.Type]bool) {
	if gathering[structure] {
		return
	}

	gathering[structure] = true
	defer delete(gathering, structure)

	for place := range structure.NumField() {
		described := structure.Field(place)

		tag := described.Tag.Get("toml")
		if tag == "-" {
			continue
		}

		name, options, _ := strings.Cut(tag, ",")

		index := append(slices.Clone(through), place)

		if embedded, spread := spreads(described, name); spread {
			gather(found, embedded, index, gathering)

			continue
		}

		if !described.IsExported() && (!described.Anonymous || described.Type.Kind() != reflect.Interface) {
			continue
		}

		if name == "" {
			name = described.Name
		}

		*found = append(*found, field{
			name:     name,
			index:    index,
			omitZero: slices.Contains(strings.Split(options, ","), "omitzero"),
		})
	}
}

// spreads tells whether a field gives the fields of a struct in its place, and of
// which: one that embeds a struct, or a pointer to one, under no name of its own.
func spreads(described reflect.StructField, name string) (reflect.Type, bool) {
	embedded := described.Type
	if embedded.Kind() == reflect.Pointer {
		embedded = embedded.Elem()
	}

	return embedded, described.Anonymous && name == "" && embedded.Kind() == reflect.Struct
}

// agreed are the fields of a struct type that the encoder writes, when they are
// the fields the decoder reads and under the same keys. A struct of any other type
// is refused: written, it would not read back into itself. The two part on a key
// of two fields embedded at different depths, on an embedded field that is no
// struct, which the decoder reads from no key, and on a struct embedded under a
// name whose type is not exported, which the encoder leaves out.
func agreed(structure reflect.Type) ([]field, error) {
	written, read := fieldsOf(structure), keys.Of(structure)

	for _, described := range written {
		index, known := read[described.name]

		switch {
		case !known:
			return nil, parted(structure, described.name, "is written from a field that is read from no key")
		case !slices.Equal(index, described.index):
			return nil, parted(structure, described.name, "is written from one field and read into another")
		}

		delete(read, described.name)
	}

	if len(read) > 0 {
		return nil, parted(
			structure,
			slices.Min(slices.Collect(maps.Keys(read))),
			"is read into a field that is not written",
		)
	}

	return written, nil
}

func parted(structure reflect.Type, key, how string) error {
	return fmt.Errorf("%w: the key %s of %s %s", errParted, strconv.Quote(key), structure, how)
}

// held is what the fields of a struct hold that the encoder writes. A field
// reached through an embedded pointer to nothing is left out, as is one that is a
// nil interface, pointer or map, which is how a struct says a key is not there,
// and one its tag leaves out when zero. One its tag leaves out when empty is not:
// what is empty holds nothing that is refused, but a struct the decoder reads
// otherwise, which is empty by the fields the encoder looks at and may hold a
// value in another.
func held(value reflect.Value) ([]reflect.Value, error) {
	fields, err := agreed(value.Type())
	if err != nil {
		return nil, err
	}

	var written []reflect.Value

	for _, described := range fields {
		within := reach(value, described.index)
		if unset(within) {
			continue
		}

		if described.omitZero {
			left, err := zero(within)
			if err != nil {
				return nil, err
			}

			if left {
				continue
			}
		}

		written = append(written, within)
	}

	return written, nil
}

// reach follows an index from a struct to a field of it, through the pointers to
// the structs it is embedded in. One that points at nothing is as far as it goes,
// and what it returns: a field that is not set.
func reach(value reflect.Value, index []int) reflect.Value {
	for step, place := range index {
		for step > 0 && value.Kind() == reflect.Pointer {
			if value.IsNil() {
				return value
			}

			value = value.Elem()
		}

		value = value.Field(place)
	}

	return value
}

func unset(value reflect.Value) bool {
	switch value.Kind() { //nolint:exhaustive // nothing else is nil.
	case reflect.Interface, reflect.Pointer, reflect.Map:
		return value.IsNil()
	default:
		return false
	}
}

// zero tells whether the encoder leaves a field out as zero: by what its type
// answers when it has an IsZero, on the value or on a pointer to it, and by its
// being the zero of its type when it has none. An IsZero that panics is the
// refusal of the value, as the panic of the method that writes one is (encoded):
// it is the one method of a value that is called here before the encoder.
func zero(value reflect.Value) (left bool, err error) {
	answers := reflect.TypeFor[zeroer]()

	switch {
	case !value.Type().Implements(answers) && !reflect.PointerTo(value.Type()).Implements(answers):
		return value.IsZero(), nil
	case !value.Type().Implements(answers):
		// The method is on the pointer, and a field need not have an address.
		addressed := reflect.New(value.Type())
		addressed.Elem().Set(value)
		value = addressed
	}

	asked, _ := reflect.TypeAssert[zeroer](value)

	defer func() {
		if caught := recover(); caught != nil {
			left, err = false, fmt.Errorf("%w: %v", errPanic, caught)
		}
	}()

	return asked.IsZero(), nil
}

// textual tells whether a type writes itself as text, on the value or on a
// pointer to it: a time does.
func textual(of reflect.Type) bool {
	text := reflect.TypeFor[encoding.TextMarshaler]()

	return of.Implements(text) || reflect.PointerTo(of).Implements(text)
}
