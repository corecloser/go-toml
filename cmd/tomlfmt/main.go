// Command tomlfmt formats TOML 1.1 files in the canonical layout.
//
//	tomlfmt [--check] [--schema <file>] [--] [<file>…]
//	tomlfmt --version
//	tomlfmt --help
//
// With files, each is formatted in place, atomically, a symbolic link staying one
// and the file it names being the one written; with none, standard input is
// formatted to standard output. --check writes nothing: it prints the unified diff of
// each file whose formatted form differs, and exits 1 if any does.
//
// A flag counts wherever it stands, after a file as before one, and is read before
// any file is. "--" ends the flags: what follows it is a file, whatever its name.
//
// A JSON Schema, given by --schema or named by a "#:schema <path>" directive on a
// file's first line that is not blank (relative to the file; --schema wins), validates the file and
// orders its tables' keys by its x-tombi-table-keys-order annotations. A file that
// breaks its schema is reported, every violation with its line, column and key, and
// left as it is. A schema is a local file, never fetched. On Windows it is read only
// from a path on a drive letter: a share (\\host\share) is refused, the file's own or
// the working directory's included, and so are the \\?\ and \\.\ forms.
//
// Exit codes: 0 done, 1 differences found by --check, 2 invalid input or usage, 3 an
// I/O error, 4 a schema violation.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"go.farcloser.world/filesystem"
	"go.farcloser.world/xos"

	"go.farcloser.world/toml"
	"go.farcloser.world/toml/internal/diff"
	"go.farcloser.world/toml/schema"
)

const (
	exitDone = iota
	exitDifferent
	exitInvalid
	exitIO
	exitViolation
)

// endOfFlags is the argument after which every other is a file.
const endOfFlags = "--"

var (
	errIO         = errors.New("I/O")
	errSchemaName = errors.New("a schema named -- is written ./--")
)

// version is set by the release build.
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("tomlfmt", flag.ContinueOnError)
	flags.SetOutput(stderr)
	// flag calls Usage for --help as for an error, with no word of which: the usage
	// is written below, where the two are told apart.
	flags.Usage = func() {}

	check := flags.Bool(
		"check",
		false,
		"write nothing; print the diff of each file that is not formatted, and exit 1 if any",
	)

	var schemaPath string

	flags.Func(
		"schema",
		"validate each file against the JSON Schema in `file`, and order keys by it, whatever schema the file names",
		func(value string) error {
			// parse takes a "--" that flag consumed for the end of the flags.
			if value == endOfFlags {
				return errSchemaName
			}

			schemaPath = value

			return nil
		},
	)

	printVersion := flags.Bool("version", false, "print the version and exit")

	paths, err := parse(flags, args)
	if errors.Is(err, flag.ErrHelp) {
		usage(flags, stdout)

		return exitDone
	}

	if err != nil {
		usage(flags, stderr)

		return exitInvalid
	}

	if *printVersion {
		fmt.Fprintln(stdout, "tomlfmt", version)

		return exitDone
	}

	job := &formatter{stdout: stdout, stderr: stderr, check: *check, schemas: map[string]*schema.Schema{}}

	if schemaPath != "" {
		var code int
		if job.given, code = job.load("", schemaPath); code != exitDone {
			return code
		}
	}

	if len(paths) == 0 {
		return job.stream(stdin)
	}

	code := exitDone

	for _, path := range paths {
		code = worst(code, job.file(path))
	}

	return code
}

func usage(flags *flag.FlagSet, output io.Writer) {
	fmt.Fprintln(output, "usage: tomlfmt [--check] [--schema <file>] [--] [<file>…] | --version | --help")
	fmt.Fprintln(output, "flags may follow files; after -- everything is a file")
	flags.SetOutput(output)
	flags.PrintDefaults()
}

// parse reads the flags of args wherever they stand, up to a "--", and returns the
// other arguments. flag stops at the first argument that is no flag, so it is
// started again after each one.
func parse(flags *flag.FlagSet, args []string) ([]string, error) {
	var operands []string

	for {
		if err := flags.Parse(args); err != nil {
			return nil, fmt.Errorf("read the flags: %w", err)
		}

		rest := flags.Args()
		if len(rest) == 0 {
			return operands, nil
		}

		if read := len(args) - len(rest); read > 0 && args[read-1] == endOfFlags {
			return append(operands, rest...), nil
		}

		operands = append(operands, rest[0])
		args = rest[1:]
	}
}

// formatter formats one file after another, loading each schema once.
type formatter struct {
	stdout, stderr io.Writer
	check          bool
	// given is the schema --schema names, if any.
	given *schema.Schema
	// schemas are those directives named, by path.
	schemas map[string]*schema.Schema
}

// worst keeps the more serious of two exit codes.
func worst(a, b int) int {
	return max(a, b)
}

func (f *formatter) stream(stdin io.Reader) int {
	source, err := io.ReadAll(stdin)
	if err != nil {
		fmt.Fprintf(f.stderr, "tomlfmt: read standard input: %v\n", err)

		return exitIO
	}

	formatted, code := f.format("<stdin>", ".", source)
	if code != exitDone {
		return code
	}

	if f.check {
		return report("<stdin>", source, formatted, f.stdout)
	}

	if _, err := f.stdout.Write(formatted); err != nil {
		fmt.Fprintf(f.stderr, "tomlfmt: write standard output: %v\n", err)

		return exitIO
	}

	return exitDone
}

func (f *formatter) file(path string) int {
	source, err := xos.ReadFile(path)
	if err != nil {
		fmt.Fprintf(f.stderr, "tomlfmt: %v\n", err)

		return exitIO
	}

	formatted, code := f.format(path, filepath.Dir(path), source)
	if code != exitDone {
		return code
	}

	if f.check {
		return report(path, source, formatted, f.stdout)
	}

	if bytes.Equal(source, formatted) {
		return exitDone
	}

	if err := replace(path, formatted); err != nil {
		fmt.Fprintf(f.stderr, "tomlfmt: %s: %v\n", path, err)

		return exitIO
	}

	return exitDone
}

// format returns source formatted, validated and ordered by its schema if it has
// one; a directive's path is relative to dir.
func (f *formatter) format(name, dir string, source []byte) ([]byte, int) {
	doc, err := toml.Parse(source)
	if err != nil {
		return f.fail(name, err, exitInvalid)
	}

	against, code := f.schemaOf(name, dir, doc)
	if code != exitDone {
		return nil, code
	}

	var opts []toml.Option

	if against != nil {
		if violations := against.Validate(doc); violations != nil {
			return f.fail(name, violations, exitViolation)
		}

		opts = append(opts, toml.WithOrder(against.Order))
	}

	formatted, err := doc.Format(opts...)
	if err != nil {
		return f.fail(name, err, exitInvalid)
	}

	return formatted, exitDone
}

// fail reports err about the named input, one line per violation, and returns code.
func (f *formatter) fail(name string, err error, code int) ([]byte, int) {
	if violations, ok := errors.AsType[schema.Violations](err); ok {
		for _, violation := range violations {
			fmt.Fprintf(f.stderr, "tomlfmt: %s: %v\n", name, violation)
		}

		return nil, code
	}

	fmt.Fprintf(f.stderr, "tomlfmt: %s: %v\n", name, err)

	return nil, code
}

// schemaOf returns the schema for a document: --schema's, else the one its directive
// names, else none.
func (f *formatter) schemaOf(name, dir string, doc *toml.Document) (*schema.Schema, int) {
	if f.given != nil {
		return f.given, exitDone
	}

	location, ok := doc.SchemaDirective()
	if !ok {
		return nil, exitDone
	}

	if strings.Contains(location, "://") {
		fmt.Fprintf(
			f.stderr,
			"tomlfmt: %s: the #:schema directive names %s: tomlfmt never fetches a schema\n",
			name,
			location,
		)

		return nil, exitInvalid
	}

	named := fmt.Sprintf("%s: the #:schema directive names %s: ", name, location)

	location = filepath.FromSlash(location)
	if !filepath.IsAbs(location) {
		location = filepath.Join(dir, location)
	}

	if known, found := f.schemas[location]; found {
		return known, exitDone
	}

	loaded, code := f.load(named, location)
	if code == exitDone {
		f.schemas[location] = loaded
	}

	return loaded, code
}

// load reads the schema at path. An error is reported after namedBy, which says what
// named the schema when the command line did not.
func (f *formatter) load(namedBy, path string) (*schema.Schema, int) {
	loaded, err := schema.Load(path)
	if err == nil {
		return loaded, exitDone
	}

	fmt.Fprintf(f.stderr, "tomlfmt: %s%v\n", namedBy, err)

	if errors.Is(err, schema.ErrInvalid) {
		return nil, exitInvalid
	}

	return nil, exitIO
}

func report(name string, source, formatted []byte, stdout io.Writer) int {
	patch := diff.Unified(name, name+" (formatted)", source, formatted)
	if patch == nil {
		return exitDone
	}

	if _, err := stdout.Write(patch); err != nil {
		return exitIO
	}

	return exitDifferent
}

// replace writes data over path atomically, keeping path's mode: the write
// creates the file anew, with the mode the umask leaves, so the mode is set again
// after it. The file written is the one a symbolic link at path names: the write
// puts a file at the name it is given, which would take the link's place and
// leave the file it named as it was.
func replace(path string, data []byte) error {
	named, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("%w: %w", errIO, err)
	}

	// Only a link is followed: following resolves every part of a name, which
	// some Windows volumes refuse for a file that opens as it is.
	if named.Mode()&os.ModeSymlink != 0 {
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return fmt.Errorf("%w: %w", errIO, err)
		}
	}

	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%w: %w", errIO, err)
	}

	mode := info.Mode().Perm()

	if err := filesystem.WriteFile(path, data, mode); err != nil {
		return fmt.Errorf("%w: %w", errIO, err)
	}

	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("%w: %w", errIO, err)
	}

	return nil
}
