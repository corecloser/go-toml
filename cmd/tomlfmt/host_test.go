package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestSchemaAtARelativePath holds tomlfmt to reading a schema, and a file, named
// relative to its working directory, on every system: where only a path on a
// drive letter is read, a relative one names no drive until it is made absolute.
func TestSchemaAtARelativePath(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeBeside(t, dir, "schema.json", orderSchema)
	path := writeBeside(t, dir, "config.toml", "name = \"n\"\nb = 1\na = 2\n")

	if got := tomlfmtIn(
		t,
		dir,
		"",
		"--schema",
		"schema.json",
		"config.toml",
	); got.code != exitDone ||
		got.stderr != "" {
		t.Fatalf("tomlfmt --schema schema.json config.toml = %+v, want exit 0", got)
	}

	if content, want := readFile(t, path), "a = 2\nb = 1\nname = \"n\"\n"; content != want {
		t.Fatalf("the file holds %q, want %q", content, want)
	}

	writeBeside(t, dir, "named.toml", "#:schema schema.json\nb = 1\na = 2\n")

	if got := tomlfmtIn(t, dir, "", "named.toml"); got.code != exitDone || got.stderr != "" {
		t.Fatalf("tomlfmt named.toml = %+v, want exit 0", got)
	}

	if content, want := readFile(
		t,
		filepath.Join(dir, "named.toml"),
	), "#:schema schema.json\na = 2\nb = 1\n"; content != want {
		t.Fatalf("the file holds %q, want %q", content, want)
	}
}

// TestSchemaNeverReadFromAnotherHost holds tomlfmt, on Windows, to refusing a
// directive whose path names a host: the document would choose where tomlfmt
// connects.
func TestSchemaNeverReadFromAnotherHost(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "windows" {
		t.Skip("only a Windows path names a host")
	}

	for _, location := range []string{"//host.invalid/share/s.json", `\\host.invalid\share\s.json`} {
		path := writeFile(t, "#:schema "+location+"\na = 1\n", 0o644)

		got := tomlfmt(t, "", path)
		if got.code != exitInvalid || !strings.Contains(got.stderr, "never fetched") {
			t.Errorf(
				"tomlfmt on a directive naming %s = %+v, want exit 2 saying a schema is never fetched",
				location,
				got,
			)
		}

		if after := readFile(t, path); !strings.HasPrefix(after, "#:schema") || !strings.Contains(after, "a = 1") {
			t.Errorf("tomlfmt wrote the file it refused: %q", after)
		}
	}
}
