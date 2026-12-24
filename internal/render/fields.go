package render

import (
	"encoding"
	"reflect"
	"slices"
	"strings"
)

// field is a field of a struct that go-toml's encoder writes as a key.
type field struct {
	name string
	// index leads to it from the struct, through the structs it is embedded in.
	index []int
	// omitEmpty and omitZero are the options of its tag that leave it out.
	omitEmpty, omitZero bool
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

		asked := strings.Split(options, ",")

		*found = append(*found, field{
			name:      name,
			index:     index,
			omitEmpty: slices.Contains(asked, "omitempty"),
			omitZero:  slices.Contains(asked, "omitzero"),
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

// held is what the fields of a struct hold that the encoder writes. A field
// reached through an embedded pointer to nothing is left out, as is one that is a
// nil interface, pointer or map, which is how a struct says a key is not there,
// and one its tag leaves out when empty or zero.
func held(value reflect.Value) ([]reflect.Value, error) {
	var written []reflect.Value

	for _, described := range fieldsOf(value.Type()) {
		within := reach(value, described.index)
		if unset(within) || described.omitEmpty && empty(within) {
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

// empty tells whether the encoder leaves a field out as empty. A struct that
// writes itself as text is empty when it is the zero of its type, and any other
// when each field it would write is.
func empty(value reflect.Value) bool {
	switch {
	case value.CanInt():
		return value.Int() == 0
	case value.CanUint():
		return value.Uint() == 0
	case value.CanFloat():
		return value.Float() == 0
	}

	switch value.Kind() { //nolint:exhaustive // nothing else is ever empty.
	case reflect.Bool:
		return !value.Bool()
	case reflect.String, reflect.Map, reflect.Slice, reflect.Array:
		return value.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return value.IsNil()
	case reflect.Struct:
		if textual(value.Type()) {
			return value.IsZero()
		}

		for _, described := range fieldsOf(value.Type()) {
			if !empty(reach(value, described.index)) {
				return false
			}
		}

		return true
	default:
		return false
	}
}

// zero tells whether the encoder leaves a field out as zero: by what its type
// answers when it has an IsZero, on the value or on a pointer to it, and by its
// being the zero of its type when it has none. The encoder cannot ask a value
// that an embedded interface of an unexported type holds.
func zero(value reflect.Value) (bool, error) {
	answers := reflect.TypeFor[zeroer]()

	switch {
	case !value.Type().Implements(answers) && !reflect.PointerTo(value.Type()).Implements(answers):
		return value.IsZero(), nil
	case !value.CanInterface():
		return false, errSealed
	case !value.Type().Implements(answers):
		// The method is on the pointer, and a field need not have an address.
		addressed := reflect.New(value.Type())
		addressed.Elem().Set(value)
		value = addressed
	}

	asked, _ := reflect.TypeAssert[zeroer](value)

	return asked.IsZero(), nil
}

// textual tells whether a type writes itself as text, on the value or on a
// pointer to it: a time does.
func textual(of reflect.Type) bool {
	text := reflect.TypeFor[encoding.TextMarshaler]()

	return of.Implements(text) || reflect.PointerTo(of).Implements(text)
}
