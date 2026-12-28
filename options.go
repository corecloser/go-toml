package toml

// Option changes what [Document.Format], [Document.Set], [Document.SetTable] and
// [Document.Append] do. A nil Option changes nothing.
type Option func(*options)

type options struct {
	order func(document map[string]any) func(table, keys []string) []string
}

// chosen returns what opts ask for.
func chosen(opts []Option) options {
	var asked options

	for _, opt := range opts {
		if opt != nil {
			opt(&asked)
		}
	}

	return asked
}

// WithOrder has [Document.Format] and the edits write each table's keys in the
// order a caller gives.
//
// order is called once, with the document: by Format, the document as it is; by an
// edit, the document as it will be once the edit is made. An edit that is refused
// may not call it. Either way it is the document as [Decode] reads it into a
// map[string]any, of the same shapes and Go types, dates and times included: a
// table is a map[string]any, an array a []any, an integer an int64, a float a
// float64, an offset date-time a time.Time, and a date-time, a date or a time in no
// zone a [LocalDateTime], a [LocalDate] or a [LocalTime]. It is a copy: what order
// does to it changes nothing.
//
// The function order returns is called with keys to place, and returns them in the
// order wanted: table is the path of the table they are keys of, an element of an
// array its index in decimal, and keys are keys of that table in the order written,
// not always all of them. Format gives those written together, on the lines between
// two blank lines or in an inline table, dotted keys by their first part. An edit
// gives those the key it adds goes among, that key last: the keys of a section's or
// an inline table's key-values, or for a new section the tables that have sections;
// and the keys of each table of the value it writes. Both slices are copies.
//
// Under Format, keys move with the comments on the lines directly above them and
// the one trailing them, within the lines between two blank lines, never past a
// table header; elements of arrays, and of arrays of tables, keep their order.
//
// A result that is not the keys given, in some order, leaves them as written, the
// key an edit adds last: one left out, added or repeated is never a key dropped or
// written twice. A nil function leaves every table's keys as written, and so does a
// nil order.
func WithOrder(order func(document map[string]any) func(table, keys []string) []string) Option {
	return func(o *options) {
		o.order = order
	}
}
