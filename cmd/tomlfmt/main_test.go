package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// asCommand, set in the environment, makes the test binary run as tomlfmt: the
// tests drive the command through a process, as a user does.
const asCommand = "TOMLFMT_TEST_AS_COMMAND"

func TestMain(m *testing.M) {
	if os.Getenv(asCommand) == "1" {
		main()
	}

	m.Run()
}

const (
	unformatted = "a=1\n[t]\nb  =  2\n"
	canonical   = "a = 1\n\n[t]\nb = 2\n"
)

type result struct {
	code           int
	stdout, stderr string
}

func tomlfmt(t *testing.T, stdin string, args ...string) result {
	t.Helper()

	return tomlfmtIn(t, "", stdin, args...)
}

// tomlfmtIn runs tomlfmt with dir as its working directory, the test's own when
// dir is empty.
func tomlfmtIn(t *testing.T, dir, stdin string, args ...string) result {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), os.Args[0], args...)

	cmd.Dir = dir

	cmd.Env = append(os.Environ(), asCommand+"=1")
	cmd.Stdin = strings.NewReader(stdin)

	var stdout, stderr bytes.Buffer

	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err := cmd.Run()

	code := 0

	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatalf("run tomlfmt: %v", err)
	}

	return result{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func writeFile(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	return path
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return string(content)
}

func TestStandardInput(t *testing.T) {
	t.Parallel()

	got := tomlfmt(t, unformatted)
	if got.code != exitDone || got.stdout != canonical || got.stderr != "" {
		t.Fatalf("tomlfmt < input = %+v, want exit 0 and %q", got, canonical)
	}
}

func TestFileInPlace(t *testing.T) {
	t.Parallel()

	// Group-writable: the bit a common umask (022) clears from a file made anew.
	path := writeFile(t, unformatted, 0o664)

	if err := os.Chmod(path, 0o664); err != nil {
		t.Fatalf("chmod %s: %v", path, err)
	}

	if got := tomlfmt(t, "", path); got.code != exitDone || got.stdout != "" || got.stderr != "" {
		t.Fatalf("tomlfmt %s = %+v, want exit 0 and no output", path, got)
	}

	if content := readFile(t, path); content != canonical {
		t.Fatalf("the file holds %q, want %q", content, canonical)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}

	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o664 {
		t.Fatalf("the file's mode is %v, want it kept at 0664", info.Mode().Perm())
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("the directory holds %d entries (%v), want the file alone", len(entries), err)
	}
}

// TestFileBehindALink holds tomlfmt to writing the file a symbolic link names, and
// to leaving the link a link: one beside the file, one in another directory that
// names it by a relative path, and one that names another link.
func TestFileBehindALink(t *testing.T) {
	t.Parallel()

	path := writeFile(t, unformatted, 0o640)
	dir := filepath.Dir(path)

	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatalf("chmod %s: %v", path, err)
	}

	elsewhere := filepath.Join(dir, "elsewhere")
	if err := os.Mkdir(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}

	links := map[string]string{
		filepath.Join(dir, "beside.toml"):         filepath.Base(path),
		filepath.Join(elsewhere, "relative.toml"): filepath.Join("..", filepath.Base(path)),
		filepath.Join(elsewhere, "chained.toml"):  filepath.Join("..", "beside.toml"),
	}

	for link, target := range links {
		if err := os.Symlink(target, link); err != nil {
			// Windows lets only some accounts make a link.
			t.Skipf("no symbolic link can be made here: %v", err)
		}
	}

	for link := range links {
		if err := os.WriteFile(path, []byte(unformatted), 0o640); err != nil {
			t.Fatal(err)
		}

		if got := tomlfmt(t, "", "--check", link); got.code != exitDifferent {
			t.Fatalf("tomlfmt --check %s = %+v, want exit 1", link, got)
		}

		if got := tomlfmt(t, "", link); got.code != exitDone || got.stdout != "" || got.stderr != "" {
			t.Fatalf("tomlfmt %s = %+v, want exit 0 and no output", link, got)
		}

		if content := readFile(t, path); content != canonical {
			t.Fatalf("after tomlfmt %s the file holds %q, want %q", link, content, canonical)
		}

		for each := range links {
			if info, err := os.Lstat(each); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("after tomlfmt %s, %s is no longer a link: %v, %v", link, each, info, err)
			}
		}

		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			t.Fatalf("after tomlfmt %s the file is no regular file: %v, %v", link, info, err)
		}

		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
			t.Fatalf("after tomlfmt %s the file's mode is %v, want it kept at 0640", link, info.Mode().Perm())
		}
	}

	// A file reached through a linked directory is no link itself, and is
	// written at the name given.
	through := filepath.Join(elsewhere, "through")
	if err := os.Symlink(dir, through); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(unformatted), 0o640); err != nil {
		t.Fatal(err)
	}

	under := filepath.Join(through, filepath.Base(path))
	if got := tomlfmt(t, "", under); got.code != exitDone || got.stdout != "" || got.stderr != "" {
		t.Fatalf("tomlfmt %s = %+v, want exit 0 and no output", under, got)
	}

	if content := readFile(t, path); content != canonical {
		t.Fatalf("after tomlfmt %s the file holds %q, want %q", under, content, canonical)
	}

	if info, err := os.Lstat(through); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("after tomlfmt %s, %s is no longer a link: %v, %v", under, through, info, err)
	}

	for _, where := range []string{dir, elsewhere} {
		entries, err := os.ReadDir(where)
		if err != nil || len(entries) > 3 {
			t.Fatalf("%s holds %d entries (%v), want nothing left behind", where, len(entries), err)
		}
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()

	path := writeFile(t, unformatted, 0o644)

	got := tomlfmt(t, "", "--check", path)
	if got.code != exitDifferent || !strings.Contains(got.stdout, "--- "+path+"\n") ||
		!strings.Contains(got.stdout, "-a=1\n+a = 1\n") {
		t.Fatalf("tomlfmt --check %s = %+v, want exit 1 and the diff", path, got)
	}

	if content := readFile(t, path); content != unformatted {
		t.Fatalf("--check changed the file to %q", content)
	}

	formatted := writeFile(t, canonical, 0o644)
	if got := tomlfmt(t, "", "--check", formatted); got.code != exitDone || got.stdout != "" {
		t.Fatalf("tomlfmt --check on a formatted file = %+v, want exit 0 and no output", got)
	}
}

// TestFlagAfterAFile holds a flag to counting wherever it stands: a --check read as
// a file's name would let the files before it be rewritten.
func TestFlagAfterAFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeBeside(t, dir, "schema.json", orderSchema)

	first := writeBeside(t, dir, "first.toml", unformatted)
	second := writeBeside(t, dir, "second.toml", unformatted)

	for _, test := range []struct {
		args []string
		code int
	}{
		{[]string{first, "--check"}, exitDifferent},
		{[]string{first, "--check", second}, exitDifferent},
		{[]string{first, second, "-check"}, exitDifferent},
		{[]string{first, "--check", "--", second}, exitDifferent},
		{[]string{first, "--nonsense"}, exitInvalid},
		{[]string{first, "--schema"}, exitInvalid},
		// The "--" here is the schema's name to flag, and the end of the flags to a reader.
		{[]string{"--schema", "--", first, "--check"}, exitInvalid},
	} {
		if got := tomlfmt(t, "", test.args...); got.code != test.code {
			t.Errorf("tomlfmt %v = %+v, want exit %d", test.args, got, test.code)
		}

		for _, path := range []string{first, second} {
			if content := readFile(t, path); content != unformatted {
				t.Fatalf("tomlfmt %v changed %s to %q", test.args, path, content)
			}
		}
	}

	ordered := writeBeside(t, dir, "ordered.toml", "b = 1\na = 2\n")

	if got := tomlfmt(t, "", ordered, "--schema", filepath.Join(dir, "schema.json")); got.code != exitDone {
		t.Fatalf("tomlfmt with --schema after the file = %+v, want exit 0", got)
	}

	if content, want := readFile(t, ordered), "a = 2\nb = 1\n"; content != want {
		t.Fatalf("--schema after the file did not order it: it holds %q, want %q", content, want)
	}
}

// TestFileNamedLikeAFlag holds "--" to ending the flags, before the first file or
// after one.
func TestFileNamedLikeAFlag(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"--", "--check", "--"},
		{"other.toml", "--", "--check", "--"},
	} {
		dir := t.TempDir()
		written := []string{
			writeBeside(t, dir, "--check", unformatted),
			writeBeside(t, dir, "--", unformatted),
		}
		writeBeside(t, dir, "other.toml", unformatted)

		if got := tomlfmtIn(t, dir, "", args...); got.code != exitDone || got.stdout != "" || got.stderr != "" {
			t.Fatalf("tomlfmt %v = %+v, want exit 0 and no output", args, got)
		}

		for _, path := range written {
			if content := readFile(t, path); content != canonical {
				t.Fatalf("after tomlfmt %v, %s holds %q, want %q", args, path, content, canonical)
			}
		}
	}
}

// TestCheckStandardInput holds --check on standard input to its diff and its exit
// status: the formatted document is not written out, and no file is made.
func TestCheckStandardInput(t *testing.T) {
	t.Parallel()

	const patch = `--- <stdin>
+++ <stdin> (formatted)
@@ -1 +1 @@
-a=1
+a = 1
`

	for _, test := range []struct {
		name, stdin string
		want        result
	}{
		{"unformatted", "a=1\n", result{code: exitDifferent, stdout: patch}},
		{"formatted", canonical, result{code: exitDone}},
		{"empty", "", result{code: exitDone}},
		{"invalid", "a =\n", result{code: exitInvalid}},
	} {
		dir := t.TempDir()

		got := tomlfmtIn(t, dir, test.stdin, "--check")
		if got.code != test.want.code || got.stdout != test.want.stdout {
			t.Errorf("tomlfmt --check on %s standard input = %+v, want %+v", test.name, got, test.want)
		}

		if invalid := strings.Contains(
			got.stderr,
			"<stdin>: invalid TOML: line 1",
		); invalid != (got.code == exitInvalid) {
			t.Errorf("tomlfmt --check on %s standard input wrote the error %q", test.name, got.stderr)
		}

		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Errorf("tomlfmt --check on %s standard input left %v (%v), want nothing", test.name, entries, err)
		}
	}
}

func TestInvalidInput(t *testing.T) {
	t.Parallel()

	path := writeFile(t, "a = 1\na = 2\n", 0o644)

	got := tomlfmt(t, "", path)
	if got.code != exitInvalid || !strings.Contains(got.stderr, path+": invalid TOML: line 2") {
		t.Fatalf("tomlfmt on a duplicate key = %+v, want exit 2 naming the file and line", got)
	}
}

func TestMissingFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "absent.toml")

	if got := tomlfmt(t, "", path); got.code != exitIO || !strings.Contains(got.stderr, "absent.toml") {
		t.Fatalf("tomlfmt on a missing file = %+v, want exit 3 naming it", got)
	}
}

func TestUsage(t *testing.T) {
	t.Parallel()

	got := tomlfmt(t, "", "--nonsense")
	if got.code != exitInvalid || got.stdout != "" ||
		!strings.Contains(got.stderr, "-nonsense\nusage: tomlfmt") || !strings.Contains(got.stderr, "-check") {
		t.Fatalf("tomlfmt --nonsense = %+v, want exit 2, the flag and the usage on standard error alone", got)
	}
}

func TestHelp(t *testing.T) {
	t.Parallel()

	path := writeFile(t, unformatted, 0o644)

	for _, args := range [][]string{{"--help"}, {"-help"}, {"-h"}, {path, "--help"}} {
		got := tomlfmt(t, "", args...)
		if got.code != exitDone || got.stderr != "" ||
			!strings.HasPrefix(got.stdout, "usage: tomlfmt") || !strings.Contains(got.stdout, "-check") {
			t.Errorf("tomlfmt %v = %+v, want exit 0 and the usage on standard output alone", args, got)
		}
	}

	if content := readFile(t, path); content != unformatted {
		t.Fatalf("--help changed the file to %q", content)
	}
}

func TestWorstCodeWins(t *testing.T) {
	t.Parallel()

	invalid := writeFile(t, "a =\n", 0o644)
	missing := filepath.Join(t.TempDir(), "absent.toml")
	fine := writeFile(t, unformatted, 0o644)

	if got := tomlfmt(t, "", invalid, missing, fine); got.code != exitIO {
		t.Fatalf("tomlfmt on an invalid, a missing and a fine file = exit %d, want 3", got.code)
	}

	if content := readFile(t, fine); content != canonical {
		t.Fatalf("the fine file holds %q: a failure on another file must not stop it", content)
	}
}

func TestVersion(t *testing.T) {
	t.Parallel()

	if got := tomlfmt(t, "", "--version"); got.code != exitDone || got.stdout != "tomlfmt dev\n" {
		t.Fatalf("tomlfmt --version = %+v, want exit 0 and \"tomlfmt dev\"", got)
	}
}

// orderSchema wants name a string, and orders the root's keys ascending.
const orderSchema = `{
	"$schema": "https://json-schema.org/draft/2020-12/schema",
	"type": "object",
	"x-tombi-table-keys-order": "ascending",
	"properties": { "name": { "type": "string" } }
}`

// writeBeside writes a file named name in dir.
func writeBeside(t *testing.T, dir, name, content string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	return path
}

func TestSchemaOrders(t *testing.T) {
	t.Parallel()

	schema := writeBeside(t, t.TempDir(), "schema.json", orderSchema)
	path := writeFile(t, "name = \"n\"\nb = 1\na = 2\n", 0o644)

	if got := tomlfmt(t, "", "--schema", schema, path); got.code != exitDone || got.stderr != "" {
		t.Fatalf("tomlfmt --schema = %+v, want exit 0", got)
	}

	if content, want := readFile(t, path), "a = 2\nb = 1\nname = \"n\"\n"; content != want {
		t.Fatalf("the file holds %q, want %q", content, want)
	}
}

func TestSchemaViolation(t *testing.T) {
	t.Parallel()

	schema := writeBeside(t, t.TempDir(), "schema.json", orderSchema)
	source := "b = 1\nname = 1\n"
	path := writeFile(t, source, 0o644)

	for _, args := range [][]string{{"--schema", schema, path}, {"--check", "--schema", schema, path}} {
		got := tomlfmt(t, "", args...)
		if got.code != exitViolation ||
			!strings.Contains(
				got.stderr,
				path+": does not match the schema: line 2, column 1, key name: got number, want string",
			) {
			t.Fatalf("tomlfmt %v = %+v, want exit 4 naming the file, line, column and key", args, got)
		}

		if content := readFile(t, path); content != source {
			t.Fatalf("a file breaking its schema was changed to %q", content)
		}
	}
}

// TestSchemaDirective holds the directive to its path, relative to the file, and
// --schema to winning over it.
func TestSchemaDirective(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeBeside(t, dir, "schema.json", orderSchema)

	nested := filepath.Join(dir, "nested")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	path := writeBeside(t, nested, "config.toml", "#:schema ../schema.json\nb = 1\na = 2\n")

	if got := tomlfmt(t, "", path); got.code != exitDone {
		t.Fatalf("tomlfmt on a file naming its schema = %+v, want exit 0", got)
	}

	if content, want := readFile(t, path), "#:schema ../schema.json\na = 2\nb = 1\n"; content != want {
		t.Fatalf("the file holds %q, want %q", content, want)
	}

	// The same file formatted is formatted: a directive under blank lines, or after
	// whitespace, is one before the first run moves it to the first line.
	for _, above := range []string{"\n", "\n\n  ", "\t"} {
		later := writeBeside(t, nested, "later.toml", above+"#:schema ../schema.json\nb = 1\na = 2\n")

		if got := tomlfmt(t, "", later); got.code != exitDone {
			t.Fatalf("tomlfmt on a file naming its schema after %q = %+v, want exit 0", above, got)
		}

		if content, want := readFile(t, later), "#:schema ../schema.json\na = 2\nb = 1\n"; content != want {
			t.Fatalf("after %q the file holds %q, want %q", above, content, want)
		}

		if got := tomlfmt(t, "", "--check", later); got.code != exitDone || got.stdout != "" {
			t.Fatalf("tomlfmt --check on the file it formatted = %+v, want exit 0", got)
		}
	}

	unordered := writeBeside(t, dir, "unordered.json", `{"x-tombi-table-keys-order": "descending"}`)

	if got := tomlfmt(t, "", "--schema", unordered, path); got.code != exitDone {
		t.Fatalf("tomlfmt --schema over a directive = %+v, want exit 0", got)
	}

	if content, want := readFile(t, path), "#:schema ../schema.json\nb = 1\na = 2\n"; content != want {
		t.Fatalf("--schema did not win over the directive: the file holds %q, want %q", content, want)
	}
}

func TestSchemaNeverFetched(t *testing.T) {
	t.Parallel()

	path := writeFile(t, "#:schema https://json.schemastore.org/cargo.json\na = 1\n", 0o644)

	if got := tomlfmt(t, "", path); got.code != exitInvalid || !strings.Contains(got.stderr, "never fetches") {
		t.Fatalf("tomlfmt on a directive naming a URL = %+v, want exit 2 saying it never fetches", got)
	}
}

// TestSchemaDirectiveFaults holds the error for a schema that does not load to naming
// each file whose directive names it, and the schema as the directive writes it.
func TestSchemaDirectiveFaults(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		location, content string
		code              int
	}{
		{"schemas/absent.json", "", exitIO},
		{"schemas/text.json", "not JSON", exitInvalid},
		{"schemas/broken.json", `{"type": 1}`, exitInvalid},
	} {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "schemas"), 0o755); err != nil {
			t.Fatal(err)
		}

		if test.content != "" {
			writeBeside(t, dir, test.location, test.content)
		}

		source := "#:schema " + test.location + "\na=1\n"
		fine := writeBeside(t, dir, "fine.toml", unformatted)
		one := writeBeside(t, dir, "one.toml", source)
		two := writeBeside(t, dir, "two.toml", source)

		got := tomlfmt(t, "", one, fine, two)
		if got.code != test.code || strings.Contains(got.stderr, fine) {
			t.Errorf("tomlfmt on two files naming %s = %+v, want exit %d", test.location, got, test.code)
		}

		for _, path := range []string{one, two} {
			if want := "tomlfmt: " + path + ": the #:schema directive names " + test.location + ": "; !strings.Contains(
				got.stderr,
				want,
			) {
				t.Errorf("tomlfmt on a directive naming %s wrote %q, want %q in it", test.location, got.stderr, want)
			}

			if content := readFile(t, path); content != source {
				t.Errorf("a file whose schema does not load was changed to %q", content)
			}
		}

		if content := readFile(t, fine); content != canonical {
			t.Errorf("the fine file holds %q: a failure on another file must not stop it", content)
		}
	}

	got := tomlfmt(t, "#:schema absent.json\na=1\n")
	if got.code != exitIO || got.stdout != "" ||
		!strings.Contains(got.stderr, "tomlfmt: <stdin>: the #:schema directive names absent.json: ") {
		t.Errorf("tomlfmt on standard input naming a missing schema = %+v, want exit 3 naming both", got)
	}
}

func TestSchemaFaults(t *testing.T) {
	t.Parallel()

	path := writeFile(t, "a = 1\n", 0o644)
	invalid := writeBeside(t, t.TempDir(), "schema.json", `{"type": 1}`)
	missing := filepath.Join(t.TempDir(), "absent.json")

	if got := tomlfmt(
		t,
		"",
		"--schema",
		invalid,
		path,
	); got.code != exitInvalid ||
		!strings.Contains(got.stderr, "invalid JSON Schema") {
		t.Fatalf("tomlfmt with an invalid schema = %+v, want exit 2", got)
	}

	if got := tomlfmt(
		t,
		"",
		"--schema",
		missing,
		path,
	); got.code != exitIO ||
		!strings.Contains(got.stderr, "absent.json") {
		t.Fatalf("tomlfmt with a missing schema = %+v, want exit 3 naming it", got)
	}
}
