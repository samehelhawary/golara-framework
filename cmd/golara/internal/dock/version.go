package dock

import (
	"os"
	"path/filepath"
	"regexp"
)

// versionArgRe is a GOLARA_VERSION build argument in compose.yaml.
var versionArgRe = regexp.MustCompile(`(?m)^(\s+GOLARA_VERSION:[ \t]*)(\S+)[ \t]*$`)

// SyncVersion makes the GOLARA_VERSION build arguments of compose.yaml in
// dir name the framework version go.mod requires, so "golara dock build"
// installs the golara tool of that version after the framework is
// upgraded. It returns the version it replaced and the new one; from is
// empty when nothing changed (no argument, already that version, or a
// go.mod without a usable version).
func SyncVersion(dir string) (from, to string, err error) {
	to = FrameworkVersion(dir)
	if to == "latest" {
		return "", to, nil
	}
	path := filepath.Join(dir, ComposeFile)
	b, err := os.ReadFile(path)
	if err != nil {
		return "", to, err
	}
	out := versionArgRe.ReplaceAllFunc(b, func(line []byte) []byte {
		m := versionArgRe.FindSubmatch(line)
		if string(m[2]) != to {
			from = string(m[2])
		}
		return append(append([]byte(nil), m[1]...), to...)
	})
	if from == "" {
		return "", to, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", to, err
	}
	return from, to, os.WriteFile(path, out, info.Mode().Perm())
}
