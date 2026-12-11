package filesystem

import (
	"context"
	"fmt"
)

// TB is the part of testing.TB the assertions use.
type TB interface {
	Helper()
	Errorf(format string, args ...any)
}

// AssertExists checks that each path exists and, when content is given,
// that the file holds it: the source framework's assertExists.
func (a *Adapter) AssertExists(t TB, path string, content ...string) *Adapter {
	t.Helper()
	ctx := context.Background()
	ok, err := a.Exists(ctx, path)
	if err != nil || !ok {
		t.Errorf("Unable to find a file or directory at path [%s].%s", path, errNote(err))
		return a
	}
	if len(content) > 0 {
		actual, err := a.Get(ctx, path)
		if err != nil {
			t.Errorf("File or directory [%s] was found, but could not be read: %v", path, err)
		} else if string(actual) != content[0] {
			t.Errorf("File or directory [%s] was found, but content [%s] does not match [%s].", path, actual, content[0])
		}
	}
	return a
}

// AssertMissing checks that nothing exists at each path.
func (a *Adapter) AssertMissing(t TB, paths ...string) *Adapter {
	t.Helper()
	for _, p := range paths {
		ok, err := a.Exists(context.Background(), p)
		if err != nil || ok {
			t.Errorf("Found unexpected file or directory at path [%s].%s", p, errNote(err))
		}
	}
	return a
}

// AssertCount checks the number of files in path (with those below when
// recursive).
func (a *Adapter) AssertCount(t TB, path string, count int, recursive ...bool) *Adapter {
	t.Helper()
	files, err := a.Files(context.Background(), path, recursive...)
	if err != nil || len(files) != count {
		t.Errorf("Expected [%d] files at [%s], but found [%d].%s", count, path, len(files), errNote(err))
	}
	return a
}

// AssertDirectoryEmpty checks that a directory has no files.
func (a *Adapter) AssertDirectoryEmpty(t TB, path string) *Adapter {
	t.Helper()
	files, err := a.AllFiles(context.Background(), path)
	if err != nil || len(files) != 0 {
		t.Errorf("Directory [%s] is not empty.%s", path, errNote(err))
	}
	return a
}

// AssertEmpty checks that the disk has no files.
func (a *Adapter) AssertEmpty(t TB) *Adapter {
	t.Helper()
	files, err := a.AllFiles(context.Background(), "")
	if err != nil || len(files) != 0 {
		t.Errorf("Disk is not empty.%s", errNote(err))
	}
	return a
}

func errNote(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf(" (%v)", err)
}
