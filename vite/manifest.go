package vite

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// Error is a Vite error (the source framework's ViteException); the
// message is the source framework's.
type Error struct {
	Message  string
	notFound bool
}

func (e *Error) Error() string { return e.Message }

// Is reports whether the error is ErrManifestNotFound.
func (e *Error) Is(target error) bool { return target == ErrManifestNotFound && e.notFound }

// ErrManifestNotFound matches, with errors.Is, the error for a missing
// build manifest (ViteManifestNotFoundException).
var ErrManifestNotFound = errors.New("vite: manifest not found")

func errorf(format string, args ...any) error {
	return &Error{Message: fmt.Sprintf(format, args...)}
}

// Chunk is a manifest entry as Vite writes it: file, src, css, imports,
// dynamicImports, integrity and any other keys.
type Chunk map[string]any

// File returns the chunk's built file, relative to the build directory.
func (c Chunk) File() string { s, _ := c["file"].(string); return s }

// Src returns the chunk's source path, "" when it has none.
func (c Chunk) Src() string { s, _ := c["src"].(string); return s }

// CSS returns the CSS files the chunk imports.
func (c Chunk) CSS() []string { return stringList(c["css"]) }

// Imports returns the manifest keys of the chunks the chunk imports.
func (c Chunk) Imports() []string { return stringList(c["imports"]) }

// DynamicImports returns the manifest keys of the chunks the chunk
// imports dynamically.
func (c Chunk) DynamicImports() []string { return stringList(c["dynamicImports"]) }

func stringList(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// Manifest is a parsed build manifest; it keeps the order of its keys.
type Manifest struct {
	keys   []string
	chunks map[string]Chunk
	byFile map[string]string // file → first key with that file
}

// Get returns the chunk under key.
func (m *Manifest) Get(key string) (Chunk, bool) {
	if m == nil {
		return nil, false
	}
	c, ok := m.chunks[key]
	return c, ok
}

// Keys returns the manifest keys in file order.
func (m *Manifest) Keys() []string {
	if m == nil {
		return nil
	}
	return append([]string(nil), m.keys...)
}

// Len returns the number of chunks.
func (m *Manifest) Len() int {
	if m == nil {
		return 0
	}
	return len(m.keys)
}

// cssChunk returns the manifest key and chunk whose file is css, the
// first in manifest order ("" and nil when none).
func (m *Manifest) cssChunk(css string) (string, Chunk) {
	if key, ok := m.byFile[css]; ok {
		return key, m.chunks[key]
	}
	return "", nil
}

// ParseManifest parses a Vite build manifest.
func ParseManifest(data []byte) (*Manifest, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	m := &Manifest{chunks: map[string]Chunk{}, byFile: map[string]string{}}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		if d == '[' { // an empty manifest written as a PHP array
			return m, nil
		}
		return nil, errors.New("vite: the manifest is not a JSON object")
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := kt.(string)
		var c Chunk
		if err := dec.Decode(&c); err != nil {
			return nil, err
		}
		if _, dup := m.chunks[key]; !dup {
			m.keys = append(m.keys, key)
		}
		m.chunks[key] = c
		if f := c.File(); f != "" {
			if _, seen := m.byFile[f]; !seen {
				m.byFile[f] = key
			}
		}
	}
	return m, nil
}

func (v *Vite) manifestPath(buildDir string) string {
	return v.publicPath(buildDir + "/" + v.cfg.ManifestFilename)
}

// Manifest returns the parsed build manifest of buildDirectory (the
// configured one when omitted). It is cached, and read again when a new
// build replaced it, unless Config.NoHotFile is set. The manifest is
// shared by every caller and every render: read it, do not change its
// chunks.
func (v *Vite) Manifest(buildDirectory ...string) (*Manifest, error) {
	path := v.manifestPath(v.buildDir(buildDirectory))
	return load(&v.manifests, path, v.cfg.NoHotFile, func() (*Manifest, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, &Error{Message: "Vite manifest not found at: " + path, notFound: true}
		}
		m, err := ParseManifest(data)
		if err != nil {
			return nil, errorf("The Vite manifest at [%s] is not valid JSON: %v", path, err)
		}
		return m, nil
	})
}

func chunk(m *Manifest, file string) (Chunk, error) {
	c, ok := m.Get(file)
	if !ok {
		return nil, errorf("Unable to locate file in Vite manifest: %s.", file)
	}
	return c, nil
}

// resolveImports returns the keys of the chunks chunk imports,
// transitively, each once, depth first.
func resolveImports(m *Manifest, c Chunk) []string {
	seen := map[string]bool{}
	var imports []string
	var collect func(c Chunk)
	collect = func(c Chunk) {
		for _, imp := range c.Imports() {
			if seen[imp] {
				continue
			}
			seen[imp] = true
			imports = append(imports, imp)
			if next, ok := m.Get(imp); ok {
				collect(next)
			}
		}
	}
	collect(c)
	return imports
}
