// Package keys is the keys of a struct type's fields as go-toml's decoder reads
// them.
package keys

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
)

// Of are the keys of a struct type's fields as the decoder knows them, each with
// the index of its field: the name its toml tag gives it, or else its own. The
// fields of a struct embedded under no name of its own are the struct's, after its
// own and each embedded struct's wholly before the next's: of two fields of one key
// the struct's own is the one read, and of two embedded, the one under the first
// embedded, however deep.
func Of(structure reflect.Type) map[string][]int {
	keys := map[string][]int{}

	gather(keys, structure, nil, map[reflect.Type]bool{})

	return keys
}

func gather(keys map[string][]int, structure reflect.Type, through []int, gathering map[reflect.Type]bool) {
	if gathering[structure] {
		return
	}

	gathering[structure] = true
	defer delete(gathering, structure)

	var spread []reflect.StructField

	for described := range structure.Fields() {
		tag := described.Tag.Get("toml")
		name, _, _ := strings.Cut(tag, ",")

		switch {
		case tag == "-":
		case described.Anonymous && pointed(described.Type).Kind() != reflect.Struct:
		case described.Anonymous && name == "":
			spread = append(spread, described)
		case !described.Anonymous && !described.IsExported():
		default:
			name = cmp.Or(name, described.Name)
			if _, taken := keys[name]; !taken {
				keys[name] = slices.Concat(through, described.Index)
			}
		}
	}

	for _, embedded := range spread {
		gather(keys, pointed(embedded.Type), slices.Concat(through, embedded.Index), gathering)
	}
}

// pointed is the type a pointer type points to, and any other type itself.
func pointed(described reflect.Type) reflect.Type {
	if described.Kind() == reflect.Pointer {
		return described.Elem()
	}

	return described
}
