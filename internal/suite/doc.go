// Package suite is the tests of package toml that toml-test drives: the
// official suite through its own runner, the formatter on each of its valid
// cases, and the fuzzers its cases seed.
//
// It is a module of its own, so that the library's go.mod requires nothing
// that only judges it. Its go.mod does not require the library: the two
// build as one workspace, which `just test` makes, and `go test ./...` at
// the root does not come here.
package suite
