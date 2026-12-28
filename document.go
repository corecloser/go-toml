package toml

import (
	"bytes"
	"errors"
	"strconv"
	"strings"

	gotoml "github.com/pelletier/go-toml/v2"

	"go.farcloser.world/toml/internal/position"
	"go.farcloser.world/toml/internal/syntax"
)

// LocalDate is a TOML local date, a day in no zone: what one decodes as into an
// untyped value ([any] or a map), and what an edit writes as one. Its fields are
// Year, Month and Day. String and MarshalText spell it as TOML does, UnmarshalText
// reads that spelling, and AsTime returns its midnight in a zone.
//
// LocalDate, [LocalTime] and [LocalDateTime] are the decoder's own types under this
// package's names. Of them this package promises the fields and methods their
// documentation here names, and nothing else they may come to carry.
type LocalDate = gotoml.LocalDate

// LocalTime is a TOML local time, a time of no day in no zone, as decoded into an
// untyped value and as an edit writes one. Its fields are Hour, Minute, Second,
// Nanosecond and Precision, the number of digits its fraction of a second is
// written with: as many as it takes, when zero. String and MarshalText spell it as
// TOML does, and UnmarshalText reads that spelling.
type LocalTime = gotoml.LocalTime

// LocalDateTime is a TOML local date-time, a [LocalDate] and a [LocalTime] in no
// zone, as decoded into an untyped value and as an edit writes one. String and
// MarshalText spell it as TOML does, UnmarshalText reads that spelling, and AsTime
// returns it in a zone. An
// offset date-time decodes as a [time.Time].
type LocalDateTime = gotoml.LocalDateTime

// Document is a parsed TOML document, every byte of it kept. The zero Document is
// the empty document.
type Document struct {
	root *syntax.Node
}

// Parse parses src, which must be TOML 1.1, its tables and arrays nested no more than
// a hundred deep. The document keeps its own copy of src. The time Parse takes can
// grow with the square of the keys of the document, as it does for one table of many
// keys: bound the size of a document that is not trusted.
func Parse(src []byte) (*Document, error) {
	src = bytes.Clone(src)

	if _, err := validate(src); err != nil {
		return nil, err
	}

	root, err := syntax.Parse(src)
	if err != nil {
		return nil, internal(err)
	}

	return &Document{root: root}, nil
}

// Bytes returns the document as text: the input to Parse, byte for byte, for a
// document that has not been changed.
func (d *Document) Bytes() []byte {
	var buf bytes.Buffer

	d.tree().Write(&buf)

	return buf.Bytes()
}

// SchemaDirective returns the schema the document names, as written, if its first
// line that is not blank is a "#:schema <location>" comment. Where the location is relative to is the
// caller's to say: the document's own file, for tomlfmt. No edit moves or removes
// that line: a key or a table goes below it, and it is not among the comments
// that go with the first of them. A "#:schema" comment on a later line is no
// directive, and becomes one once it is the first line that is not blank: after
// [Document.Delete] of what is above it, or [Document.Format] with a [WithOrder]
// that moves the key below it, and the comment with it, to the top.
func (d *Document) SchemaDirective() (string, bool) {
	return syntax.Directive(d.tree())
}

// Decode reads the document into value, as [Decode] does.
func (d *Document) Decode(value any) error {
	return Decode(d.Bytes(), value)
}

// tree returns the document's syntax tree: an empty one for the zero Document.
func (d *Document) tree() *syntax.Node {
	if d.root == nil {
		return &syntax.Node{Kind: syntax.KindDocument, Children: []*syntax.Node{}}
	}

	return d.root
}

// Decode reads src, which must be TOML 1.1, into value, a pointer. A key value has no field
// for is an error, as is a value its field cannot hold: an integer into a string or
// a boolean, an integer out of its field's range. An integer is accepted into a
// float field. As with [Parse], the time can grow with the square of the keys of the
// document.
//
// A key with no field is reported at the key itself, named up to it and no further,
// the first of the document, with how many others there are: a table no field takes
// is one key, whatever the document writes into it.
//
// A field's key is the name its toml tag gives it, or else its Go name, and a key is
// a field's only when it is that, case included: NAME has no field whose key is
// name.
//
// A slice or an array holds an array, and the tables of an array of tables. A table
// that is not one of those is an error into it: [items] into a slice, where
// [[items]] is meant.
//
// An array of more elements than the Go array it is read into is an error: none is
// dropped.
//
// A date-time, a date or a time in no zone is an error into a time.Time, which is
// an instant: [LocalDateTime], [LocalDate] and [LocalTime] hold them.
//
// A table is an error into a time.Time, a [LocalDateTime], a [LocalDate] or a
// [LocalTime], and into a struct that has an UnmarshalText and no field a key is
// read into, as a big.Int or a netip.Addr is: none is written as a table.
//
// Two keys of a table that are one key of the map the table is read into are an
// error, as a key written twice is: 1 and 01 into a map keyed by an integer, 1 and
// 1.0 into one keyed by a float. The second is the one refused, and nothing under
// either is checked.
//
// A struct of a type that is not exported, embedded by a pointer, is read only
// through a pointer that is set: a key of it is an error into a nil one, which
// nothing can set. Embedded under a name of its own, it is read only from a table
// of its own, [name]: written any other way, its key is an error whatever the
// pointer.
//
// A type that is not exported, embedded under a name, is handed neither a text nor
// a time to read: one with an UnmarshalText and a field a key is read into is read
// from a table as any struct is, and its key is an error written any other way. The
// key of one that is a date or a time is an error however it is written.
//
// Those errors are what reflection refuses the decoder, in reflection's words. A
// value that panics with those very words as it reads a text is not told from
// reflection, and its panic is such an error too; any other panic of a value's is
// Decode's.
func Decode(src []byte, value any) error {
	read, err := validate(src)
	if err != nil {
		return err
	}

	if err := fill(src, value); err != nil {
		return err
	}

	return exact(src, read, value)
}

// unexported is how what reflection panics with ends, when it is asked for what a
// field that is not exported does not give: to set it, and what it holds.
func unexported() [2]string {
	return [...]string{
		"using value obtained using unexported field",
		"cannot return value obtained from unexported field or method",
	}
}

// fill has the decoder underneath read src into value, and makes an [Error] of what
// it refuses. That decoder panics where reflection refuses it a field: that panic
// is an error here, in reflection's words, and any other goes on as it is, the
// decoder's own or the value's.
func fill(src []byte, value any) (err error) {
	defer func() {
		stopped := recover()
		if stopped == nil {
			return
		}

		text, said := stopped.(string)
		for _, ending := range unexported() {
			if said && strings.HasSuffix(text, ending) {
				err = &Error{Err: ErrDecode, Msg: text}

				return
			}
		}

		panic(stopped)
	}()

	// The decoder is not asked to refuse a key no field takes: it builds each such
	// refusal from the whole document, and the check finds them in one walk.
	if err := gotoml.Unmarshal(src, value); err != nil {
		return wrap(src, err, ErrDecode)
	}

	return nil
}

// validate returns src decoded into an untyped value, when it is TOML this package
// reads.
func validate(src []byte) (map[string]any, error) {
	var read map[string]any

	if err := gotoml.Unmarshal(src, &read); err != nil {
		return nil, wrap(src, err, ErrInvalid)
	}

	if tooDeep(read) {
		return nil, &Error{Err: ErrInvalid, Msg: errDeep}
	}

	return read, nil
}

// deepest is how many tables and arrays a document may nest, its root not counted.
// What formatting writes grows with the square of it.
const deepest = 100

const errDeep = "tables and arrays nested more than 100 deep"

// tooDeep reports whether a decoded document nests tables and arrays past deepest.
func tooDeep(doc map[string]any) bool {
	return nests(doc, deepest+1)
}

// nests reports whether value nests tables and arrays, itself counted, more than
// room deep.
func nests(value any, room int) bool {
	switch held := value.(type) {
	case map[string]any:
		for _, member := range held {
			if room == 0 || nests(member, room-1) {
				return true
			}
		}
	case []any:
		for _, element := range held {
			if room == 0 || nests(element, room-1) {
				return true
			}
		}
	default:
		return false
	}

	return room == 0
}

// wrap turns a go-toml error about src into an [Error] wrapping sentinel.
func wrap(src []byte, err, sentinel error) error {
	if decode, ok := errors.AsType[*gotoml.DecodeError](err); ok {
		line, byteColumn := decode.Position()

		return &Error{
			Err:    sentinel,
			Line:   line,
			Column: position.Column(src, line, byteColumn),
			Key:    decode.Key(),
			Msg:    position.NameCharacter(strings.TrimPrefix(decode.Error(), "toml: "), src, line, byteColumn),
		}
	}

	return &Error{Err: sentinel, Msg: strings.TrimPrefix(err.Error(), "toml: ")}
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}

	return strconv.Itoa(n) + " " + word + "s"
}

// internal turns the syntax tree failing on a document the decoder accepted into an
// [Error] wrapping [ErrInternal]: a bug here, never the input's fault.
func internal(err error) error {
	location, ok := errors.AsType[*syntax.Error](err)
	if !ok {
		return &Error{Err: ErrInternal, Msg: err.Error()}
	}

	return &Error{
		Err:    ErrInternal,
		Line:   location.Line,
		Column: location.Column,
		Msg:    "the syntax tree failed on a document the decoder accepted: " + location.Msg,
	}
}
