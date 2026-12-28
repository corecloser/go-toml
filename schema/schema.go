package schema

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.farcloser.world/xos"
)

var (
	// ErrInvalid is wrapped by the error about a file [Load] cannot use: not a JSON
	// Schema, or with an annotation this package cannot apply. It is the error too
	// of [Schema.Validate] on no schema.
	ErrInvalid = errors.New("invalid JSON Schema")
	// ErrViolation is the Err of each of the [Violations] of a schema.
	ErrViolation = errors.New("does not match the schema")
)

var errRemote = errors.New("a schema is a local file, never fetched")

// annotation is the keyword naming a table's key order.
const annotation = "x-tombi-table-keys-order"

// Schema is a JSON Schema for a TOML document, compiled: [Schema.Validate] checks a
// document against it, and [Schema.Order] is the order its x-tombi-table-keys-order
// annotations give a document's keys. A nil *Schema is no schema, as is the zero
// Schema: it orders nothing, and Validate refuses it.
type Schema struct {
	root *jsonschema.Schema
	// infos is what ordering keys needs of each subschema.
	infos map[*jsonschema.Schema]info
}

// none reports whether s is no schema.
func (s *Schema) none() bool {
	return s == nil || s.root == nil
}

// info is what a subschema says of key order: its annotation, if any, and its
// properties in the order declared.
type info struct {
	order      []group
	properties []string
}

// Load reads the schema at path, and the files its references name, relative to it.
// A schema is a local file: a reference to anything else is an error, never a
// download, and so is a file URL that names a host.
//
// On Windows a schema is read only from a path on a drive letter (C:\... or
// C:/...). A share (\\host\share) is refused, the working directory's included: a
// relative path is made absolute first, and under a share it is on that share. The
// \\?\ and \\.\ forms are refused as well, a local file's included.
//
// A file that is not a JSON Schema, or an annotation this package cannot apply, is
// an error wrapping [ErrInvalid]; a file that cannot be read, the error reading it.
func Load(path string) (*Schema, error) {
	files := &loader{documents: map[string]*node{}}

	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(files)

	// The library reads a Windows path as a file only where a backslash
	// follows its drive letter: C:/dir is to it a URL of scheme c.
	if runtime.GOOS == "windows" && len(filepath.VolumeName(path)) == len("C:") {
		path = filepath.FromSlash(path)
	}

	root, err := compiler.Compile(path)

	switch {
	case files.err != nil:
		return nil, files.err
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	result := &Schema{root: root, infos: map[*jsonschema.Schema]info{}}

	for _, subschema := range reachable(root) {
		found, err := files.info(subschema.Location)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %w", ErrInvalid, subschema.Location, err)
		}

		result.infos[subschema] = found
	}

	return result, nil
}

// loader reads schema files, keeping each one's members in order. Its first I/O
// error is kept apart: the compiler reports it as a schema fault.
type loader struct {
	documents map[string]*node
	err       error
}

func (l *loader) Load(location string) (any, error) {
	path, err := jsonschema.FileLoader{}.ToFile(location)
	if err != nil || !onThisMachine(location, path) {
		return nil, fmt.Errorf("%w: %s", errRemote, location)
	}

	data, err := xos.ReadFile(path)
	if err != nil {
		err = fmt.Errorf("read the schema: %w", err)
		if l.err == nil {
			l.err = err
		}

		return nil, err
	}

	ordered, err := parseJSON(data)
	if err != nil {
		return nil, err
	}

	l.documents[path] = ordered

	return ordered.plain(), nil
}

// onThisMachine reports whether path, the file that the file URL location was read
// as, may be read. A file URL can name a host, which reading it as a path drops;
// and on Windows a path names a host by itself, as \\host\share, where opening it
// connects there. So on Windows only a path whose volume is a drive letter is read.
//
// That refuses more than another host. A path with no volume: \\host\..\share has
// none, as a volume holds no "..", and names a host all the same. The \\?\ and \\.\
// forms, a local file's included: the volume of \\?\C:\x is \\?\C:. And a relative
// name under a share: it is absolute by the time it reaches here, so a schema named
// from a working directory on a share, or beside a document on one, is refused.
func onThisMachine(location, path string) bool {
	if parsed, err := url.Parse(location); err != nil || parsed.Host != "" {
		return false
	}

	if runtime.GOOS != "windows" {
		return true
	}

	volume := filepath.VolumeName(path)

	return len(volume) == len("C:") && volume[1] == ':'
}

// info reads the annotation and the properties' order of the subschema at location,
// a file URL and a JSON pointer.
func (l *loader) info(location string) (info, error) {
	parsed, err := url.Parse(location)
	if err != nil {
		return info{}, fmt.Errorf("the location of a subschema: %w", err)
	}

	fragment := parsed.Fragment
	parsed.Fragment = ""

	path, err := jsonschema.FileLoader{}.ToFile(parsed.String())
	if err != nil {
		return info{}, nil //nolint:nilerr // a subschema of a built-in metaschema: it orders nothing
	}

	document := l.documents[path]
	if document == nil || (fragment != "" && !strings.HasPrefix(fragment, "/")) {
		return info{}, nil
	}

	var pointer []string
	if fragment != "" {
		pointer = strings.Split(fragment[1:], "/")
	}

	for i, token := range pointer {
		pointer[i] = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
	}

	object := document.at(pointer)
	if object == nil || object.members == nil {
		return info{}, nil
	}

	result := info{}

	if properties := object.members["properties"]; properties != nil {
		result.properties = properties.keys
	}

	if keysOrder := object.members[annotation]; keysOrder != nil {
		result.order, err = parseOrder(keysOrder)
		if err != nil {
			return info{}, fmt.Errorf("%s: %w", annotation, err)
		}
	}

	return result, nil
}

// reachable returns every subschema the root reaches through the keywords that
// decide what applies to a table or an array element.
func reachable(root *jsonschema.Schema) []*jsonschema.Schema {
	seen := map[*jsonschema.Schema]bool{}

	var result []*jsonschema.Schema

	queue := []*jsonschema.Schema{root}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		if current == nil || seen[current] {
			continue
		}

		seen[current] = true
		result = append(result, current)
		queue = append(queue, children(current)...)
	}

	return result
}

func children(subschema *jsonschema.Schema) []*jsonschema.Schema {
	result := []*jsonschema.Schema{
		subschema.Ref,
		subschema.RecursiveRef,
		subschema.If,
		subschema.Then,
		subschema.Else,
		subschema.Items2020,
	}

	if subschema.DynamicRef != nil {
		result = append(result, subschema.DynamicRef.Ref)
	}

	result = append(result, subschema.AllOf...)
	result = append(result, subschema.AnyOf...)
	result = append(result, subschema.OneOf...)
	result = append(result, subschema.PrefixItems...)

	for _, property := range subschema.Properties {
		result = append(result, property)
	}

	for _, pattern := range subschema.PatternProperties {
		result = append(result, pattern)
	}

	if additional, ok := subschema.AdditionalProperties.(*jsonschema.Schema); ok {
		result = append(result, additional)
	}

	switch items := subschema.Items.(type) {
	case *jsonschema.Schema:
		result = append(result, items)
	case []*jsonschema.Schema:
		result = append(result, items...)
	}

	if additional, ok := subschema.AdditionalItems.(*jsonschema.Schema); ok {
		result = append(result, additional)
	}

	return result
}
