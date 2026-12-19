package dock

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/template"
)

// ErrLayout is returned by Add for a compose.yaml it cannot edit: one
// not written by Install, or changed too much since.
var ErrLayout = errors.New("dock: compose.yaml does not have the layout dock:install writes " +
	"(a services: section with app first, then a top-level volumes: section); add the service by hand")

// baseCompose renders the compose file with the application alone.
func baseCompose(name, version string) (string, error) {
	src, err := templates.ReadFile("templates/compose.yaml.tmpl")
	if err != nil {
		return "", err
	}
	t, err := template.New("compose").Delims("[[", "]]").Option("missingkey=error").Parse(string(src))
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	err = t.Execute(&b, struct{ Name, Version string }{name, version})
	return b.String(), err
}

// appBuild is the line of a service template that stands for the build
// section of app: the service runs the application in the same image.
const appBuild = "    [[ app build ]]"

// hasService reports whether the compose text defines service name.
func hasService(text, name string) bool {
	lines := strings.Split(text, "\n")
	start, end := section(lines, "services:")
	if start < 0 {
		return false
	}
	for _, l := range lines[start+1 : end] {
		if l == "  "+name+":" {
			return true
		}
	}
	return false
}

// present returns the known services the compose text defines.
func present(text string) []Service {
	var out []Service
	for _, s := range Services {
		if hasService(text, s.Name) {
			out = append(out, s)
		}
	}
	return out
}

// addService adds s to the compose text: its block at the end of
// services:, its volume under volumes: and, unless it is optional, a
// depends_on entry in app.
func addService(text string, s Service) (string, error) {
	lines := strings.Split(text, "\n")
	sStart, sEnd := section(lines, "services:")
	vStart, vEnd := section(lines, "volumes:")
	if sStart < 0 || vStart < 0 || vStart < sStart {
		return "", ErrLayout
	}
	aStart, aEnd := child(lines, sStart+1, sEnd, "  app:", 2)
	if aStart < 0 {
		return "", ErrLayout
	}

	blk := strings.Split(strings.TrimRight(block(s), "\n"), "\n")
	if i := slices.Index(blk, appBuild); i >= 0 {
		bStart, bEnd := child(lines, aStart+1, aEnd, "    build:", 4)
		if bStart < 0 {
			return "", ErrLayout
		}
		blk = slices.Replace(blk, i, i+1, lines[bStart:bEnd]...)
	}

	// Edit from the bottom up, so earlier indexes stay valid.
	if s.Volume != "" {
		lines = insert(lines, vEnd, "  "+s.Volume+":")
	}
	// The new block goes after the last service, before the blank lines
	// that end the section.
	at := sEnd
	for at > sStart+1 && strings.TrimSpace(lines[at-1]) == "" {
		at--
	}
	lines = insert(lines, at, append([]string{""}, blk...)...)
	if s.Optional {
		return strings.Join(lines, "\n"), nil
	}

	dep := []string{"      " + s.Name + ":", "        condition: service_healthy"}
	dStart, dEnd := child(lines, aStart+1, aEnd, "    depends_on:", 4)
	if dStart >= 0 {
		lines = insert(lines, dEnd, dep...)
	} else {
		lines = insert(lines, aEnd, append([]string{"    depends_on:"}, dep...)...)
	}
	return strings.Join(lines, "\n"), nil
}

// section returns the line of the top-level key and the end of its
// section: the next top-level key, or the end of the file.
func section(lines []string, key string) (int, int) {
	start := -1
	for i, l := range lines {
		if l == key {
			start = i
			break
		}
	}
	if start < 0 {
		return -1, -1
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if l := lines[i]; l != "" && l[0] != ' ' && l[0] != '#' {
			end = i
			break
		}
	}
	// A file that ends with a newline has a last empty "line"; keep
	// insertions before it.
	for end > start+1 && lines[end-1] == "" && end == len(lines) {
		end--
	}
	return start, end
}

// child finds the line key between from and to and the end of its block:
// the next non-blank line indented by indent or less.
func child(lines []string, from, to int, key string, indent int) (int, int) {
	for i := from; i < to; i++ {
		if lines[i] != key {
			continue
		}
		end := i + 1
		for end < to && (strings.TrimSpace(lines[end]) == "" || indentOf(lines[end]) > indent) {
			end++
		}
		// Trailing blank lines belong to what follows.
		for end > i+1 && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		return i, end
	}
	return -1, -1
}

func indentOf(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }

func insert(lines []string, at int, add ...string) []string {
	return append(lines[:at], append(add, lines[at:]...)...)
}

// compose returns the full compose file for services.
func compose(name, version string, services []Service) (string, error) {
	text, err := baseCompose(name, version)
	if err != nil {
		return "", err
	}
	for _, s := range services {
		if text, err = addService(text, s); err != nil {
			return "", fmt.Errorf("dock: %s: %w", s.Name, err)
		}
	}
	return text, nil
}
