package suite_test

import (
	"bytes"
	"io/fs"
	"strings"
	"testing"

	tomltest "github.com/toml-lang/toml-test/v2"

	"go.farcloser.world/toml"
)

// TestFormatSuite formats every valid case of toml-test: the result must mean the same
// (Format checks it) and be a fixed point.
func TestFormatSuite(t *testing.T) {
	t.Parallel()

	cases := tomltest.TestCases()

	err := fs.WalkDir(cases, "valid", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".toml") {
			return err
		}

		input, err := fs.ReadFile(cases, path)
		if err != nil {
			return err
		}

		doc, err := toml.Parse(input)
		if err != nil {
			return nil //nolint:nilerr // a case of a TOML version this package does not read
		}

		t.Run(path, func(t *testing.T) {
			t.Parallel()

			once, err := doc.Format()
			if err != nil {
				t.Fatalf("Format: %v\ninput:\n%s", err, input)
			}

			again, err := toml.Parse(once)
			if err != nil {
				t.Fatalf("Parse of the formatted document: %v\nformatted:\n%s", err, once)
			}

			twice, err := again.Format()
			if err != nil {
				t.Fatalf("Format of the formatted document: %v", err)
			}

			if !bytes.Equal(once, twice) {
				t.Fatalf("Format is not idempotent:\nonce:\n%s\ntwice:\n%s", once, twice)
			}
		})

		return nil
	})
	if err != nil {
		t.Fatalf("walk the suite: %v", err)
	}
}
