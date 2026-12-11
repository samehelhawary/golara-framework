package filesystem_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/filesystem"
)

func memAdapter(t *testing.T, cfg map[string]any) *filesystem.Adapter {
	t.Helper()
	a, err := filesystem.NewAdapter("mem", filesystem.NewMemory(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func localAdapter(t *testing.T, cfg map[string]any) (*filesystem.Adapter, string) {
	t.Helper()
	root := t.TempDir()
	l, err := filesystem.NewLocal(filesystem.LocalOptions{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	cfg["root"] = root
	a, err := filesystem.NewAdapter("local", l, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a, root
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestAdapterExistence(t *testing.T) {
	// Source: FilesystemAdapterTest::testExists, testMissing,
	// testDirectoryExists, testDirectoryMissing
	ctx := context.Background()
	a := memAdapter(t, nil)
	must(t, a.PutString(ctx, "dir/file.txt", "Hello World"))
	check := func(name string, got bool, err error, want bool) {
		t.Helper()
		if err != nil || got != want {
			t.Errorf("%s = %v, %v; want %v", name, got, err, want)
		}
	}
	ok, err := a.Exists(ctx, "dir/file.txt")
	check("Exists(file)", ok, err, true)
	ok, err = a.Missing(ctx, "dir/file.txt")
	check("Missing(file)", ok, err, false)
	ok, err = a.Missing(ctx, "nope.txt")
	check("Missing(nope)", ok, err, true)
	ok, err = a.FileExists(ctx, "dir")
	check("FileExists(dir)", ok, err, false)
	ok, err = a.FileMissing(ctx, "dir/file.txt")
	check("FileMissing(file)", ok, err, false)
	ok, err = a.DirectoryExists(ctx, "dir")
	check("DirectoryExists(dir)", ok, err, true)
	ok, err = a.DirectoryExists(ctx, "dir/file.txt")
	check("DirectoryExists(file)", ok, err, false)
	ok, err = a.DirectoryMissing(ctx, "other")
	check("DirectoryMissing(other)", ok, err, true)
}

func TestAdapterPath(t *testing.T) {
	// Source: FilesystemAdapterTest::testPath,
	// testPathRejectsTraversalOutsideOfTheRoot,
	// testPathRejectsTraversalOutsideOfThePrefix,
	// testPathResolvesRelativeSegmentsTheSameWayTheDriverDoes
	ctx := context.Background()
	a, root := localAdapter(t, nil)
	sep := string(os.PathSeparator)
	want := strings.TrimRight(root, `\/`) + sep + "foo/bar.txt"
	for _, p := range []string{"foo/bar.txt", "/foo/bar.txt", "foo/./bar.txt", "foo/baz/../bar.txt"} {
		if got, err := a.Path(p); err != nil || got != want {
			t.Errorf("Path(%q) = %q, %v; want %q", p, got, err, want)
		}
	}
	must(t, a.PutString(ctx, "foo/bar.txt", "Hello World"))
	if got, _ := a.GetString(ctx, "foo/baz/../bar.txt"); got != "Hello World" {
		t.Errorf("Get with relative segments = %q", got)
	}
	for _, p := range []string{"../file.txt", "foo/../../file.txt"} {
		if _, err := a.Path(p); !errors.Is(err, filesystem.ErrPathTraversal) {
			t.Errorf("Path(%q) = %v, want ErrPathTraversal", p, err)
		}
	}
	scoped, root2 := localAdapter(t, map[string]any{"prefix": "scoped"})
	if got, _ := scoped.Path("file.txt"); got != strings.TrimRight(root2, `\/`)+sep+"scoped"+sep+"file.txt" {
		t.Errorf("scoped Path = %q", got)
	}
	if _, err := scoped.Path("../file.txt"); !errors.Is(err, filesystem.ErrPathTraversal) {
		t.Errorf("scoped Path(../) = %v", err)
	}
	if got, _ := memAdapter(t, map[string]any{"prefix": "p", "directory_separator": "/"}).Path("x"); got != "p/x" {
		t.Errorf("Path without root = %q", got)
	}
}

func TestAdapterReadAndWrite(t *testing.T) {
	// Source: FilesystemAdapterTest::testGet, testGetFileNotFound,
	// testJsonReturnsDecodedJsonData, testJsonReturnsNullIfJsonDataIsInvalid,
	// testPut, testPrepend, testAppend, testDelete,
	// testDeleteReturnsTrueWhenFileNotFound, testCopy, testMove
	ctx := context.Background()
	a := memAdapter(t, nil)
	must(t, a.PutString(ctx, "file.txt", "Hello World"))
	if got, err := a.GetString(ctx, "file.txt"); err != nil || got != "Hello World" {
		t.Errorf("Get = %q, %v", got, err)
	}
	if _, err := a.Get(ctx, "missing.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Get(missing) = %v", err)
	}
	must(t, a.PutBytes(ctx, "file.json", []byte(`{"foo":"bar"}`)))
	var v map[string]string
	if err := a.JSON(ctx, "file.json", &v); err != nil || v["foo"] != "bar" {
		t.Errorf("JSON = %v, %v", v, err)
	}
	must(t, a.PutString(ctx, "bad.json", "invalid json"))
	if err := a.JSON(ctx, "bad.json", &v); err == nil {
		t.Error("JSON of invalid data succeeded")
	}
	if err := a.JSON(ctx, "missing.json", &v); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("JSON(missing) = %v", err)
	}

	must(t, a.PutString(ctx, "file.txt", "World"))
	must(t, a.Prepend(ctx, "file.txt", "Hello "))
	if got, _ := a.GetString(ctx, "file.txt"); got != "Hello \nWorld" {
		t.Errorf("Prepend = %q", got)
	}
	must(t, a.Append(ctx, "file.txt", "!", ""))
	if got, _ := a.GetString(ctx, "file.txt"); got != "Hello \nWorld!" {
		t.Errorf("Append = %q", got)
	}
	must(t, a.Append(ctx, "new.txt", "first"))
	must(t, a.Prepend(ctx, "new2.txt", "first"))
	if got, _ := a.GetString(ctx, "new.txt"); got != "first" {
		t.Errorf("Append to a new file = %q", got)
	}
	must(t, a.PutString(ctx, "empty.txt", ""))
	must(t, a.Append(ctx, "empty.txt", "x"))
	if got, _ := a.GetString(ctx, "empty.txt"); got != "\nx" {
		t.Errorf("Append to an empty file = %q", got)
	}

	must(t, a.Delete(ctx, "file.txt", "missing.txt"))
	if ok, _ := a.Exists(ctx, "file.txt"); ok {
		t.Error("Delete left the file")
	}
	must(t, a.PutString(ctx, "a.txt", "a"))
	must(t, a.Copy(ctx, "a.txt", "b.txt"))
	must(t, a.Move(ctx, "b.txt", "c.txt"))
	if got, _ := a.GetString(ctx, "c.txt"); got != "a" {
		t.Errorf("Copy and Move = %q", got)
	}
}

func TestAdapterCopyToDisk(t *testing.T) {
	// Source: FilesystemAdapterTest::testCopyToDisk, testMoveToDisk,
	// testCopyToDiskRejectsSameDiskAndPath, testCopyToDiskWithOptions,
	// testCopyToDiskAndMoveToDiskSetVisibility
	ctx := context.Background()
	src, dst := memAdapter(t, nil), memAdapter(t, nil)
	must(t, src.PutString(ctx, "file.txt", "Hello"))
	must(t, src.CopyToDisk(ctx, dst, "file.txt", "", filesystem.WithVisibility(filesystem.Private)))
	if got, _ := dst.GetString(ctx, "file.txt"); got != "Hello" {
		t.Errorf("CopyToDisk = %q", got)
	}
	if v, _ := dst.Visibility(ctx, "file.txt"); v != filesystem.Private {
		t.Errorf("CopyToDisk visibility = %q", v)
	}
	must(t, src.MoveToDisk(ctx, dst, "file.txt", "moved.txt"))
	if ok, _ := src.Exists(ctx, "file.txt"); ok {
		t.Error("MoveToDisk left the source")
	}
	if got, _ := dst.GetString(ctx, "moved.txt"); got != "Hello" {
		t.Errorf("MoveToDisk = %q", got)
	}
	if err := dst.CopyToDisk(ctx, dst, "moved.txt", ""); err == nil || !strings.Contains(err.Error(), "same disk and path") {
		t.Errorf("CopyToDisk onto itself = %v", err)
	}
	must(t, dst.CopyToDisk(ctx, dst, "moved.txt", "copy.txt"))
	if err := src.CopyToDisk(ctx, dst, "missing.txt", ""); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("CopyToDisk(missing) = %v", err)
	}
	if err := src.MoveToDisk(ctx, dst, "missing.txt", ""); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("MoveToDisk(missing) = %v", err)
	}
}

func TestAdapterMetadata(t *testing.T) {
	// Source: FilesystemAdapterTest::testGetChecksum, testMimeTypeNotDetected
	ctx := context.Background()
	a := memAdapter(t, nil)
	must(t, a.PutString(ctx, "path.txt", "contents"))
	sums := map[string]string{
		"":       "98bf7d8c15784f0a3d63204441e1e2aa",
		"md5":    "98bf7d8c15784f0a3d63204441e1e2aa",
		"sha1":   "4a756ca07e9487f482465a99e8286abc86ba4dc7",
		"crc32b": "b4fa1177",
	}
	for algo, want := range sums {
		if got, err := a.Checksum(ctx, "path.txt", algo); err != nil || got != want {
			t.Errorf("Checksum(%s) = %q, %v; want %q", algo, got, err, want)
		}
	}
	if _, err := a.Checksum(ctx, "path.txt", "rot13"); err == nil {
		t.Error("unknown algorithm accepted")
	}
	if n, err := a.Size(ctx, "path.txt"); err != nil || n != 8 {
		t.Errorf("Size = %d, %v", n, err)
	}
	if mt, err := a.MimeType(ctx, "path.txt"); err != nil || mt != "text/plain" {
		t.Errorf("MimeType = %q, %v", mt, err)
	}
	must(t, a.PutString(ctx, "unknown.zzz", "\x00\x01\x02"))
	if mt, _ := a.MimeType(ctx, "unknown.zzz"); mt != "application/octet-stream" {
		t.Errorf("MimeType(binary) = %q", mt)
	}
	must(t, a.PutString(ctx, "typed", "x", filesystem.WithMimeType("text/x-custom")))
	if mt, _ := a.MimeType(ctx, "typed"); mt != "text/x-custom" {
		t.Errorf("MimeType from the driver = %q", mt)
	}
	if _, err := a.Size(ctx, "missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Size(missing) = %v", err)
	}
	must(t, a.MakeDirectory(ctx, "dir"))
	if _, err := a.Size(ctx, "dir"); !errors.Is(err, filesystem.ErrIsDirectory) {
		t.Errorf("Size(dir) = %v", err)
	}
	if _, err := a.MimeType(ctx, "dir"); !errors.Is(err, filesystem.ErrIsDirectory) {
		t.Errorf("MimeType(dir) = %v", err)
	}
	if mod, err := a.LastModified(ctx, "path.txt"); err != nil || mod.IsZero() {
		t.Errorf("LastModified = %v, %v", mod, err)
	}
	if v, err := a.Visibility(ctx, "path.txt"); err != nil || v != filesystem.Public {
		t.Errorf("Visibility = %q, %v", v, err)
	}
	if _, err := a.Visibility(ctx, "missing"); err == nil {
		t.Error("Visibility(missing) succeeded")
	}
	// Checksum through a local driver (the Checksummer interface).
	l, _ := localAdapter(t, nil)
	must(t, l.PutString(ctx, "path.txt", "contents"))
	if got, _ := l.Checksum(ctx, "path.txt", "sha256"); got != "d1b2a59fbea7e20077af9f91b27e95e865061b270be03ff539ab3b73587882e8" {
		t.Errorf("local Checksum(sha256) = %q", got)
	}
}

func TestAdapterListing(t *testing.T) {
	// Source: FilesystemAdapterTest::testGetAllFiles
	ctx := context.Background()
	a := memAdapter(t, nil)
	for _, p := range []string{"body.txt", "existing.txt", "file.txt", "dir/file.txt", "dir/sub/deep.txt"} {
		must(t, a.PutString(ctx, p, "x"))
	}
	files, err := a.AllFiles(ctx, "")
	if err != nil || strings.Join(files, ",") != "body.txt,dir/file.txt,dir/sub/deep.txt,existing.txt,file.txt" {
		t.Errorf("AllFiles = %v, %v", files, err)
	}
	files, _ = a.Files(ctx, "")
	if strings.Join(files, ",") != "body.txt,existing.txt,file.txt" {
		t.Errorf("Files = %v", files)
	}
	dirs, _ := a.Directories(ctx, "")
	if strings.Join(dirs, ",") != "dir" {
		t.Errorf("Directories = %v", dirs)
	}
	dirs, _ = a.AllDirectories(ctx, "")
	if strings.Join(dirs, ",") != "dir,dir/sub" {
		t.Errorf("AllDirectories = %v", dirs)
	}
	files, err = a.Files(ctx, "missing")
	if err != nil || len(files) != 0 || files == nil {
		t.Errorf("Files(missing) = %#v, %v", files, err)
	}
}

func TestAdapterURLs(t *testing.T) {
	// Source: FilesystemAdapter::url, getLocalUrl, getFtpUrl, and
	// FilesystemAdapterTest::testPrefixesUrls
	l, _ := localAdapter(t, nil)
	if u, err := l.URL("file.txt"); err != nil || u != "/storage/file.txt" {
		t.Errorf("local URL = %q, %v", u, err)
	}
	if u, _ := l.URL("public/file.txt"); u != "/storage/file.txt" {
		t.Errorf("local URL of a public/ path = %q", u)
	}
	pub, _ := localAdapter(t, map[string]any{"url": "https://example.com/storage/", "prefix": "images"})
	if u, _ := pub.URL("/a.png"); u != "https://example.com/storage/images/a.png" {
		t.Errorf("url key with prefix = %q", u)
	}
	if _, err := memAdapter(t, nil).URL("x"); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("memory URL = %v", err)
	}
	withURL := memAdapter(t, map[string]any{"url": "https://cdn.test"})
	if u, _ := withURL.URL("x.txt"); u != "https://cdn.test/x.txt" {
		t.Errorf("url key = %q", u)
	}
	drv, _ := filesystem.NewAdapter("d", urlDisk{filesystem.NewMemory()}, map[string]any{"prefix": "pre"})
	if u, _ := drv.URL("x.txt"); u != "driver://pre/x.txt" {
		t.Errorf("driver URL = %q", u)
	}
}

// urlDisk is a driver with its own URLs (as S3's).
type urlDisk struct{ *filesystem.Memory }

func (urlDisk) URL(p string) (string, error) { return "driver://" + p, nil }

func (urlDisk) TemporaryURL(_ context.Context, p string, expires time.Time, opts ...filesystem.URLOption) (string, error) {
	o := filesystem.ApplyURLOptions(opts)
	return "temp://" + p + "?e=" + expires.UTC().Format("2006") + "&ct=" + strOf(o.Params["ct"]), nil
}

func (urlDisk) TemporaryUploadURL(_ context.Context, p string, _ time.Time, _ ...filesystem.URLOption) (filesystem.UploadURL, error) {
	return filesystem.UploadURL{URL: "upload://" + p, Headers: map[string]string{"x-amz-acl": "private"}}, nil
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

func TestAdapterTemporaryURLs(t *testing.T) {
	// Source: FilesystemAdapterTest::testTemporaryUrlWithCustomCallback,
	// testProvidesTemporaryUrls, testProvidesTemporaryUrlsWithCustomCallback,
	// testProvidesTemporaryUrlsForAdapterWithoutTemporaryUrlSupport,
	// testTemporaryUploadUrlWithCustomCallback, testProvidesTemporaryUploadUrls*,
	// testUsesRightSeperatorForS3AdapterWithoutDoublePrefixing
	ctx := context.Background()
	exp := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	m := memAdapter(t, nil)
	if m.ProvidesTemporaryURLs() || m.ProvidesTemporaryUploadURLs() {
		t.Error("memory disk provides temporary URLs")
	}
	if _, err := m.TemporaryURL(ctx, "x", exp); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("TemporaryURL unsupported = %v", err)
	}
	if _, err := m.TemporaryUploadURL(ctx, "x", exp); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("TemporaryUploadURL unsupported = %v", err)
	}
	m.BuildTemporaryURLsUsing(func(_ context.Context, p string, e time.Time, o filesystem.URLOptions) (string, error) {
		return "custom/" + p + "?" + e.Format("2006") + strOf(o.Params["v"]), nil
	})
	m.BuildTemporaryUploadURLsUsing(func(_ context.Context, p string, _ time.Time, _ filesystem.URLOptions) (filesystem.UploadURL, error) {
		return filesystem.UploadURL{URL: "up/" + p}, nil
	})
	if !m.ProvidesTemporaryURLs() || !m.ProvidesTemporaryUploadURLs() {
		t.Error("callbacks not detected")
	}
	if u, _ := m.TemporaryURL(ctx, "a.txt", exp, filesystem.WithURLParam("v", "!")); u != "custom/a.txt?2030!" {
		t.Errorf("callback TemporaryURL = %q", u)
	}
	if u, _ := m.TemporaryUploadURL(ctx, "a.txt", exp); u.URL != "up/a.txt" {
		t.Errorf("callback TemporaryUploadURL = %+v", u)
	}

	drv, _ := filesystem.NewAdapter("s3", urlDisk{filesystem.NewMemory()}, map[string]any{"prefix": "root"})
	if !drv.ProvidesTemporaryURLs() || !drv.ProvidesTemporaryUploadURLs() {
		t.Error("driver temporary URLs not detected")
	}
	if u, _ := drv.TemporaryURL(ctx, "a.txt", exp, filesystem.WithURLParam("ct", "text/plain")); u != "temp://root/a.txt?e=2030&ct=text/plain" {
		t.Errorf("driver TemporaryURL = %q", u)
	}
	if u, _ := drv.TemporaryUploadURL(ctx, "a.txt", exp); u.URL != "upload://root/a.txt" || u.Headers["x-amz-acl"] != "private" {
		t.Errorf("driver TemporaryUploadURL = %+v", u)
	}

	l, _ := localAdapter(t, nil)
	if l.ProvidesTemporaryURLs() {
		t.Error("local disk without serve provides temporary URLs")
	}
	if _, err := l.TemporaryURL(ctx, "a", exp); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("local TemporaryURL = %v", err)
	}
	if _, err := l.TemporaryUploadURL(ctx, "a", exp); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("local TemporaryUploadURL = %v", err)
	}
	l.BuildTemporaryURLsUsing(func(context.Context, string, time.Time, filesystem.URLOptions) (string, error) { return "cb", nil })
	l.BuildTemporaryUploadURLsUsing(func(context.Context, string, time.Time, filesystem.URLOptions) (filesystem.UploadURL, error) {
		return filesystem.UploadURL{URL: "cbu"}, nil
	})
	if u, _ := l.TemporaryURL(ctx, "a", exp); u != "cb" {
		t.Errorf("local callback = %q", u)
	}
	if u, _ := l.TemporaryUploadURL(ctx, "a", exp); u.URL != "cbu" {
		t.Errorf("local upload callback = %q", u.URL)
	}
}

func TestAdapterAssertions(t *testing.T) {
	// Source: FilesystemAdapterTest::testAssertEmpty,
	// testAssertEmptyFailsWhenDiskContainsFiles and the assert* methods.
	ctx := context.Background()
	a := memAdapter(t, nil)
	a.AssertEmpty(t)
	must(t, a.PutString(ctx, "dir/a.txt", "content"))
	must(t, a.PutString(ctx, "dir/sub/b.txt", "b"))
	a.AssertExists(t, "dir/a.txt", "content").AssertExists(t, "dir").AssertMissing(t, "nope", "dir/nope").
		AssertCount(t, "dir", 1).AssertCount(t, "dir", 2, true).AssertDirectoryEmpty(t, "other")

	rec := &recorder{}
	a.AssertEmpty(rec)
	a.AssertExists(rec, "nope")
	a.AssertExists(rec, "dir/a.txt", "other")
	a.AssertMissing(rec, "dir/a.txt")
	a.AssertCount(rec, "dir", 5)
	a.AssertDirectoryEmpty(rec, "dir")
	want := []string{
		"Disk is not empty.",
		"Unable to find a file or directory at path [nope].",
		"File or directory [dir/a.txt] was found, but content [content] does not match [other].",
		"Found unexpected file or directory at path [dir/a.txt].",
		"Expected [5] files at [dir], but found [1].",
		"Directory [dir] is not empty.",
	}
	if strings.Join(rec.msgs, "\n") != strings.Join(want, "\n") {
		t.Errorf("assertion messages:\n%s", strings.Join(rec.msgs, "\n"))
	}
}

type recorder struct{ msgs []string }

func (*recorder) Helper() {}
func (r *recorder) Errorf(format string, args ...any) {
	r.msgs = append(r.msgs, strings.TrimSpace(sprintf(format, args...)))
}

func TestReadOnlyAndPrefixKeys(t *testing.T) {
	// Source: FilesystemManagerTest::testCanBuildReadOnlyDisks (the
	// "read-only" and "prefix" keys of createFlysystem)
	ctx := context.Background()
	mem := filesystem.NewMemory()
	must(t, mem.Put(ctx, "pre/a.txt", strings.NewReader("a")))
	a, err := filesystem.NewAdapter("ro", mem, map[string]any{"read-only": true, "prefix": "pre"})
	must(t, err)
	if got, _ := a.GetString(ctx, "a.txt"); got != "a" {
		t.Errorf("read-only Get = %q", got)
	}
	for name, err := range map[string]error{
		"Put":             a.PutString(ctx, "b.txt", "b"),
		"Delete":          a.Delete(ctx, "a.txt"),
		"Copy":            a.Copy(ctx, "a.txt", "b.txt"),
		"Move":            a.Move(ctx, "a.txt", "b.txt"),
		"MakeDirectory":   a.MakeDirectory(ctx, "d"),
		"DeleteDirectory": a.DeleteDirectory(ctx, "d"),
		"SetVisibility":   a.SetVisibility(ctx, "a.txt", filesystem.Private),
	} {
		if !errors.Is(err, filesystem.ErrReadOnly) {
			t.Errorf("%s = %v, want ErrReadOnly", name, err)
		}
	}
	if ro, ok := a.Disk.(*filesystem.Prefixed); !ok || ro.Prefix() != "pre" {
		t.Errorf("decorators = %T", a.Disk)
	} else if _, ok := ro.Unwrap().(filesystem.ReadOnly); !ok {
		t.Errorf("inner decorator = %T", ro.Unwrap())
	}
	if a.Driver() != filesystem.Disk(mem) || a.Name() != "ro" || a.Config()["prefix"] != "pre" {
		t.Error("Driver/Name/Config")
	}
	if _, err := filesystem.NewAdapter("bad", mem, map[string]any{"prefix": "../x"}); !errors.Is(err, filesystem.ErrPathTraversal) {
		t.Errorf("bad prefix = %v", err)
	}
	var fis []string
	for fi, err := range a.List(ctx, "", true) {
		must(t, err)
		fis = append(fis, fi.Path)
	}
	if strings.Join(fis, ",") != "a.txt" {
		t.Errorf("prefixed listing = %v", fis)
	}
	if fi, _ := a.Stat(ctx, ""); !fi.IsDir || fi.Path != "" {
		t.Errorf("prefixed Stat(root) = %+v", fi)
	}
	if _, err := a.Get(ctx, "../x"); !errors.Is(err, filesystem.ErrPathTraversal) {
		t.Errorf("prefixed traversal = %v", err)
	}
	ro := filesystem.NewReadOnly(mem)
	if ro.Unwrap() != filesystem.Disk(mem) {
		t.Error("ReadOnly.Unwrap")
	}
}

func TestPutFile(t *testing.T) {
	// Source: FilesystemAdapterTest::testPutFile, testPutFileAs,
	// testPutFileWithoutPath, testPutFileAsWithoutPath
	ctx := context.Background()
	a := memAdapter(t, nil)
	src := filepath.Join(t.TempDir(), "photo.txt")
	must(t, os.WriteFile(src, []byte("uploaded file content"), 0o600))
	f := fakeFile{path: src, hash: "hashname.txt"}

	p, err := a.PutFile(ctx, "photos", f)
	if err != nil || p != "photos/hashname.txt" {
		t.Fatalf("PutFile = %q, %v", p, err)
	}
	a.AssertExists(t, "photos/hashname.txt", "uploaded file content")
	if p, _ := a.PutFileAs(ctx, "", f, "taken.txt"); p != "taken.txt" {
		t.Errorf("PutFileAs without a path = %q", p)
	}
	if p, _ := a.PutFileAs(ctx, "/a/b", f, "c.txt", filesystem.WithVisibility(filesystem.Private)); p != "a/b/c.txt" {
		t.Errorf("PutFileAs = %q", p)
	}
	if v, _ := a.Visibility(ctx, "a/b/c.txt"); v != filesystem.Private {
		t.Errorf("PutFileAs visibility = %q", v)
	}
	if _, err := a.PutFile(ctx, "x", fakeFile{path: filepath.Join(t.TempDir(), "missing")}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("PutFile of a missing file = %v", err)
	}
	if _, err := a.PutFileAs(ctx, "..", f, "x"); !errors.Is(err, filesystem.ErrPathTraversal) {
		t.Errorf("PutFileAs traversal = %v", err)
	}
}

func sprintf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

// fakeFile is a filesystem.File over a local path with a fixed hash name.
type fakeFile struct{ path, hash string }

func (f fakeFile) Open() (multipart.File, error) { return os.Open(f.path) }
func (f fakeFile) HashName() string              { return f.hash }
