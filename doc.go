// Package toml reads TOML 1.1 into Go values, strictly, and keeps every byte of a
// document so that it can be edited and formatted without changing anything it was
// not asked to change.
//
// [Parse] returns a [Document] whose [Document.Bytes] is the input, byte for byte.
// [Decode] and [Document.Decode] read a document into a Go value: a key the value has
// no field for is an error, as is a value that does not fit its field. Every error
// wraps [ErrInvalid] (the input is not TOML 1.1, or nests tables and arrays more than
// a hundred deep), [ErrDecode] (it is, but does not
// fit the value) or, for a bug in this package rather than a fault of the input,
// [ErrInternal], and carries the line and column it concerns when it has one place:
// an [Error] whose Line is zero has none.
//
// A struct is a table, to [Decode] and to the edits that write a value. A field's
// key is the name its toml tag gives it, or else its Go name. A field tagged "-" has
// no key, nor has one that is not exported. A struct embedded under no name of its
// own gives its fields in its place; of two fields of one key the struct's own is
// the field, before one it embeds, and of two embedded as deep, the first. An edit
// leaves out a field that is a nil pointer, interface or map, and one its tag marks
// omitempty or omitzero that is empty or zero. It reads no other option of a tag:
// what go-toml's encoder writes as a comment (commented), over several lines
// (multiline) or inline is a key and a value like any other.
//
// An edit refuses, with [ErrValue], a struct of a type that Decode would not read
// back from the keys the edit writes, whatever the value holds: one with a key of
// two embedded structs, the deeper of the two fields under the first embedded; one
// that embeds what is no struct, when it is an interface or its type is exported;
// one that embeds, under a name of its own, a struct of a type that is not exported.
//
// [LoadSchema] reads a JSON Schema from a local file. [Document.Validate] checks a
// document against it and returns [Violations], each wrapping [ErrViolation] with
// the line, column and key of the value; [WithSchema] has [Document.Format] order
// each table's keys by the schema's x-tombi-table-keys-order annotations. A file
// LoadSchema cannot use is an error wrapping [ErrSchema], as is validating against
// no schema, a nil one or the zero [Schema].
//
// [Document.Set], [Document.SetTable], [Document.Append] and [Document.Delete] edit
// a document by byte range at a [Path]: every byte outside the edit is kept. Each
// edit is checked to mean what it says, the document decoded after equal to the
// document before with the edit applied, and leaves the document as it was when it
// fails: [ErrNotFound], [ErrConflict], [ErrValue]. The one difference allowed is a
// table or an array of tables that a deletion empties and nothing writes any more:
// it goes with what it held, as [Document.Delete] says.
package toml
