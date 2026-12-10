package compiler

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden outputs in testdata")

// archive is a txtar file: a comment, then "-- name --" sections.
type archive struct {
	comment string
	files   []section
}

type section struct{ name, data string }

func parseArchive(src string) archive {
	var a archive
	lines := strings.SplitAfter(src, "\n")
	cur := -1
	var b strings.Builder
	flush := func() {
		if cur < 0 {
			a.comment = b.String()
		} else {
			a.files[cur].data = b.String()
		}
		b.Reset()
	}
	for _, l := range lines {
		t := strings.TrimRight(l, "\r\n")
		if strings.HasPrefix(t, "-- ") && strings.HasSuffix(t, " --") && len(t) > 6 {
			flush()
			a.files = append(a.files, section{name: t[3 : len(t)-3]})
			cur = len(a.files) - 1
			continue
		}
		b.WriteString(l)
	}
	flush()
	return a
}

func (a archive) format() string {
	var b strings.Builder
	b.WriteString(a.comment)
	for _, f := range a.files {
		b.WriteString("-- " + f.name + " --\n" + f.data)
		if f.data != "" && !strings.HasSuffix(f.data, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// renderBody returns the statements of the generated render function,
// dedented, or the full file when full is set.
func renderBody(src []byte, full bool) string {
	s := string(src)
	if full {
		return s
	}
	start := strings.Index(s, "func T(w *katana.Writer, d TData) error {\n")
	end := strings.LastIndex(s, "\treturn w.Err()\n}")
	if start < 0 || end < 0 {
		return s
	}
	body := s[start+len("func T(w *katana.Writer, d TData) error {\n") : end]
	// Every view starts by running its composers; the goldens leave the
	// line out.
	body = strings.TrimPrefix(body, "\td = view.Compose(w, \"t\", d)\n")
	var b strings.Builder
	for _, l := range strings.SplitAfter(body, "\n") {
		b.WriteString(strings.TrimPrefix(l, "\t"))
	}
	return b.String()
}

// TestGolden compiles each template section of testdata/*.txtar and
// compares the generated render body (name.go), the whole file
// (name.file) or the error (name.err). Each archive's comment names the
// source framework tests it ports.
func TestGolden(t *testing.T) {
	paths, err := filepath.Glob("testdata/*.txtar")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no golden files: %v", err)
	}
	sort.Strings(paths)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		a := parseArchive(strings.ReplaceAll(string(raw), "\r\n", "\n"))
		changed := false
		for i := 0; i < len(a.files); i++ {
			tpl := a.files[i]
			if !strings.HasSuffix(tpl.name, ".katana") {
				continue
			}
			name := strings.TrimSuffix(tpl.name, ".katana")
			src := strings.TrimSuffix(tpl.data, "\n")
			t.Run(filepath.Base(path)+"/"+name, func(t *testing.T) {
				out, cerr := CompileSource(name+Suffix, []byte(src), CompileOptions{View: "t", Package: "views"})
				want := -1
				if i+1 < len(a.files) && strings.HasPrefix(a.files[i+1].name, name+".") {
					want = i + 1
				}
				kind := ".go"
				if want >= 0 {
					kind = strings.TrimPrefix(a.files[want].name, name)
				}
				var got string
				switch {
				case cerr != nil:
					got = cerr.Error() + "\n"
					if kind != ".err" && !*update {
						t.Fatalf("compile error: %v", cerr)
					}
					kind = ".err"
				default:
					got = renderBody(out, kind == ".file")
					if kind == ".err" {
						kind = ".go"
					}
				}
				if *update {
					sec := section{name: name + kind, data: got}
					if want >= 0 {
						a.files[want] = sec
					} else {
						a.files = append(a.files[:i+1], append([]section{sec}, a.files[i+1:]...)...)
					}
					changed = true
					return
				}
				if want < 0 {
					t.Fatalf("no expected output for %s (run with -update)", name)
				}
				if exp := a.files[want].data; strings.TrimRight(exp, "\n") != strings.TrimRight(got, "\n") {
					t.Errorf("%s\n--- got ---\n%s\n--- want ---\n%s", name, got, exp)
				}
			})
		}
		if *update && changed {
			if err := os.WriteFile(path, []byte(a.format()), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestArchiveRoundTrip(t *testing.T) {
	src := "comment\n-- a.katana --\nx\n-- a.go --\ny\n"
	if got := parseArchive(src).format(); got != src {
		t.Errorf("round trip = %q", got)
	}
	if !bytes.Contains([]byte(renderBody([]byte("no func"), false)), []byte("no func")) {
		t.Error("renderBody fallback")
	}
}
