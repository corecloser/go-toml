package toml

import (
	"math"
	"time"

	gotoml "github.com/pelletier/go-toml/v2"

	"go.farcloser.world/toml/internal/format"
	"go.farcloser.world/toml/internal/order"
)

// Format returns the document in the canonical layout: one space around "=", no
// indentation outside collections, one blank line before each table, runs of blank
// lines collapsed to one, arrays and inline tables on one line when they hold no
// comment, have no comma after their last element and fit in 100 columns, otherwise
// one element per line with a trailing comma and the blank lines between elements
// kept as one, comments kept where they were, less the spaces and tabs at their
// end, keys unquoted where TOML allows, values spelled as they were; keys in the
// order written, unless [WithOrder] orders them. The result is checked to mean
// what the document means; one that does not is an [ErrInternal] error, never
// returned.
func (d *Document) Format(opts ...Option) ([]byte, error) {
	root := d.tree()

	if asked := chosen(opts); asked.order != nil {
		document, err := validate(d.Bytes())
		if err != nil {
			return nil, err
		}

		if sort := order.Held(asked.order(document)); sort != nil {
			root = order.Keys(root, sort)
		}
	}

	formatted := format.Document(root)

	if err := sameMeaning(d.Bytes(), formatted); err != nil {
		return nil, err
	}

	return formatted, nil
}

func sameMeaning(original, formatted []byte) error {
	var before, after map[string]any

	if err := gotoml.Unmarshal(original, &before); err != nil {
		return wrap(original, err, ErrInvalid)
	}

	if err := gotoml.Unmarshal(formatted, &after); err != nil {
		return &Error{Err: ErrInternal, Msg: "formatting produced a document that is not TOML: " + err.Error()}
	}

	if !equal(before, after) {
		return &Error{Err: ErrInternal, Msg: "formatting changed what the document means"}
	}

	return nil
}

// equal compares decoded values, NaN equal to itself.
func equal(left, right any) bool {
	switch value := left.(type) {
	case map[string]any:
		other, ok := right.(map[string]any)

		return ok && equalTables(value, other)
	case []any:
		other, ok := right.([]any)

		return ok && equalArrays(value, other)
	case float64:
		other, ok := right.(float64)

		return ok && (value == other || math.IsNaN(value) && math.IsNaN(other))
	case time.Time:
		other, ok := right.(time.Time)

		return ok && value.Equal(other)
	default:
		return left == right
	}
}

func equalTables(left, right map[string]any) bool {
	if len(left) != len(right) {
		return false
	}

	for key, value := range left {
		other, found := right[key]
		if !found || !equal(value, other) {
			return false
		}
	}

	return true
}

func equalArrays(left, right []any) bool {
	if len(left) != len(right) {
		return false
	}

	for i := range left {
		if !equal(left[i], right[i]) {
			return false
		}
	}

	return true
}
