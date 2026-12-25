package toml_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"go.farcloser.world/toml"
)

// TestLoadSchemaRefusesAReferenceToAnotherHost holds LoadSchema to refusing a file
// URL that names a host, where it read the path on this machine and dropped the
// host.
func TestLoadSchemaRefusesAReferenceToAnotherHost(t *testing.T) {
	t.Parallel()

	references := map[string]string{
		"a file URL with a host":    "file://host.invalid/share/other.json",
		"a reference with a host":   "//host.invalid/share/other.json",
		"a file URL to this host":   "file://localhost/share/other.json",
		"a host and a drive":        "file://host.invalid/C:/other.json",
		"a host, a port, a pointer": "file://host.invalid:445/share/other.json#/$defs/a",
	}

	for name, reference := range references {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := toml.LoadSchema(writeSchema(t, `{"$ref": "`+reference+`"}`))
			if !errors.Is(err, toml.ErrSchema) {
				t.Fatalf("LoadSchema = %v, want an error wrapping ErrSchema", err)
			}
		})
	}
}

// TestLoadSchemaRefusesAPathOnAnotherHost holds LoadSchema, on Windows, to refusing
// a path that names a host, before anything is opened: opening it is
// what connects.
func TestLoadSchemaRefusesAPathOnAnotherHost(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "windows" {
		t.Skip("only a Windows path names a host")
	}

	paths := map[string]string{
		"a share":               `\\host.invalid\share\schema.json`,
		"a share, with slashes": `//host.invalid/share/schema.json`,
	}

	for name, path := range paths {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, err := toml.LoadSchema(path); !errors.Is(err, toml.ErrSchema) {
				t.Fatalf("LoadSchema(%s) = %v, want an error wrapping ErrSchema", path, err)
			}
		})
	}

	// A share whose name holds ".." is one that Go reads no volume in, and a
	// reference keeps the dots when they are escaped.
	references := map[string]string{
		"a share":                        "file://///host.invalid/share/other.json",
		"a share above itself":           "file://///host.invalid/%2E%2E/other.json",
		"a share by the device, above":   "file://///%2E/UNC/a/%2E%2E/host.invalid/share/other.json",
		"a share by the long form":       "file://///%3F/UNC/host.invalid/%2E%2E/other.json",
		"a share above itself, escaped":  "file:///%5C%5Chost.invalid%5C..%5Cother.json",
		"a path with no drive":           "file:///share/other.json",
		"a share by the device":          "file://///%2E/UNC/host.invalid/share/other.json",
		"a share by the long form, bare": "file://///%3F/UNC/host.invalid/share/other.json",
	}

	for name, reference := range references {
		t.Run("a reference to "+name, func(t *testing.T) {
			t.Parallel()

			_, err := toml.LoadSchema(writeSchema(t, `{"$ref": "`+reference+`"}`))
			if !errors.Is(err, toml.ErrSchema) {
				t.Fatalf("LoadSchema = %v, want an error wrapping ErrSchema", err)
			}
		})
	}
}

// TestLoadSchemaReadsAPathWithEitherSeparator holds LoadSchema to reading a
// schema named by its absolute path with slashes, which is how a path is
// written on every system and how one may be on Windows, where a slash after
// the drive letter read as a URL of the scheme that letter is.
func TestLoadSchemaReadsAPathWithEitherSeparator(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	for name, content := range map[string]string{
		"schema.json": `{"$ref": "other.json"}`,
		"other.json":  `{"type": "object", "required": ["name"]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	doc, err := toml.Parse([]byte("other = 1\n"))
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"schema.json", "other.json"} {
		for _, path := range []string{filepath.Join(dir, name), filepath.ToSlash(filepath.Join(dir, name))} {
			schema, err := toml.LoadSchema(path)
			if err != nil {
				t.Errorf("LoadSchema(%s) = %v, want the schema", path, err)

				continue
			}

			// The file wanted was read, by itself or as the one referred to.
			if err := doc.Validate(schema); !errors.Is(err, toml.ErrViolation) {
				t.Errorf("under LoadSchema(%s), Validate = %v, want a violation: no name", path, err)
			}
		}
	}
}

// TestLoadSchemaReadsARelativePath holds LoadSchema to reading a schema named
// relative to the working directory, and the file it refers to beside it, on
// every system: where only a path on a drive letter is read, a relative one names
// no drive until it is made absolute. It runs alone: the working directory it
// changes is every test's.
func TestLoadSchemaReadsARelativePath(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "nested")

	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	for path, content := range map[string]string{
		filepath.Join(dir, "schema.json"):       `{"$ref": "nested/other.json"}`,
		filepath.Join(nested, "other.json"):     `{"type": "object", "required": ["name"]}`,
		filepath.Join(nested, "schema.json"):    `{"$ref": "../schema.json"}`,
		filepath.Join(nested, "rooted.json"):    `{"$ref": "other.json#"}`,
		filepath.Join(dir, "with a space.json"): `{"$ref": "./nested/other.json"}`,
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Chdir(dir)

	doc, err := toml.Parse([]byte("other = 1\n"))
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		"schema.json",
		filepath.Join(".", "schema.json"),
		filepath.Join("nested", "schema.json"),
		filepath.Join("nested", "..", "nested", "rooted.json"),
		"nested/schema.json",
		"with a space.json",
	} {
		schema, err := toml.LoadSchema(path)
		if err != nil {
			t.Errorf("LoadSchema(%s) = %v, want the schema", path, err)

			continue
		}

		// The file referred to was read: it is the one that wants a name.
		if err := doc.Validate(schema); !errors.Is(err, toml.ErrViolation) {
			t.Errorf("under LoadSchema(%s), Validate = %v, want a violation: no name", path, err)
		}
	}
}
