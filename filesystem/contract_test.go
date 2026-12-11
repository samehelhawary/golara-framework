package filesystem_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/filesystem/disktest"
)

func newLocal(t *testing.T) *filesystem.Local {
	t.Helper()
	l, err := filesystem.NewLocal(filesystem.LocalOptions{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Windows keeps no Unix modes, so a local disk cannot report visibility.
var localOpts = disktest.Options{NoVisibility: runtime.GOOS == "windows"}

func TestLocalContract(t *testing.T) {
	disktest.Run(t, func(t *testing.T) filesystem.Disk { return newLocal(t) }, localOpts)
}

func TestMemoryContract(t *testing.T) {
	disktest.Run(t, func(*testing.T) filesystem.Disk { return filesystem.NewMemory() }, disktest.Options{})
}

func TestPrefixedContract(t *testing.T) {
	disktest.Run(t, func(t *testing.T) filesystem.Disk {
		p, err := filesystem.NewPrefixed(newLocal(t), "scoped/inner")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}, localOpts)
}

func TestReadThroughContract(t *testing.T) {
	disktest.Run(t, func(*testing.T) filesystem.Disk {
		return filesystem.NewReadThrough(filesystem.NewMemory(), filesystem.NewMemory(), filesystem.ReadThroughOptions{})
	}, disktest.Options{})
}

func TestAdapterContract(t *testing.T) {
	disktest.Run(t, func(t *testing.T) filesystem.Disk {
		a, err := filesystem.NewAdapter("t", newLocal(t), map[string]any{"prefix": "p"})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}, localOpts)
}

func TestLocalVisibilityModes(t *testing.T) {
	// Source: Flysystem PortableVisibilityConverter and
	// FilesystemManager::createLocalDriver (permissions, visibility and
	// directory_visibility keys).
	if runtime.GOOS == "windows" {
		t.Skip("Unix modes")
	}
	ctx := context.Background()
	root := t.TempDir()
	l, err := filesystem.NewLocal(filesystem.LocalOptions{Root: root, Visibility: filesystem.Public})
	if err != nil {
		t.Fatal(err)
	}
	mode := func(p string) os.FileMode {
		fi, err := os.Stat(filepath.Join(root, p))
		if err != nil {
			t.Fatal(err)
		}
		return fi.Mode().Perm()
	}
	if err := l.Put(ctx, "dir/a.txt", strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}
	if mode("dir/a.txt") != 0o644 || mode("dir") != 0o755 {
		t.Errorf("public disk modes = %o %o", mode("dir/a.txt"), mode("dir"))
	}
	if err := l.Put(ctx, "dir/b.txt", strings.NewReader("b"), filesystem.WithVisibility(filesystem.Private)); err != nil {
		t.Fatal(err)
	}
	if mode("dir/b.txt") != 0o600 {
		t.Errorf("private file mode = %o", mode("dir/b.txt"))
	}
	if err := l.Copy(ctx, "dir/b.txt", "dir/c.txt"); err != nil {
		t.Fatal(err)
	}
	if mode("dir/c.txt") != 0o600 {
		t.Errorf("copy kept mode %o, want 0600 (retain_visibility)", mode("dir/c.txt"))
	}
	if err := l.SetVisibility(ctx, "dir", filesystem.Private); err != nil || mode("dir") != 0o700 {
		t.Errorf("directory SetVisibility: %v %o", err, mode("dir"))
	}

	private, err := filesystem.NewLocal(filesystem.LocalOptions{Root: filepath.Join(t.TempDir(), "p"),
		Permissions: filesystem.Permissions{FilePublic: 0o640, FilePrivate: 0o604, DirPublic: 0o750, DirPrivate: 0o701}})
	if err != nil {
		t.Fatal(err)
	}
	if err := private.MakeDirectory(ctx, "x"); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(filepath.Join(private.Root(), "x"))
	if fi.Mode().Perm() != 0o701 {
		t.Errorf("custom private directory mode = %o", fi.Mode().Perm())
	}
}

func TestLocalLazyRootAndRootOperations(t *testing.T) {
	// Source: FilesystemManagerTest::testCanBuildLocalDisksThatLazilyCreateTheirRootDirectory
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "lazy")
	l, err := filesystem.NewLocal(filesystem.LocalOptions{Root: root, LazyRootCreation: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("root created eagerly")
	}
	if ok, err := l.Exists(ctx, "a.txt"); ok || err != nil {
		t.Fatalf("Exists before the root = %v %v", ok, err)
	}
	if err := l.Put(ctx, "a.txt", strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal("root not created on write")
	}
	if err := l.Put(ctx, "", strings.NewReader("x")); !errors.Is(err, filesystem.ErrIsDirectory) {
		t.Errorf("Put(root) = %v", err)
	}
	if _, err := l.Get(ctx, ""); !errors.Is(err, filesystem.ErrIsDirectory) {
		t.Errorf("Get(root) = %v", err)
	}
	if _, err := l.ReadStream(ctx, ""); !errors.Is(err, filesystem.ErrIsDirectory) {
		t.Errorf("ReadStream(root) = %v", err)
	}
	if err := l.MakeDirectory(ctx, "d"); err != nil {
		t.Fatal(err)
	}
	if err := l.Delete(ctx, "d"); !errors.Is(err, filesystem.ErrIsDirectory) {
		t.Errorf("Delete(dir) = %v", err)
	}
	if err := l.Copy(ctx, "d", "e"); !errors.Is(err, filesystem.ErrIsDirectory) {
		t.Errorf("Copy(dir) = %v", err)
	}
	if err := l.Move(ctx, "d", "e"); !errors.Is(err, filesystem.ErrIsDirectory) {
		t.Errorf("Move(dir) = %v", err)
	}
	if err := l.Move(ctx, "a.txt", "a.txt"); err != nil {
		t.Errorf("Move onto itself = %v", err)
	}
	// The root is emptied, not removed.
	if err := l.DeleteDirectory(ctx, ""); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(root)
	if _, err := os.Stat(root); err != nil || len(entries) != 0 {
		t.Fatalf("DeleteDirectory(root): %v, %d entries", err, len(entries))
	}
	if abs, err := l.AbsolutePath("x/y.txt"); err != nil || abs != filepath.Join(root, "x", "y.txt") {
		t.Errorf("AbsolutePath = %q %v", abs, err)
	}
	if _, err := l.AbsolutePath("../x"); !errors.Is(err, filesystem.ErrPathTraversal) {
		t.Errorf("AbsolutePath(../x) = %v", err)
	}
	if _, err := filesystem.NewLocal(filesystem.LocalOptions{}); err == nil {
		t.Error("NewLocal without a root succeeded")
	}
	if err := l.SetVisibility(ctx, "missing", filesystem.Public); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("SetVisibility(missing) = %v", err)
	}
	if err := l.SetVisibility(ctx, "missing", "secret"); err == nil {
		t.Error("SetVisibility accepted an unknown visibility")
	}
}

func TestLocalSymlinks(t *testing.T) {
	// Source: FilesystemManager::createLocalDriver (links: skip, else
	// Flysystem's DISALLOW_LINKS) and os.Root's sandbox.
	ctx := context.Background()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "plain.txt"), []byte("p"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, _ := filesystem.NewLocal(filesystem.LocalOptions{Root: root})
	if _, err := l.Get(ctx, "escape/secret.txt"); err == nil {
		t.Fatal("read through a link out of the root")
	}
	var sawErr bool
	for _, err := range l.List(ctx, "", false) {
		if errors.Is(err, filesystem.ErrSymbolicLink) {
			sawErr = true
		}
	}
	if !sawErr {
		t.Error("listing did not report the link")
	}
	skip, _ := filesystem.NewLocal(filesystem.LocalOptions{Root: root, SkipLinks: true})
	var names []string
	for fi, err := range skip.List(ctx, "", false) {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, fi.Path)
	}
	if len(names) != 1 || names[0] != "plain.txt" {
		t.Errorf("skip links listing = %v", names)
	}
}

func TestLocalListSkipsTemporaryFiles(t *testing.T) {
	ctx := context.Background()
	l := newLocal(t)
	if err := os.WriteFile(filepath.Join(l.Root(), ".a.txt.tmp-abcdef"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := l.Put(ctx, ".env", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	var names []string
	for fi, err := range l.List(ctx, "", true) {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, fi.Path)
	}
	if len(names) != 1 || names[0] != ".env" {
		t.Errorf("listing = %v", names)
	}
}

func TestReadStreamIsSeekable(t *testing.T) {
	ctx := context.Background()
	for name, d := range map[string]filesystem.Disk{"local": newLocal(t), "memory": filesystem.NewMemory()} {
		if err := d.Put(ctx, "a.txt", strings.NewReader("hello")); err != nil {
			t.Fatal(err)
		}
		rc, err := d.ReadStream(ctx, "a.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := rc.(io.ReadSeeker); !ok {
			t.Errorf("%s: ReadStream is not an io.ReadSeeker", name)
		}
		_ = rc.Close()
	}
}
