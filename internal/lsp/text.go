package lsp

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

// Position is the protocol's: a zero-based line, and a character
// counted in UTF-16 code units.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range is the protocol's: from Start up to End, which it excludes.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// lineStarts returns the byte offset of each line of text.
func lineStarts(text string) []int {
	starts := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// lineAt returns line i of text without its line ending.
func lineAt(text string, starts []int, i int) string {
	if i < 0 || i >= len(starts) {
		return ""
	}
	end := len(text)
	if i+1 < len(starts) {
		end = starts[i+1] - 1
	}
	return strings.TrimSuffix(text[starts[i]:end], "\r")
}

// utf16Len counts the UTF-16 code units of s.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += units(r)
	}
	return n
}

// units is the number of UTF-16 code units of r; an invalid byte reads
// as U+FFFD, one unit.
func units(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

// offsetOf converts a protocol position to a byte offset in text; a
// position past the end of its line is the end of the line.
func offsetOf(text string, starts []int, p Position) int {
	if p.Line >= len(starts) {
		return len(text)
	}
	if p.Line < 0 {
		return 0
	}
	line := lineAt(text, starts, p.Line)
	n := 0
	for i, r := range line {
		if n >= p.Character {
			return starts[p.Line] + i
		}
		n += units(r)
	}
	return starts[p.Line] + len(line)
}

// positionOf converts a byte offset in text to a protocol position.
func positionOf(text string, starts []int, off int) Position {
	if off > len(text) {
		off = len(text)
	}
	line := 0
	for line+1 < len(starts) && starts[line+1] <= off {
		line++
	}
	seg := text[starts[line]:off]
	for !utf8.ValidString(seg) && len(seg) > 0 { // inside a rune
		seg = seg[:len(seg)-1]
	}
	return Position{Line: line, Character: utf16Len(seg)}
}

// uriToPath turns a file URI into a path of this system.
func uriToPath(uri string) (string, bool) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return "", false
	}
	p := u.Path
	if runtime.GOOS == "windows" {
		p = strings.TrimPrefix(p, "/") // /d:/x → d:/x
		if u.Host != "" {              // file://server/share
			p = "//" + u.Host + "/" + p
		}
	}
	return filepath.Clean(filepath.FromSlash(p)), true
}

// pathToURI turns a path into a file URI.
func pathToURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// samePath compares paths as the file system does: without case on
// Windows.
func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
