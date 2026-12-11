// Package disktest has the contract tests of filesystem.Disk: every
// driver, core or contrib, runs them to behave like the others. It is the
// shared contract suite of the source framework's Flysystem adapters.
//
//	func TestContract(t *testing.T) {
//		disktest.Run(t, func(t *testing.T) filesystem.Disk { return newDisk(t) }, disktest.Options{})
//	}
package disktest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/filesystem"
)

// Options tune the suite for a driver's limits.
type Options struct {
	// NoVisibility skips the visibility checks (drivers without
	// visibility, or local disks on Windows, where modes are not kept).
	NoVisibility bool
	// NoEmptyDirectories skips the checks that an empty directory made
	// with MakeDirectory exists (object stores without directory
	// markers).
	NoEmptyDirectories bool
}

// Run runs the contract tests; newDisk returns an empty disk for each
// subtest.
func Run(t *testing.T, newDisk func(t *testing.T) filesystem.Disk, opts Options) {
	t.Helper()
	ctx := context.Background()
	put := func(t *testing.T, d filesystem.Disk, p, s string) {
		t.Helper()
		if err := d.Put(ctx, p, strings.NewReader(s)); err != nil {
			t.Fatalf("Put(%s): %v", p, err)
		}
	}
	get := func(t *testing.T, d filesystem.Disk, p string) string {
		t.Helper()
		b, err := d.Get(ctx, p)
		if err != nil {
			t.Fatalf("Get(%s): %v", p, err)
		}
		return string(b)
	}
	exists := func(t *testing.T, d filesystem.Disk, p string) bool {
		t.Helper()
		ok, err := d.Exists(ctx, p)
		if err != nil {
			t.Fatalf("Exists(%s): %v", p, err)
		}
		return ok
	}

	t.Run("PutGet", func(t *testing.T) {
		d := newDisk(t)
		put(t, d, "file.txt", "hello")
		if got := get(t, d, "file.txt"); got != "hello" {
			t.Fatalf("Get = %q", got)
		}
		put(t, d, "file.txt", "replaced")
		if got := get(t, d, "file.txt"); got != "replaced" {
			t.Fatalf("Get after overwrite = %q", got)
		}
		put(t, d, "a/b/c/nested.txt", "deep")
		if got := get(t, d, "/a/b/c/nested.txt"); got != "deep" {
			t.Fatalf("Get nested = %q", got)
		}
		put(t, d, "empty.txt", "")
		if got := get(t, d, "empty.txt"); got != "" {
			t.Fatalf("Get empty = %q", got)
		}
	})

	t.Run("ReadStream", func(t *testing.T) {
		d := newDisk(t)
		big := bytes.Repeat([]byte("0123456789abcdef"), 1<<16) // 1 MiB
		if err := d.Put(ctx, "big.bin", bytes.NewReader(big)); err != nil {
			t.Fatal(err)
		}
		rc, err := d.ReadStream(ctx, "big.bin")
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil || !bytes.Equal(got, big) {
			t.Fatalf("ReadStream: %d bytes, %v", len(got), err)
		}
	})

	t.Run("Missing", func(t *testing.T) {
		d := newDisk(t)
		if _, err := d.Get(ctx, "missing.txt"); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("Get missing: %v, want fs.ErrNotExist", err)
		}
		if _, err := d.ReadStream(ctx, "missing.txt"); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("ReadStream missing: %v, want fs.ErrNotExist", err)
		}
		if _, err := d.Stat(ctx, "missing.txt"); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("Stat missing: %v, want fs.ErrNotExist", err)
		}
		if exists(t, d, "missing.txt") {
			t.Fatal("Exists(missing) = true")
		}
		if err := d.Copy(ctx, "missing.txt", "b.txt"); err == nil {
			t.Fatal("Copy of a missing file succeeded")
		}
		if err := d.Move(ctx, "missing.txt", "b.txt"); err == nil {
			t.Fatal("Move of a missing file succeeded")
		}
		for _, err := range d.List(ctx, "no/such/dir", true) {
			t.Fatalf("List of a missing directory yielded an entry (%v)", err)
		}
	})

	t.Run("ExistsAndStat", func(t *testing.T) {
		d := newDisk(t)
		put(t, d, "dir/file.txt", "12345")
		if !exists(t, d, "dir/file.txt") || !exists(t, d, "dir") {
			t.Fatal("Exists is false for a file or its directory")
		}
		fi, err := d.Stat(ctx, "dir/file.txt")
		if err != nil {
			t.Fatal(err)
		}
		if fi.IsDir || fi.Size != 5 || fi.Path != "dir/file.txt" {
			t.Fatalf("Stat file = %+v", fi)
		}
		fi, err = d.Stat(ctx, "dir")
		if err != nil || !fi.IsDir {
			t.Fatalf("Stat dir = %+v, %v", fi, err)
		}
	})

	t.Run("Delete", func(t *testing.T) {
		d := newDisk(t)
		put(t, d, "a.txt", "a")
		put(t, d, "b.txt", "b")
		if err := d.Delete(ctx, "a.txt", "b.txt", "missing.txt"); err != nil {
			t.Fatal(err)
		}
		if exists(t, d, "a.txt") || exists(t, d, "b.txt") {
			t.Fatal("deleted files still exist")
		}
	})

	t.Run("CopyMove", func(t *testing.T) {
		d := newDisk(t)
		put(t, d, "src.txt", "content")
		if err := d.Copy(ctx, "src.txt", "copies/dst.txt"); err != nil {
			t.Fatal(err)
		}
		if get(t, d, "copies/dst.txt") != "content" || get(t, d, "src.txt") != "content" {
			t.Fatal("Copy did not keep both files")
		}
		if err := d.Move(ctx, "src.txt", "moved/dst.txt"); err != nil {
			t.Fatal(err)
		}
		if exists(t, d, "src.txt") || get(t, d, "moved/dst.txt") != "content" {
			t.Fatal("Move did not move the file")
		}
	})

	t.Run("List", func(t *testing.T) {
		d := newDisk(t)
		put(t, d, "root.txt", "r")
		put(t, d, "a/one.txt", "1")
		put(t, d, "a/b/two.txt", "2")
		collect := func(dir string, recursive bool) (files, dirs []string) {
			for fi, err := range d.List(ctx, dir, recursive) {
				if err != nil {
					t.Fatal(err)
				}
				if fi.IsDir {
					dirs = append(dirs, fi.Path)
				} else {
					files = append(files, fi.Path)
				}
			}
			slices.Sort(files)
			slices.Sort(dirs)
			return files, dirs
		}
		files, dirs := collect("", false)
		if !slices.Equal(files, []string{"root.txt"}) || !slices.Equal(dirs, []string{"a"}) {
			t.Fatalf("List root = %v %v", files, dirs)
		}
		files, dirs = collect("", true)
		if !slices.Equal(files, []string{"a/b/two.txt", "a/one.txt", "root.txt"}) || !slices.Equal(dirs, []string{"a", "a/b"}) {
			t.Fatalf("List root recursive = %v %v", files, dirs)
		}
		files, dirs = collect("a", false)
		if !slices.Equal(files, []string{"a/one.txt"}) || !slices.Equal(dirs, []string{"a/b"}) {
			t.Fatalf("List a = %v %v", files, dirs)
		}
		n := 0
		for _, err := range d.List(ctx, "", true) {
			if err != nil {
				t.Fatal(err)
			}
			n++
			break
		}
		if n != 1 {
			t.Fatal("List did not stop when the loop broke")
		}
	})

	t.Run("Directories", func(t *testing.T) {
		d := newDisk(t)
		if !opts.NoEmptyDirectories {
			if err := d.MakeDirectory(ctx, "made/inner"); err != nil {
				t.Fatal(err)
			}
			if !exists(t, d, "made/inner") {
				t.Fatal("MakeDirectory: directory does not exist")
			}
		}
		put(t, d, "tree/a.txt", "a")
		put(t, d, "tree/sub/b.txt", "b")
		put(t, d, "treehouse.txt", "kept")
		if err := d.DeleteDirectory(ctx, "tree"); err != nil {
			t.Fatal(err)
		}
		if exists(t, d, "tree/a.txt") || exists(t, d, "tree/sub/b.txt") || exists(t, d, "tree") {
			t.Fatal("DeleteDirectory left content behind")
		}
		if !exists(t, d, "treehouse.txt") {
			t.Fatal("DeleteDirectory removed a sibling with the same prefix")
		}
		if err := d.DeleteDirectory(ctx, "no/such/dir"); err != nil {
			t.Fatalf("DeleteDirectory of a missing directory: %v", err)
		}
	})

	t.Run("Visibility", func(t *testing.T) {
		if opts.NoVisibility {
			t.Skip("the driver keeps no visibility")
		}
		d := newDisk(t)
		if err := d.Put(ctx, "private.txt", strings.NewReader("p"), filesystem.WithVisibility(filesystem.Private)); err != nil {
			t.Fatal(err)
		}
		if v, err := visibility(ctx, d, "private.txt"); err != nil || v != filesystem.Private {
			t.Fatalf("visibility after a private write = %q, %v", v, err)
		}
		if err := d.SetVisibility(ctx, "private.txt", filesystem.Public); err != nil {
			t.Fatal(err)
		}
		if v, err := visibility(ctx, d, "private.txt"); err != nil || v != filesystem.Public {
			t.Fatalf("visibility after SetVisibility(public) = %q, %v", v, err)
		}
		if err := d.SetVisibility(ctx, "private.txt", "secret"); err == nil {
			t.Fatal("SetVisibility accepted an unknown visibility")
		}
	})

	t.Run("PathTraversal", func(t *testing.T) {
		d := newDisk(t)
		if err := d.Put(ctx, "../escape.txt", strings.NewReader("x")); !errors.Is(err, filesystem.ErrPathTraversal) {
			t.Fatalf("Put(../escape.txt) = %v, want ErrPathTraversal", err)
		}
		if _, err := d.Get(ctx, "a/../../escape.txt"); !errors.Is(err, filesystem.ErrPathTraversal) {
			t.Fatalf("Get(a/../../escape.txt) = %v, want ErrPathTraversal", err)
		}
		put(t, d, "a/./b/../c.txt", "normalized")
		if get(t, d, "a/c.txt") != "normalized" {
			t.Fatal("paths are not normalized")
		}
	})
}

// visibility reads a file's visibility: from the driver's
// VisibilityProvider when it has one, else from Stat.
func visibility(ctx context.Context, d filesystem.Disk, path string) (filesystem.Visibility, error) {
	if p, ok := d.(filesystem.VisibilityProvider); ok {
		return p.Visibility(ctx, path)
	}
	fi, err := d.Stat(ctx, path)
	return fi.Visibility, err
}
