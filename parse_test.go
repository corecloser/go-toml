package toml_test

import (
	"errors"
	"strings"
	"testing"

	"go.farcloser.world/toml"
)

// TestParseRoundTripAtEndOfInput covers what toml-test's valid cases do not: a
// document that ends in a value, with no line ending after it.
func TestParseRoundTripAtEndOfInput(t *testing.T) {
	t.Parallel()

	const input = "a = 1"

	doc, err := toml.Parse([]byte(input))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if got := string(doc.Bytes()); got != input {
		t.Fatalf("the round trip changed the document: %q became %q", input, got)
	}
}

func TestParseKeepsItsOwnCopy(t *testing.T) {
	t.Parallel()

	input := []byte("a = 1\n")

	doc, err := toml.Parse(input)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	input[4] = '2'

	if got := string(doc.Bytes()); got != "a = 1\n" {
		t.Fatalf("the document changed with the caller's slice: %q", got)
	}
}

func TestParseRefusesInvalidInput(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		input        string
		line, column int
	}{
		"duplicate key":        {"a = 1\na = 2\n", 2, 1},
		"missing value":        {"a =\n", 1, 4},
		"unterminated string":  {"a = \"x\n", 1, 7},
		"bare carriage return": {"a = 1\r", 1, 6},
		"table redefined":      {"[t]\n[t]\n", 2, 2},
		"column in characters": {"s = \"ééé\" x\n", 1, 11},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := toml.Parse([]byte(tc.input))
			if !errors.Is(err, toml.ErrInvalid) {
				t.Fatalf("Parse(%q) = %v, want an error wrapping ErrInvalid", tc.input, err)
			}

			var located *toml.Error
			if !errors.As(err, &located) {
				t.Fatalf("Parse(%q) = %v, want a *toml.Error", tc.input, err)
			}

			if located.Line != tc.line || located.Column != tc.column {
				t.Fatalf("Parse(%q) at line %d, column %d; want line %d, column %d",
					tc.input, located.Line, located.Column, tc.line, tc.column)
			}
		})
	}
}

// TestParseNamesTheCharacter holds a message to the character the document holds
// where it fails, and to the byte when it is none: the decoder underneath names the
// byte as a character of its value.
func TestParseNamesTheCharacter(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		input, named string
	}{
		"two-byte character":         {"a = é\n", "unexpected character U+00E9 'é' at start of value"},
		"three-byte character":       {"a = 1 €\n", "expected newline but got U+20AC '€'"},
		"single-byte":                {"a = 1 x\n", "expected newline but got U+0078 'x'"},
		"at the start of a key":      {"é = 1\n", "invalid character at start of key: U+00E9 'é'"},
		"escaped":                    {"a = \"\\é\"\n", "invalid escape character U+00E9 'é'"},
		"escaped, of three bytes":    {"a = \"\\€\"\n", "invalid escape character U+20AC '€'"},
		"escaped, of four bytes":     {"a = \"\"\"\\😀\"\"\"\n", "invalid escape character U+1F600 '😀'"},
		"escaped in a key":           {"\"\\é\" = 1\n", "invalid escape character U+00E9 'é'"},
		"escaped, of one byte":       {"a = \"\\q\"\n", "invalid escape character U+0071 'q'"},
		"a backslash":                {"a = \\\n", "unexpected character U+005C '\\' at start of value"},
		"a byte that is none":        {"a = \xff\n", "unexpected character 0xFF (not UTF-8) at start of value"},
		"a character cut short":      {"a = \xc3\n", "unexpected character 0xC3 (not UTF-8) at start of value"},
		"a byte at the start":        {"\xe9 = 1\n", "invalid character at start of key: 0xE9 (not UTF-8)"},
		"an escaped byte":            {"a = \"\\\xff\"\n", "invalid escape character 0xFF (not UTF-8)"},
		"an escape that ends it all": {"a = \"\\", ""},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := toml.Parse([]byte(tc.input))
			if !errors.Is(err, toml.ErrInvalid) || !strings.HasSuffix(err.Error(), tc.named) {
				t.Fatalf("Parse(%q) = %v, want an error saying %s", tc.input, err, tc.named)
			}
		})
	}
}
