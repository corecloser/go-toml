package schema

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"go.farcloser.world/toml"
	"go.farcloser.world/toml/internal/locate"
	"go.farcloser.world/toml/internal/syntax"
)

// Violations is every place a document breaks its schema, in document order, each a
// [toml.Error] whose Err is [ErrViolation].
//
//nolint:errname // a list of violations, each an Error; "ViolationErrors" would say less
type Violations []*toml.Error

func (v Violations) Error() string {
	lines := make([]string, 0, len(v))

	for _, violation := range v {
		lines = append(lines, violation.Error())
	}

	return strings.Join(lines, "\n")
}

func (v Violations) Unwrap() []error {
	errs := make([]error, 0, len(v))

	for _, violation := range v {
		errs = append(errs, violation)
	}

	return errs
}

// Validate checks doc against the schema. It returns nil when the document is
// valid, [Violations] when it is not, each at the key, header or element that
// writes the value. On no schema, a nil one or the zero [Schema], it returns an
// error wrapping [ErrInvalid]: a document nothing checked is not one found valid.
func (s *Schema) Validate(doc *toml.Document) error {
	if s.none() {
		return fmt.Errorf("%w: there is no schema to validate against", ErrInvalid)
	}

	var decoded map[string]any
	if err := doc.Decode(&decoded); err != nil {
		return fmt.Errorf("read the document: %w", err)
	}

	found := s.violations(instance(decoded))
	if len(found) == 0 {
		return nil
	}

	root, err := syntax.Parse(doc.Bytes())
	if err != nil {
		return &toml.Error{
			Err: toml.ErrInternal,
			Msg: "the syntax tree failed on a document the decoder accepted: " + err.Error(),
		}
	}

	index := locate.New(root)
	violations := make(Violations, 0, len(found))

	for _, each := range found {
		line, column := index.Find(each.path)
		violations = append(
			violations,
			&toml.Error{Err: ErrViolation, Line: line, Column: column, Key: each.path, Msg: each.msg},
		)
	}

	slices.SortStableFunc(violations, func(a, b *toml.Error) int {
		return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column))
	})

	return violations
}

// violation is a value breaking the schema: where, by keys and array indices, and
// how.
type violation struct {
	path []string
	msg  string
}

// instance turns a decoded document into the JSON data model a schema describes: a
// date-time, a date or a time becomes its RFC 3339 text. Arrays and tables are
// copied, the document left as it is.
func instance(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		table := make(map[string]any, len(typed))

		for key, member := range typed {
			table[key] = instance(member)
		}

		return table
	case []any:
		array := make([]any, len(typed))

		for i, element := range typed {
			array[i] = instance(element)
		}

		return array
	case time.Time:
		return typed.Format(time.RFC3339Nano)
	case toml.LocalDate:
		return typed.String()
	case toml.LocalTime:
		return typed.String()
	case toml.LocalDateTime:
		return typed.String()
	default:
		return value
	}
}

// violations returns every violation of the schema by read, which [instance] made.
func (s *Schema) violations(read any) []violation {
	err := s.root.Validate(read)

	failure, ok := errors.AsType[*jsonschema.ValidationError](err)
	if !ok {
		return nil
	}

	var found []violation

	collect(failure, message.NewPrinter(language.English), &found)

	return found
}

// collect gathers the violations a failure holds: its causes, down to those that
// have none; an additional property each at its own key; a failed anyOf or oneOf as
// one violation, its branches' failures said in its message.
func collect(failure *jsonschema.ValidationError, printer *message.Printer, into *[]violation) {
	switch failed := failure.ErrorKind.(type) {
	case *kind.AdditionalProperties:
		for _, property := range failed.Properties {
			*into = append(*into, violation{
				path: append(slices.Clone(failure.InstanceLocation), property),
				msg:  "not allowed: the schema has no property for it",
			})
		}

		return
	case *kind.AnyOf, *kind.OneOf:
		if len(failure.Causes) == 0 {
			break
		}

		var branches []violation

		for _, cause := range failure.Causes {
			collect(cause, printer, &branches)
		}

		reasons := make([]string, 0, len(branches))

		for _, branch := range branches {
			reason := branch.msg
			if inner := branch.path[len(failure.InstanceLocation):]; len(inner) > 0 {
				reason = strings.Join(inner, ".") + ": " + reason
			}

			reasons = append(reasons, reason)
		}

		*into = append(*into, violation{
			path: failure.InstanceLocation,
			msg:  failure.ErrorKind.LocalizedString(printer) + ": " + strings.Join(reasons, "; "),
		})

		return
	}

	if len(failure.Causes) == 0 {
		*into = append(
			*into,
			violation{path: failure.InstanceLocation, msg: failure.ErrorKind.LocalizedString(printer)},
		)

		return
	}

	for _, cause := range failure.Causes {
		collect(cause, printer, into)
	}
}
