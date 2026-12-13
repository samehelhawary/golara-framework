package term

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// History is the list of entered lines, oldest first, with each line
// once and at most a maximum number of them. When it has a file, it is
// read from it and every added line is appended to it, one per line.
type History struct {
	path    string
	max     int
	entries []string
}

// NewHistory returns an empty history of at most limit lines (none
// when limit is 0 or less) that is kept in memory only.
func NewHistory(limit int) *History { return &History{max: limit} }

// LoadHistory returns the history of at most limit lines kept in the file
// at path. A missing file is an empty history; the file and its
// directory are created on the first Add. When the file holds repeated
// lines or more than limit lines, it is rewritten with the lines kept.
func LoadHistory(path string, limit int) (*History, error) {
	h := &History{path: path, max: limit}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return h, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return h, nil
	}
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n"), "\n")
	for _, l := range lines {
		h.push(l)
	}
	if len(h.entries) != len(lines) {
		content := ""
		if len(h.entries) > 0 {
			content = strings.Join(h.entries, "\n") + "\n"
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return nil, err
		}
	}
	return h, nil
}

// Entries returns the lines, oldest first. The slice is the history's
// own: do not change it.
func (h *History) Entries() []string { return h.entries }

// push adds line in memory: a blank line is ignored and an earlier copy
// of the line is removed. It reports whether line was added.
func (h *History) push(line string) bool {
	if strings.TrimSpace(line) == "" {
		return false
	}
	if i := slices.Index(h.entries, line); i >= 0 {
		h.entries = slices.Delete(h.entries, i, i+1)
	}
	h.entries = append(h.entries, line)
	if h.max > 0 && len(h.entries) > h.max {
		h.entries = slices.Delete(h.entries, 0, len(h.entries)-h.max)
	}
	return true
}

// Add appends line to the history and to its file; line breaks in it
// become spaces. A blank line is ignored; a line already in the history
// moves to the end. The error is the file's: the line is in the history
// anyway.
func (h *History) Add(line string) error {
	line = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(line)
	if !h.push(line) || h.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(h.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
