// Package phptest runs PHP scripts from tests, to check that Golara and
// the source framework read each other's data (hashes, encrypted
// payloads).
//
// Tests that use it skip when php is not on the PATH. Tests that load the
// source framework's classes also need its checkout: GOLARA_SOURCE_FRAMEWORK
// names the directory that holds src/Illuminate, and a framework directory
// next to the module root is used when the variable is unset. Set
// GOLARA_PHP=0 to skip them all.
package phptest

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// PHP returns the path of the php binary, or skips t.
func PHP(t testing.TB) string {
	t.Helper()
	if os.Getenv("GOLARA_PHP") == "0" {
		t.Skip("GOLARA_PHP=0")
	}
	php, err := exec.LookPath("php")
	if err != nil {
		t.Skip("php is not on the PATH")
	}
	return php
}

// SourceFramework returns the source framework's checkout (the directory
// holding src/Illuminate), or skips t.
func SourceFramework(t testing.TB) string {
	t.Helper()
	dir := os.Getenv("GOLARA_SOURCE_FRAMEWORK")
	if dir == "" {
		_, file, _, _ := runtime.Caller(0)
		// internal/phptest/phptest.go -> module root -> sibling.
		dir = filepath.Join(filepath.Dir(file), "..", "..", "..", "framework")
	}
	if _, err := os.Stat(filepath.Join(dir, "src", "Illuminate")); err != nil {
		t.Skip("the source framework checkout was not found: set GOLARA_SOURCE_FRAMEWORK")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// Run runs the PHP script at path with args, writes input to its stdin as
// JSON, and decodes its stdout as JSON into out. It fails t when the script
// fails.
func Run(t testing.TB, script string, input, out any, args ...string) {
	t.Helper()
	php := PHP(t)
	in, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(php, append([]string{script}, args...)...)
	cmd.Stdin = bytes.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("php %s: %v\nstderr: %s\nstdout: %s", script, err, stderr.String(), stdout.String())
	}
	if err := json.Unmarshal(stdout.Bytes(), out); err != nil {
		t.Fatalf("php %s: decode output: %v\n%s", script, err, stdout.String())
	}
}
