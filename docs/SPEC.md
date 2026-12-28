# tomlfmt: specification

A Go module that reads, edits and formats TOML 1.1, losing no byte it was not asked
to change, and a `tomlfmt` command on top of it: the fleet's one TOML library. hermetic
reads and writes its manifest through it; the fleet uses the command to format any
TOML file, as a limen lint and fix lane.

## Repository and layout

- Repository `corecloser/go-toml`, module `go.farcloser.world/toml`, under the
  fleet's tooling (limen) like every other repository.
- The repository root (package `toml`): the library. `schema/` (package `schema`):
  JSON Schema, validation and key order, apart from the root, which does not import
  it: a program that only reads, edits or formats TOML links no validator.
  `cmd/tomlfmt/`: the command.
- Go, the book's baseline `go` directive; `go.farcloser.world/xos` for every file
  call it covers, and `go.farcloser.world/filesystem`'s `WriteFile` to write a
  file atomically. The library's two dependencies, pinned: `pelletier/go-toml/v2` (its decoder) and
  `santhosh-tekuri/jsonschema/v6` (validation), with `golang.org/x/text`, which
  jsonschema requires, for its messages, both imported by package `schema` alone;
  any other is argued in the pull request
  that adds it. Tests also use `toml-lang/toml-test/v2`, the official
  suite, which embeds its cases: those tests are a module of their own,
  `internal/suite/`, so that the library's `go.mod` does not require it.

## The library

- **A lossless syntax tree.** `Parse([]byte) (*Document, error)` keeps every byte:
  comments, blank lines, whitespace, string forms (basic, literal, multi-line), key
  quoting, number and date spellings. `doc.Bytes()` on an unmodified document returns
  the input exactly. The tree is built by a parser of our own: go-toml's `unstable`
  AST parser gives no byte range to tables, arrays of tables and arrays, only the
  opening brace to inline tables, and drops comments that trail an expression. Our
  parser runs only on documents go-toml's decoder has accepted, which decides
  validity: the parser must find where each token starts and ends, and nothing more,
  and a fuzz test holds the two to the same answer on every input.
- **Reading into Go values.** `Decode(data []byte, v any) error`, and
  `doc.Decode(v any) error` on an already parsed document, so a caller reads and
  edits the same parse. Strict by policy, with no options: an unknown key is an
  error, as is a value its field cannot hold (an integer into a string or a boolean,
  an integer out of its field's range); an integer is accepted into a float field.
  The decoder underneath is looser than that, and a check of this package's own
  refuses what it lets through:
  - a key is a field's only when it is the field's key, case included: the name its
    `toml` tag gives it, or else its Go name;
  - a table is an error into a slice or an array, which hold an array or the tables
    of an array of tables;
  - a table is an error into a date, a time, or a struct that reads a text and has
    no field a key is read into (a `big.Int`, a `netip.Addr`);
  - an array of more elements than the Go array it is read into is an error;
  - a date-time, a date or a time in no zone is an error into a `time.Time`, which
    is an instant;
  - two keys of a table that are one key of the map it is read into (`1` and `01`
    into a map keyed by an integer) are an error, as a key written twice is.
  The same check finds the unknown keys: the decoder's strict mode builds an error
  for each from the whole document, the square of them in time.
  An error carries the line and column it concerns when it has one place: an
  `Error` whose `Line` is zero has none. Some failures of the decoder underneath
  come with no place, among them a value that is not a string refused by a field's
  `UnmarshalText` or by a `time.Time`, and a key the key type of a map cannot read.
  Built on
  `pelletier/go-toml/v2`'s decoder; consumers never import go-toml themselves, so it
  can be replaced behind the API. `LocalDate`, `LocalTime` and `LocalDateTime` are
  its types under this package's names, since its decoder and encoder know a local
  date by its type: the fields and methods their documentation names are the API,
  what types of this package's own would carry in their place, and a test fails
  when an upgrade changes them.
- **TOML 1.1, but for a leap second**, reading and writing. Invalid input is an error with line,
  column and what was expected. One value of TOML 1.1 is refused as invalid input:
  a time whose second is 60, a leap second (`23:59:60`), alone or in a date-time,
  which the decoder underneath does not read. One bound is the library's own: tables
  and arrays nest at most a hundred deep, the root not counted. A document past it
  is invalid input, an error with no line and no column, and an edit that would take
  a document past it is refused, since what formatting writes grows with the square
  of the nesting. Nothing bounds the keys of
  a document, and the time to read one can grow with their square, in the decoder:
  about a second for 40,000 keys in one table, about five for 80,000, and in the
  same way for dotted keys that go round many small tables. A program that reads
  documents it does not trust bounds their size.
- **Editing by byte range.** A `Path` names a value by keys and indices
  (`Key("tools", "fmt").Index(0)`). Each edit says the form it writes, since the
  form is the author's choice, not something to guess:
  - `doc.Set(path, value)` writes a key-value. A value written by a key-value
    changes in place: its key, comments and position are kept. A new key-value goes
    in its table: the table's section, its run of dotted keys, or its inline table.
    A table known only through the headers below it gets a header of its own. A
    table written as sections is not a value to set.
  - `doc.SetTable(path, table)` writes a section, replacing a table in its place.
  - `doc.Append(path, value)` adds an array of tables' element as a section, or an
    element of an inline array.
  - `doc.Delete(path)` removes everything that defines a value: its sections and
    key-values with the comments above them, its elements. A table its header
    writes, an inline table and an inline array stay, empty; a table only dotted
    keys or the headers under it wrote, and an array of tables, go with the last of
    what they held.

  Go values are written with the keys and the values go-toml's encoder writes (a
  struct's fields in their order, a map's keys sorted), and not as it lays them out:
  of a tag's options `omitempty` and `omitzero` alone are read, so a field tagged
  `commented`, `multiline` or `inline` is a key and a value like any other. They are
  spelled canonically: basic strings, floats in their shortest form, keys bare where
  TOML allows. Every byte outside the edited range is
  unchanged. A new node is written in the canonical layout (below). With
  `WithOrder`, a new key-value or section goes where the order puts it among its
  siblings, and a new table's keys follow the order.
- **Formatting.** `doc.Format(...Option) ([]byte, error)` applies the canonical
  layout to the whole document; `WithOrder(order)` adds a key order.
- **Key order.** `WithOrder` takes the caller's function. It is called once with
  the document, decoded as `Decode` reads it into a `map[string]any` (as it will be
  once the edit is made, for an edit), and returns the function that is given a
  table's path and keys of it as written, and returns those keys in the order
  wanted. An answer that is not those keys in some order, one left out, added or
  repeated, leaves them as written, as does no function: no key is dropped or
  written twice. The root package imports no schema: a schema's order is one such
  function.
- **Schemas**, in package `schema`. `schema.Load(path)` reads a JSON Schema;
  `loaded.Validate(doc)` returns nil or `Violations`, each a `toml.Error` with key
  path, line and column, and on no schema, a nil one or the zero `Schema`, an error
  wrapping `schema.ErrInvalid`; `loaded.Order` is the order the schema's annotations
  give, what `WithOrder` takes. In the root,
  `doc.SchemaDirective()` returns what a `#:schema` first line names, blank lines
  above it and whitespace before it left aside. The directive is the document's, and
  no key's or table's comment: an edit writes below its line, and removes what is
  below it without it.
- **Values never change.** Formatting and editing preserve meaning: the document,
  decoded by a full TOML 1.1 decoder before and after, is equal (an edit differs
  exactly by the edit). The library checks this itself on `Format` and fails rather
  than return a document whose meaning moved.

## The canonical layout

Decided once, with no options beyond those listed:

- UTF-8, LF line endings, one final newline, no trailing whitespace, no tabs outside
  strings and comments.
- One space on each side of `=`; no alignment of `=` or of values across lines (an
  added longer key must not rewrite its neighbours in a diff).
- One blank line before each table header and array-of-tables header except the
  first; runs of blank lines collapsed to one; none at the start of the file.
- Keys bare where TOML allows, quoted otherwise; quoting style otherwise kept.
- Inline tables and arrays on one line when they fit in 100 columns, as
  `{ a = 1, b = 2 }` and `[1, 2]`; otherwise one element per line, indented two
  spaces, with a trailing comma. A comma after the last element is the author's word
  that the collection is one element per line, and keeps it so even once it would
  fit (the "magic trailing comma" of Black, ruff and tombi): a list laid out for
  clean diffs as it grows is never collapsed. A collection that holds a comment is
  one element per line too. Where it is one element per line, a run of blank lines
  between two elements is kept as one, and none is kept after the opening bracket
  or before the closing one; a collection brought to one line keeps none, nor does
  an inline table formatted with a key order.
- Comments kept, attached to the item they precede or follow on the same line, one
  space before a trailing `#`. Their text is kept as written, a tab inside it
  included, less the spaces and tabs at its end: a comment is free text, and making
  it start with `# ` would rewrite `#:schema` directives, banners of `#` and
  commented-out code alike.
- String forms, number and date spellings: kept as written.
- Key order: kept as written, unless a schema orders it (below).

## Schemas: validation and key order

A JSON Schema (draft 2020-12, or the draft its `$schema` names) does two things for a
file, and only when one is given: `--schema <file>`, or a `#:schema <path>` directive
on the file's first line that is not blank, resolved relative to the file; `--schema`, the explicit
word, wins over the directive. A schema is a local file, and so is every file its
references name: a directive or a reference naming a URL is an error, never a
download. A file URL that names a host (`file://host/…`) is an error too.

On Windows a schema is read only from a path on a drive letter (`C:\…`), judged once
the path is absolute. A share (`\\host\share`) is refused, the file's own or the
working directory's included: a directive's relative path when the file is on a
share, a relative `--schema` when the working directory is. The `\\?\` and `\\.\`
forms are refused as well, a local file's included.

- **Validation.** The document, decoded, is validated against the schema, read as
  JSON reads: a table is an object, an array an array; a date-time, a date or a time
  is a string, its RFC 3339 text (format assertion is the schema's choice, off by
  default in 2020-12); `nan` and `inf` are no JSON number, so a schema cannot describe
  them: a schema that applies to such a value refuses it whatever it holds, a
  `description` alone included, unless it is the schema that accepts everything, `{}`
  or `true`; a value no schema applies to is let through. Each violation is reported
  with its key path, line and column: the key that writes the value, the header of a
  table, the element of an array, the first key inside a table that is only implied;
  an additional property at its own key; a failed `anyOf` or `oneOf` once, saying
  why each branch failed. A file with a violation is left unchanged.
- **Key order.** The schema's `x-tombi-table-keys-order` annotations, in the
  vocabulary [tombi](https://github.com/tombi-toml/tombi) documents (strategies
  `schema`, `ascending`, `descending`, `version-sort`, per group of `properties`,
  `patternProperties` and `additionalProperties`), order a table's keys:
  - the annotation is one strategy for every key, or an object of groups to
    strategies, applied in the order the object lists them; `schema` is the order
    `properties` declares, and orders only that group; `ascending` and `descending`
    compare bytes; `version-sort` is the
    [Rust style guide's](https://doc.rust-lang.org/nightly/style-guide/#sorting);
  - declared keys in the order the annotation gives; any other key after them, in
    the order written;
  - the subschemas that apply to a table are its schema's references, `allOf`, the
    `anyOf` and `oneOf` branches the table matches, and the `then` or `else` its `if`
    chooses; the first annotation among them is the table's;
  - keys move within a run of lines between blank lines, never across one (a blank
    line is the author's grouping), and never past a table header: a table's
    sections stay where they are written; dotted keys sharing a first part are
    gathered at the place of the first, then ordered by the subtable's own schema;
    an inline table's keys are ordered the same way;
  - the elements of an array, and of an array of tables, are never reordered: their
    order is meaning;
  - a key moves with its comments: those on the lines directly above it, and the one
    trailing it; a `#:schema` directive stays the first line;
  - without a schema, or without an annotation for a table, keys stay as written:
    tomlfmt never guesses an order.

The same order is what a program writing through the library gets (`Format` and the
editing operations take the schema's order, `WithOrder(loaded.Order)`), so a file
written by a program and the same file formatted by tomlfmt are the same bytes.

## The command

```
tomlfmt [--check] [--schema <file>] [<file>…]
tomlfmt --version
```

- With files: format each in place, atomically (filesystem's `WriteFile`:
  a temporary file beside it, synced, then renamed over it), the file's mode set
  again after, since the umask trims the mode of a file made anew. Paths name files: which files of a tree
  to format is the caller's decision (limen's recipes list them through git), not a
  walk tomlfmt makes and every caller then has to steer.
- Without paths: read standard input, write standard output.
- `--check`: write nothing; list each file whose formatted form differs, with a
  unified diff, and exit 1 if any does.
- Exit codes: 0 done (or nothing to change), 1 `--check` found differences, 2 invalid
  input or usage, 3 an I/O error, 4 a schema violation. Errors name the file, the line
  and the column.
- No configuration file. The layout is the canonical one.

## Tests

- Black-box, from the package's outside and through the built command as a child
  process.
- Golden files: input and expected output pairs for every layout rule, TOML 1.1
  constructs included.
- The official TOML test suite (`toml-test`), through its own runner: every valid
  case parses, round-trips byte for byte and decodes to the suite's values; every
  invalid case is refused.
- Fuzzing: `Parse` accepts exactly what go-toml's decoder accepts, and `Parse` then
  `Bytes` is the identity; `Format` is idempotent; `Format`
  preserves meaning (decode before and after), with and without a schema's ordering.
- Schemas: what is ours, not the validator's (jsonschema runs the JSON Schema test
  suite itself, and running it again through TOML documents would test it, not us):
  the data model TOML values are read as, where each violation is placed, and
  ordering, on golden files for each strategy, group, combinator, comment
  placement, dotted key and inline table; fuzzing holds `Validate` to placing every
  violation inside the document; version sort on the style guide's own example.
- Edits: exact output for each operation and form; each refusal leaves the document
  as it was; on files shaped as `Cargo.toml`, `pyproject.toml` and hermetic manifests
  are, setting any value changes its line only and deleting one removes a single run
  of bytes; edits with a schema write what `Format` with the schema would; fuzzing
  holds every edit of every value of every document to never failing its own
  meaning check.
- Key order: what the caller's function is given by `Format` and by each edit, and
  that an answer that is not the keys it was asked about leaves them as written.

## Not in scope

A linter beyond schema validation, a language server, fetching schemas, configuration
of the layout, and any knowledge of a particular file's meaning beyond its schema
(hermetic's other manifest rules stay in hermetic). The limen lane that runs `tomlfmt` is a limen change, after a first
release.
