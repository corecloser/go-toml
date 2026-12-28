package toml

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.farcloser.world/toml/internal/syntax"
)

var (
	// ErrInvalid is wrapped by every error about input this package does not read:
	// input that is not TOML 1.1, or that nests tables and arrays more than a hundred
	// deep, or that holds a time whose second is 60, a leap second, which TOML 1.1
	// allows and the decoder underneath refuses.
	ErrInvalid = errors.New("invalid TOML")
	// ErrDecode is wrapped by every error about a valid document that does not fit
	// the Go value it is decoded into.
	ErrDecode = errors.New("TOML does not fit the value")
	// ErrInternal is wrapped by an error that is a bug in this package, not a fault of
	// the input: the syntax tree failing on a document the decoder accepted.
	ErrInternal = errors.New("internal error in go.farcloser.world/toml")
)

// Error is a failure at a place in a document.
//
// Its text, what Error returns, is one line of printable characters, whatever the
// document holds: a part of the key that is not a bare key is quoted as Go quotes a
// string, and a character of the message that does not print is written as its
// escape. Key and Msg themselves hold the document's characters as they are.
//
// A key written twice in an inline table is reported where that table is held, not
// where the second key is: Line, Column and Key are those of the key-value whose
// value holds the table, the outermost when inline tables nest, and Msg alone names
// the key.
type Error struct {
	// Err is the sentinel the failure wraps: ErrInvalid, ErrDecode or ErrInternal, and
	// for an edit that is refused ErrNotFound, ErrConflict or ErrValue. For a
	// violation of a schema it is the schema package's ErrViolation.
	Err error
	// Line and Column are 1-based, Column counting characters; both are zero when the
	// failure has no single place.
	Line   int
	Column int
	// Key is the dotted key the failure concerns, when there is one; for a violation
	// and for an edit that is refused, an array's element is its index, in decimal.
	Key []string
	// Msg says what is wrong.
	Msg string
}

func (e *Error) Error() string {
	var text strings.Builder

	text.WriteString(e.Err.Error())

	if e.Line > 0 {
		fmt.Fprintf(&text, ": line %d, column %d", e.Line, e.Column)
	}

	for place, part := range e.Key {
		if place == 0 {
			text.WriteString(", key ")
		} else {
			text.WriteByte('.')
		}

		text.WriteString(named(part))
	}

	text.WriteString(": ")

	// What is wrong is said with words of the document's, a key or a value, which
	// may hold a line break or what drives a terminal.
	for _, char := range e.Msg {
		if strconv.IsPrint(char) {
			text.WriteRune(char)
		} else {
			quoted := strconv.QuoteRune(char)
			text.WriteString(quoted[1 : len(quoted)-1])
		}
	}

	return text.String()
}

// named is a part of a key as an error names it: bare when it is a bare key, and
// otherwise quoted as Go quotes a string, which escapes more than TOML does: every
// character that does not print, a line separator and a change of direction among
// them.
func named(part string) string {
	if part == "" {
		return `""`
	}

	for at := range len(part) {
		if !syntax.IsBareKeyByte(part[at]) {
			return strconv.Quote(part)
		}
	}

	return part
}

func (e *Error) Unwrap() error {
	return e.Err
}
