package compiler

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckReportsEveryTemplate(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.katana.html"), "@endif")
	write(t, filepath.Join(dir, "b.katana.html"), "ok\n@if(x")
	write(t, filepath.Join(dir, "c.katana.html"), "<x-nosuch />")
	write(t, filepath.Join(dir, "d.katana.html"), "fine")
	errs := Check(Options{Dir: dir})
	if len(errs) != 3 {
		t.Fatalf("errs = %v", errs)
	}
	want := []string{"a.katana.html:1:1", "b.katana.html:2:", "c.katana.html:1:1"}
	for i, err := range errs {
		var e *Error
		if !errors.As(err, &e) {
			t.Errorf("%v is not an *Error", err)
		}
		if !strings.Contains(err.Error(), want[i]) {
			t.Errorf("errs[%d] = %v, want %s", i, err, want[i])
		}
	}
	if _, err := Generate(Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), "a.katana.html:1:1") {
		t.Errorf("Generate still stops at the first: %v", err)
	}
}

func TestCheckBrokenComponentStillCounts(t *testing.T) {
	// card does not parse; index uses it, and must not be reported as
	// using an unknown component.
	dir := t.TempDir()
	write(t, filepath.Join(dir, "components", "card.katana.html"), "@props(title string)\n@if(")
	write(t, filepath.Join(dir, "index.katana.html"), `<x-card title="a" />`)
	errs := Check(Options{Dir: dir})
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "components/card.katana.html") {
		t.Fatalf("errs = %v", errs)
	}
}

func TestCheckOverlay(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.katana.html"), "@if(x")
	// The unsaved buffer fixes a; new is only in the editor.
	errs := Check(Options{Dir: dir, Overlay: map[string][]byte{
		"a.katana.html":   []byte("@if(true) y @endif"),
		"new.katana.html": []byte("@endforeach"),
	}})
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "new.katana.html:1:1") {
		t.Fatalf("errs = %v", errs)
	}
	files, err := Generate(Options{Dir: dir, Overlay: map[string][]byte{"a.katana.html": []byte("hi")}})
	if err != nil || len(files) != 1 || !strings.Contains(string(files[0].Source), `hi`) {
		t.Fatalf("Generate with overlay: %v %v", files, err)
	}
}
