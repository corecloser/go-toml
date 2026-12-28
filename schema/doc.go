// Package schema checks a TOML document against a JSON Schema, and gives the order
// the schema's x-tombi-table-keys-order annotations put each table's keys in.
//
// [Load] reads a schema, draft 2020-12 or the draft its $schema names, from a local
// file. [Schema.Validate] checks a document against it and returns [Violations],
// each a [toml.Error] whose Err is [ErrViolation], with the line, column and key of
// the value. [Schema.Order] is the order of a document's keys, which
// [toml.WithOrder] has [toml.Document.Format] and the edits write:
//
//	loaded, err := schema.Load("config.schema.json")
//	err = loaded.Validate(doc)
//	formatted, err := doc.Format(toml.WithOrder(loaded.Order))
//
// A file Load cannot use is an error wrapping [ErrInvalid], as is validating against
// no schema, a nil one or the zero [Schema].
//
// A document is read as JSON reads: a table is an object, a date-time, a date or a
// time a string, its RFC 3339 text; nan and inf are not JSON numbers: a schema that
// applies to such a value refuses it whatever it holds, a description alone
// included, unless it is the schema that accepts everything, {} or true; a value no
// schema applies to is let through.
//
// A schema is a local file, and so is every file its references name: a reference
// to anything else is an error, never a download, and so is a file URL that names a
// host. On Windows a schema is read only from a path on a drive letter (C:\... or
// C:/...): a share (\\host\share) is refused, the working directory's included, and
// so are the \\?\ and \\.\ forms, a local file's included.
package schema
