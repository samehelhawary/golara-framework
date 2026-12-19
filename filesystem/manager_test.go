package filesystem_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/filesystem"
)

func TestManagerDisks(t *testing.T) {
	// Source: FilesystemManagerTest::testExceptionThrownOnUnsupportedDriver,
	// testCanBuildOnDemandDisk, testCanSetDisk*, testCanForgetDisk*,
	// testCanPurgeDisk*, testCanBuildLocalDisksThatEagerlyCreateTheirRootDirectory
	root := t.TempDir()
	m := filesystem.NewManager(filesystem.Config{Disks: map[string]map[string]any{
		"local":    {"driver": "local", "root": filepath.Join(root, "local")},
		"lazy":     {"driver": "local", "root": filepath.Join(root, "lazy"), "lazy_root_creation": true},
		"mem":      {"driver": "memory", "visibility": "private"},
		"unknown":  {"driver": "unknown"},
		"nodriver": {"root": root},
		"badvis":   {"driver": "local", "root": root, "visibility": "secret"},
		"baddir":   {"driver": "local", "root": root, "directory_visibility": "secret"},
		"badmem":   {"driver": "memory", "visibility": "secret"},
	}})
	if m.DefaultDisk() != "local" {
		t.Errorf("DefaultDisk = %q", m.DefaultDisk())
	}
	d, err := m.Disk()
	must(t, err)
	if d.Name() != "local" {
		t.Errorf("default disk = %q", d.Name())
	}
	if _, err := os.Stat(filepath.Join(root, "local")); err != nil {
		t.Error("eager root not created")
	}
	if d2, _ := m.Disk("local"); d2 != d {
		t.Error("disks are not kept")
	}
	if _, err := m.Disk("lazy"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "lazy")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("lazy root created eagerly")
	}
	if _, err := m.Disk("unknown"); err == nil || err.Error() != "filesystem: driver [unknown] is not supported" {
		t.Errorf("unknown driver = %v", err)
	}
	if _, err := m.Disk("nodriver"); err == nil || !strings.Contains(err.Error(), "does not have a configured driver") {
		t.Errorf("no driver = %v", err)
	}
	for _, n := range []string{"badvis", "baddir", "badmem"} {
		if _, err := m.Disk(n); err == nil {
			t.Errorf("%s: bad visibility accepted", n)
		}
	}
	if _, err := m.Disk("missing"); err == nil {
		t.Error("an unconfigured disk resolved")
	}
	mem := m.MustDisk("mem")
	must(t, mem.PutString(context.Background(), "a", "a"))
	if v, _ := mem.Visibility(context.Background(), "a"); v != filesystem.Private {
		t.Errorf("memory disk visibility = %q", v)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("MustDisk did not panic")
			}
		}()
		m.MustDisk("unknown")
	}()

	od, err := m.BuildPath(filepath.Join(root, "ondemand"))
	must(t, err)
	if od.Name() != "ondemand" {
		t.Errorf("Build name = %q", od.Name())
	}
	set, err := m.Set("custom", filesystem.NewMemory())
	must(t, err)
	if got, _ := m.Disk("custom"); got != set {
		t.Error("Set disk not returned")
	}
	if again, _ := m.Set("custom2", set); again != set {
		t.Error("Set of an *Adapter wrapped it again")
	}
	m.Forget("custom")
	if _, err := m.Disk("custom"); err == nil {
		t.Error("forgotten disk still resolves")
	}
	m.Purge()
	if d3, _ := m.Disk(); d3 == d {
		t.Error("Purge kept the default disk")
	}
	m.Purge("mem")
}

func TestManagerConcurrentDisk(t *testing.T) {
	m := filesystem.NewManager(filesystem.Config{Disks: map[string]map[string]any{"mem": {"driver": "memory"}}})
	var wg sync.WaitGroup
	got := make([]*filesystem.Adapter, 8)
	for i := range got {
		wg.Go(func() { got[i], _ = m.Disk("mem") })
	}
	wg.Wait()
	for _, d := range got {
		if d != got[0] {
			t.Fatal("concurrent Disk calls built different disks")
		}
	}
}

func TestManagerExtend(t *testing.T) {
	// Source: FilesystemManagerTest::testCustomDriverClosureBoundObjectIsFilesystemManager,
	// testInvokableObjectDriverClosure
	m := filesystem.NewManager(filesystem.Config{Default: "a", Disks: map[string]map[string]any{
		"a":       {"driver": "custom", "prefix": "p"},
		"adapter": {"driver": "adapter"},
		"broken":  {"driver": "broken"},
	}})
	var gotManager *filesystem.Manager
	m.Extend("custom", func(mm *filesystem.Manager, name string, cfg map[string]any) (filesystem.Disk, error) {
		gotManager = mm
		return filesystem.NewMemory(), nil
	})
	own, _ := filesystem.NewAdapter("own", filesystem.NewMemory(), nil)
	m.Extend("adapter", func(*filesystem.Manager, string, map[string]any) (filesystem.Disk, error) { return own, nil })
	m.Extend("broken", func(*filesystem.Manager, string, map[string]any) (filesystem.Disk, error) {
		return nil, errors.New("boom")
	})
	d, err := m.Disk()
	must(t, err)
	if gotManager != m {
		t.Error("factory did not receive the manager")
	}
	if _, ok := d.Disk.(*filesystem.Prefixed); !ok {
		t.Errorf("custom disk not decorated with its prefix: %T", d.Disk)
	}
	if a, _ := m.Disk("adapter"); a != own {
		t.Error("an *Adapter from a factory was wrapped")
	}
	if _, err := m.Disk("broken"); err == nil || err.Error() != "boom" {
		t.Errorf("factory error = %v", err)
	}
}

func TestManagerScopedDisks(t *testing.T) {
	// Source: FilesystemManagerTest::testCanBuildScopedDisks,
	// testCanBuildScopedDiskFromScopedDisk, testCanBuildScopedDisksWithVisibility,
	// testCanBuildInlineScopedDisks
	ctx := context.Background()
	root := t.TempDir()
	m := filesystem.NewManager(filesystem.Config{Disks: map[string]map[string]any{
		"local":            {"driver": "local", "root": root},
		"scoped-from-root": {"driver": "scoped", "disk": "local", "prefix": "scoped-from-root-prefix", "visibility": "public"},
		"noprefix":         {"driver": "scoped", "disk": "local"},
		"nodisk":           {"driver": "scoped", "prefix": "x"},
	}})
	rootDisk := m.MustDisk("local")
	nested, err := m.Build(map[string]any{"driver": "scoped", "disk": "scoped-from-root", "prefix": "nested-scoped-prefix"})
	must(t, err)
	must(t, nested.PutString(ctx, "dirname/filename.txt", "nested content"))
	if got, _ := rootDisk.GetString(ctx, "scoped-from-root-prefix/nested-scoped-prefix/dirname/filename.txt"); got != "nested content" {
		t.Errorf("nested scoped write = %q", got)
	}
	scoped := m.MustDisk("scoped-from-root")
	must(t, scoped.PutString(ctx, "dirname/filename.txt", "file content"))
	if got, _ := rootDisk.GetString(ctx, "scoped-from-root-prefix/dirname/filename.txt"); got != "file content" {
		t.Errorf("scoped write = %q", got)
	}
	if scoped.Config()["visibility"] != "public" {
		t.Errorf("scoped visibility key = %v", scoped.Config()["visibility"])
	}

	inline, err := m.Build(map[string]any{"driver": "scoped", "disk": map[string]any{"driver": "local", "root": filepath.Join(root, "to-be-scoped")}, "prefix": "path-prefix"})
	must(t, err)
	must(t, inline.PutString(ctx, "dirname/filename.txt", "file content"))
	if b, err := os.ReadFile(filepath.Join(root, "to-be-scoped", "path-prefix", "dirname", "filename.txt")); err != nil || string(b) != "file content" {
		t.Errorf("inline scoped = %q, %v", b, err)
	}

	twice, err := m.Build(map[string]any{"driver": "scoped", "disk": map[string]any{"driver": "local", "root": root, "prefix": "outer", "directory_separator": "/"}, "prefix": "/inner"})
	must(t, err)
	must(t, twice.PutString(ctx, "f.txt", "x"))
	if got, _ := rootDisk.GetString(ctx, "outer/inner/f.txt"); got != "x" {
		t.Errorf("scoped prefix appended to the parent's = %q", got)
	}
	if _, err := m.Disk("noprefix"); err == nil || !strings.Contains(err.Error(), `missing "prefix"`) {
		t.Errorf("no prefix = %v", err)
	}
	if _, err := m.Disk("nodisk"); err == nil || !strings.Contains(err.Error(), `missing "disk"`) {
		t.Errorf("no disk = %v", err)
	}
}

func readThroughManager(t *testing.T, override map[string]any) *filesystem.Manager {
	t.Helper()
	root := t.TempDir()
	rt := map[string]any{"driver": "read-through", "primary": "primary", "fallback": "fallback"}
	for k, v := range override {
		rt[k] = v
	}
	return filesystem.NewManager(filesystem.Config{Disks: map[string]map[string]any{
		"primary":      {"driver": "local", "root": filepath.Join(root, "primary")},
		"fallback":     {"driver": "local", "root": filepath.Join(root, "fallback")},
		"read-through": rt,
	}})
}

func TestReadThroughDisks(t *testing.T) {
	// Source: FilesystemManagerTest::testCanBuildReadThroughDisks
	ctx := context.Background()
	m := readThroughManager(t, nil)
	primary, fallback, rt := m.MustDisk("primary"), m.MustDisk("fallback"), m.MustDisk("read-through")
	must(t, fallback.PutString(ctx, "fallback.txt", "fallback contents"))
	must(t, fallback.PutString(ctx, "hidden-from-listing.txt", "contents"))
	must(t, primary.PutString(ctx, "primary.txt", "primary contents"))
	must(t, primary.PutString(ctx, "preferred.txt", "primary version"))
	must(t, fallback.PutString(ctx, "preferred.txt", "fallback version"))

	if ok, _ := rt.Exists(ctx, "fallback.txt"); !ok {
		t.Error("Exists(fallback.txt) = false")
	}
	if n, _ := rt.Size(ctx, "fallback.txt"); n != int64(len("fallback contents")) {
		t.Errorf("Size = %d", n)
	}
	if ok, _ := primary.Missing(ctx, "fallback.txt"); !ok {
		t.Error("Size promoted the file")
	}
	if files, _ := rt.Files(ctx, ""); strings.Join(files, ",") != "preferred.txt,primary.txt" {
		t.Errorf("Files = %v", files)
	}
	if got, _ := rt.GetString(ctx, "fallback.txt"); got != "fallback contents" {
		t.Errorf("Get = %q", got)
	}
	if got, _ := primary.GetString(ctx, "fallback.txt"); got != "fallback contents" {
		t.Errorf("not promoted: %q", got)
	}
	if got, _ := rt.GetString(ctx, "preferred.txt"); got != "primary version" {
		t.Errorf("primary not preferred: %q", got)
	}
	must(t, rt.PutString(ctx, "written.txt", "written contents"))
	if ok, _ := fallback.Missing(ctx, "written.txt"); !ok {
		t.Error("write went to the fallback")
	}
	if _, err := rt.Get(ctx, "nowhere.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Get(missing) = %v", err)
	}
	if ok, _ := rt.Exists(ctx, "nowhere.txt"); ok {
		t.Error("Exists(missing)")
	}
	must(t, rt.MakeDirectory(ctx, "made"))
	if ok, _ := primary.DirectoryExists(ctx, "made"); !ok {
		t.Error("MakeDirectory not on the primary")
	}
}

func TestReadThroughStreamsAndCopies(t *testing.T) {
	// Source: FilesystemManagerTest::testReadThroughDisksPromoteStreams,
	// testReadThroughDisksDoNotCopyWhenDisabled,
	// testReadThroughDisksDeleteFilesFromBothDisks,
	// testReadThroughDisksDeleteDirectoriesFromBothDisks,
	// testReadThroughDisksDoNotResurrectMovedFiles,
	// testReadThroughDisksMoveFilesThatOnlyExistOnTheFallbackDisk,
	// testReadThroughDisksCopyFilesThatOnlyExistOnTheFallbackDisk,
	// testReadThroughDisksFailToMoveOrCopyMissingFiles
	ctx := context.Background()
	m := readThroughManager(t, nil)
	primary, fallback, rt := m.MustDisk("primary"), m.MustDisk("fallback"), m.MustDisk("read-through")
	must(t, fallback.PutString(ctx, "stream.txt", "streamed"))
	rc, err := rt.ReadStream(ctx, "stream.txt")
	must(t, err)
	b, _ := io.ReadAll(rc)
	must(t, rc.Close())
	if string(b) != "streamed" {
		t.Errorf("ReadStream = %q", b)
	}
	if got, _ := primary.GetString(ctx, "stream.txt"); got != "streamed" {
		t.Errorf("stream not promoted: %q", got)
	}
	rc, err = rt.ReadStream(ctx, "stream.txt") // now from the primary
	must(t, err)
	_ = rc.Close()

	must(t, fallback.PutString(ctx, "both.txt", "x"))
	_, _ = rt.Get(ctx, "both.txt")
	must(t, rt.Delete(ctx, "both.txt"))
	if ok, _ := fallback.Exists(ctx, "both.txt"); ok {
		t.Error("Delete left the fallback copy")
	}
	must(t, fallback.PutString(ctx, "dir/a.txt", "x"))
	must(t, primary.PutString(ctx, "dir/b.txt", "x"))
	must(t, rt.DeleteDirectory(ctx, "dir"))
	if ok, _ := fallback.Exists(ctx, "dir"); ok {
		t.Error("DeleteDirectory left the fallback directory")
	}

	must(t, fallback.PutString(ctx, "source.txt", "contents"))
	_, _ = rt.Get(ctx, "source.txt")
	must(t, rt.Move(ctx, "source.txt", "destination.txt"))
	for _, d := range []*filesystem.Adapter{primary, fallback, rt} {
		if ok, _ := d.Exists(ctx, "source.txt"); ok {
			t.Errorf("%s: moved file resurrected", d.Name())
		}
	}
	must(t, fallback.PutString(ctx, "only.txt", "contents"))
	must(t, rt.Move(ctx, "only.txt", "moved.txt"))
	if got, _ := primary.GetString(ctx, "moved.txt"); got != "contents" {
		t.Errorf("Move from the fallback = %q", got)
	}
	must(t, fallback.PutString(ctx, "copy.txt", "c"))
	must(t, rt.Copy(ctx, "copy.txt", "copied.txt"))
	if got, _ := primary.GetString(ctx, "copied.txt"); got != "c" {
		t.Errorf("Copy from the fallback = %q", got)
	}
	if ok, _ := primary.Exists(ctx, "copy.txt"); ok {
		t.Error("Copy promoted its source")
	}
	must(t, rt.Copy(ctx, "copied.txt", "copied2.txt"))
	must(t, rt.Move(ctx, "copied2.txt", "copied3.txt"))
	if err := rt.Copy(ctx, "missing.txt", "x.txt"); err == nil {
		t.Error("Copy of a missing file succeeded")
	}
	if err := rt.Move(ctx, "missing.txt", "x.txt"); err == nil {
		t.Error("Move of a missing file succeeded")
	}

	nocopy := readThroughManager(t, map[string]any{"copy": false})
	must(t, nocopy.MustDisk("fallback").PutString(ctx, "f.txt", "f"))
	_, _ = nocopy.MustDisk("read-through").Get(ctx, "f.txt")
	rc, err = nocopy.MustDisk("read-through").ReadStream(ctx, "f.txt")
	must(t, err)
	_ = rc.Close()
	if ok, _ := nocopy.MustDisk("primary").Exists(ctx, "f.txt"); ok {
		t.Error("copy: false promoted the file")
	}
}

func TestReadThroughPromotionFailuresAndVisibility(t *testing.T) {
	// Source: FilesystemManagerTest::testReadThroughDiskPromotionFailuresAreBestEffortByDefault,
	// testReadThroughDiskCanThrowOnPromotionFailures,
	// testReadThroughDisksFailToMoveOrCopyWhenThePrimaryDiskIsUnwritable,
	// testReadThroughDisksSetVisibilityOnTheDiskContainingTheFile,
	// testReadThroughDisksDelegateUrlsToTheDiskContainingTheFile
	ctx := context.Background()
	ro := map[string]any{"driver": "local", "root": filepath.Join(t.TempDir(), "primary"), "read-only": true}
	m := readThroughManager(t, map[string]any{"primary": ro})
	must(t, m.MustDisk("fallback").PutString(ctx, "fallback.txt", "fallback contents"))
	if got, err := m.MustDisk("read-through").GetString(ctx, "fallback.txt"); err != nil || got != "fallback contents" {
		t.Errorf("best-effort promotion = %q, %v", got, err)
	}
	rc, err := m.MustDisk("read-through").ReadStream(ctx, "fallback.txt")
	must(t, err)
	_ = rc.Close()
	if err := m.MustDisk("read-through").Move(ctx, "fallback.txt", "x.txt"); err == nil {
		t.Error("Move to an unwritable primary succeeded")
	}

	strict := readThroughManager(t, map[string]any{"primary": ro, "throw_on_promotion_failure": true})
	must(t, strict.MustDisk("fallback").PutString(ctx, "fallback.txt", "x"))
	if _, err := strict.MustDisk("read-through").Get(ctx, "fallback.txt"); err == nil || !strings.Contains(err.Error(), "Unable to promote file to the primary filesystem") {
		t.Errorf("strict promotion = %v", err)
	}
	if _, err := strict.MustDisk("read-through").ReadStream(ctx, "fallback.txt"); err == nil {
		t.Error("strict stream promotion succeeded")
	}

	urls := readThroughManager(t, map[string]any{})
	urls.Extend("urlmem", func(*filesystem.Manager, string, map[string]any) (filesystem.Disk, error) {
		return urlDisk{filesystem.NewMemory()}, nil
	})
	urls2 := filesystem.NewManager(filesystem.Config{Disks: map[string]map[string]any{
		"primary":  {"driver": "memory", "url": "https://primary.test"},
		"fallback": {"driver": "urlmem"},
		"rt":       {"driver": "read-through", "primary": "primary", "fallback": "fallback"},
	}})
	urls2.Extend("urlmem", func(*filesystem.Manager, string, map[string]any) (filesystem.Disk, error) {
		return urlDisk{filesystem.NewMemory()}, nil
	})
	rtd := urls2.MustDisk("rt")
	must(t, urls2.MustDisk("fallback").PutString(ctx, "f.txt", "f"))
	must(t, urls2.MustDisk("primary").PutString(ctx, "p.txt", "p"))
	if u, _ := rtd.URL("f.txt"); u != "driver://f.txt" {
		t.Errorf("fallback URL = %q", u)
	}
	if u, _ := rtd.URL("p.txt"); u != "https://primary.test/p.txt" {
		t.Errorf("primary URL = %q", u)
	}
	exp := time.Now().Add(time.Hour)
	if !rtd.ProvidesTemporaryURLs() || rtd.ProvidesTemporaryUploadURLs() {
		t.Error("read-through temporary URL detection")
	}
	if u, _ := rtd.TemporaryURL(ctx, "f.txt", exp); !strings.HasPrefix(u, "temp://f.txt") {
		t.Errorf("fallback TemporaryURL = %q", u)
	}
	if _, err := rtd.TemporaryURL(ctx, "p.txt", exp); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("primary TemporaryURL = %v", err)
	}
	if _, err := rtd.TemporaryUploadURL(ctx, "p.txt", exp); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("TemporaryUploadURL = %v", err)
	}
	rtd.BuildTemporaryURLsUsing(func(context.Context, string, time.Time, filesystem.URLOptions) (string, error) { return "cb", nil })
	rtd.BuildTemporaryUploadURLsUsing(func(context.Context, string, time.Time, filesystem.URLOptions) (filesystem.UploadURL, error) {
		return filesystem.UploadURL{URL: "cbu"}, nil
	})
	if u, _ := rtd.TemporaryURL(ctx, "f.txt", exp); u != "cb" {
		t.Errorf("callback preferred = %q", u)
	}
	if u, _ := rtd.TemporaryUploadURL(ctx, "f.txt", exp); u.URL != "cbu" {
		t.Errorf("upload callback preferred = %q", u.URL)
	}
	must(t, rtd.SetVisibility(ctx, "f.txt", filesystem.Private))
	if v, _ := urls2.MustDisk("fallback").Visibility(ctx, "f.txt"); v != filesystem.Private {
		t.Errorf("SetVisibility on the fallback = %q", v)
	}
	if rt, ok := rtd.Driver().(*filesystem.ReadThrough); !ok || rt.Primary() == nil || rt.Fallback() == nil {
		t.Error("ReadThrough accessors")
	}
	// The primary's configuration is merged under the disk's.
	if rtd.Config()["url"] != "https://primary.test" || rtd.Config()["driver"] != "read-through" {
		t.Errorf("merged config = %v", rtd.Config())
	}

	bad := filesystem.NewManager(filesystem.Config{Disks: map[string]map[string]any{
		"noprimary": {"driver": "read-through", "fallback": "x"},
		"nofb":      {"driver": "read-through", "primary": "x"},
		"same":      {"driver": "read-through", "primary": "x", "fallback": "x"},
		"self":      {"driver": "read-through", "primary": "self", "fallback": "x"},
		"missing":   {"driver": "read-through", "primary": "x", "fallback": "y"},
		"missfb":    {"driver": "read-through", "primary": map[string]any{"driver": "memory"}, "fallback": "y"},
	}})
	for name, want := range map[string]string{
		"noprimary": `missing "primary"`, "nofb": `missing "fallback"`, "same": "distinct", "self": "cannot reference itself",
		"missing": "does not have a configured driver", "missfb": "does not have a configured driver",
	} {
		if _, err := bad.Disk(name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v, want %q", name, err, want)
		}
	}
}

func TestManagerServedDisks(t *testing.T) {
	// Source: FilesystemServiceProviderTest::test_it_throws_when_served_disks_have_conflicting_uris,
	// test_served_disks_with_unique_urls_do_not_conflict
	m := filesystem.NewManager(filesystem.Config{Disks: map[string]map[string]any{
		"local":   {"driver": "local", "root": "x", "serve": true},
		"other":   {"driver": "local", "root": "y", "serve": true, "url": "https://example.com/files/"},
		"notlocl": {"driver": "memory", "serve": true},
		"off":     {"driver": "local", "root": "z"},
	}})
	served, err := m.Served()
	must(t, err)
	if len(served) != 2 || served[0].Name != "local" || served[0].URI != "/storage" || served[1].URI != "/files" {
		t.Errorf("Served = %+v", served)
	}
	conflict := filesystem.NewManager(filesystem.Config{Disks: map[string]map[string]any{
		"a": {"driver": "local", "root": "x", "serve": true},
		"b": {"driver": "local", "root": "y", "serve": true, "url": "http://localhost/storage"},
	}})
	if _, err := conflict.Served(); err == nil || !strings.Contains(err.Error(), "the [b] disk conflicts with the [a] disk at [/storage]") {
		t.Errorf("conflict = %v", err)
	}
	bad := filesystem.NewManager(filesystem.Config{Disks: map[string]map[string]any{"a": {"driver": "local", "root": "x", "serve": true, "url": "http://[::1"}}})
	if _, err := bad.Served(); err == nil {
		t.Error("a bad url was accepted")
	}
}

func TestManagerFake(t *testing.T) {
	// Source: Storage::fake and persistentFake (SupportFacadesStorageTest)
	ctx := context.Background()
	storage := t.TempDir()
	m := filesystem.NewManager(filesystem.Config{StoragePath: storage, Disks: map[string]map[string]any{
		"s3": {"driver": "s3", "throw": true},
	}})
	fake, err := m.Fake("s3")
	must(t, err)
	if fake.Config()["throw"] != true {
		t.Error("throw not kept from the original configuration")
	}
	if want := filepath.Join(storage, "framework", "testing", "disks", "s3"); m.FakeRoot("s3") != want {
		t.Errorf("FakeRoot = %q", m.FakeRoot("s3"))
	}
	must(t, fake.PutString(ctx, "a.txt", "a"))
	if d, _ := m.Disk("s3"); d != fake {
		t.Error("the fake did not replace the disk")
	}
	u, err := fake.TemporaryURL(ctx, "a.txt", time.Unix(1700000000, 0))
	if err != nil || u != "a.txt?expiration=1700000000" {
		t.Errorf("fake TemporaryURL = %q, %v", u, err)
	}
	m.ServeSignedURLsUsing(func(context.Context) filesystem.SignedURLs { return fakeSigner{} })
	if u, _ := fake.TemporaryURL(ctx, "a.txt", time.Unix(1, 0)); u != "http://app.test/a.txt?expiration=1" {
		t.Errorf("fake TemporaryURL with a generator = %q", u)
	}
	persistent, err := m.PersistentFake("s3")
	must(t, err)
	persistent.AssertExists(t, "a.txt")
	again, err := m.Fake("s3", map[string]any{"visibility": "public"})
	must(t, err)
	again.AssertMissing(t, "a.txt")

	def := filesystem.NewManager(filesystem.Config{})
	d, err := def.Fake("")
	must(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(def.FakeRoot("local")) })
	if d.Name() != "local" || !strings.HasPrefix(def.FakeRoot("local"), os.TempDir()) {
		t.Errorf("default fake = %q at %q", d.Name(), def.FakeRoot("local"))
	}
}

type fakeSigner struct{}

func (fakeSigner) TemporarySignedRoutePath(name string, expires time.Time, params ...any) (string, error) {
	return "/signed/" + name, nil
}

func (fakeSigner) To(p string, _ ...string) string {
	return "http://app.test/" + strings.TrimPrefix(p, "/")
}

func TestConfigFromRepositoryAndDefault(t *testing.T) {
	r := config.New(map[string]any{
		"filesystems": map[string]any{
			"default": "public",
			"cloud":   "r2",
			"disks": map[string]any{
				"public": map[string]any{"driver": "memory"},
				"bad":    "not a map",
			},
		},
	})
	c := filesystem.ConfigFromRepository(r, "/storage")
	if c.Default != "public" || c.Cloud != "r2" || len(c.Disks) != 1 || c.StoragePath != "/storage" {
		t.Errorf("config = %+v", c)
	}
	empty := filesystem.ConfigFromRepository(config.New(nil), "")
	if empty.Default != "local" || empty.Cloud != "s3" {
		t.Errorf("defaults = %+v", empty)
	}
	m := filesystem.NewManager(c)
	if m.DiskConfig("public")["driver"] != "memory" {
		t.Error("DiskConfig")
	}
	if _, err := m.Cloud(); err == nil {
		t.Error("an unconfigured cloud disk resolved")
	}

	prev := filesystem.Default()
	t.Cleanup(func() { filesystem.SetDefault(prev) })
	filesystem.SetDefault(m)
	if filesystem.Default() != m {
		t.Fatal("Use")
	}
	if d, err := filesystem.Drive(); err != nil || d.Name() != "public" {
		t.Errorf("Drive = %v, %v", d, err)
	}
	filesystem.SetDefault(nil)
	if filesystem.Default() == nil || filesystem.Default() == m {
		t.Error("Use(nil) did not reset")
	}
}

func TestFake(t *testing.T) {
	ctx := context.Background()
	storage := t.TempDir()
	m := filesystem.NewManager(filesystem.Config{StoragePath: storage, Default: "local", Disks: map[string]map[string]any{
		"local": {"driver": "local", "root": filepath.Join(storage, "real")},
	}})
	orig, err := m.Disk("local")
	must(t, err)

	var root string
	t.Run("faked", func(t *testing.T) {
		fake := filesystem.Fake(t, m, "")
		p, err := fake.Path("a.txt")
		must(t, err)
		root = filepath.Dir(p)
		must(t, fake.PutString(ctx, "a.txt", "a"))
		if d, _ := m.Disk("local"); d != fake {
			t.Error("the fake did not replace the default disk")
		}
		if ok, _ := orig.Exists(ctx, "a.txt"); ok {
			t.Error("the fake wrote to the real disk")
		}
	})

	if d, _ := m.Disk("local"); d != orig {
		t.Error("the disk was not put back when the test ended")
	}
	if _, err := os.Stat(root); root == "" || !os.IsNotExist(err) {
		t.Errorf("the fake's directory %q was not removed: %v", root, err)
	}
}

// TestFakeOwnDirectory checks that two managers faking the same disk in
// parallel tests get separate directories, so one test's cleanup does not
// delete the other's files.
func TestFakeOwnDirectory(t *testing.T) {
	ctx := context.Background()
	storage := t.TempDir()
	newManager := func() *filesystem.Manager {
		return filesystem.NewManager(filesystem.Config{StoragePath: storage, Default: "local", Disks: map[string]map[string]any{
			"local": {"driver": "local", "root": filepath.Join(storage, "real")},
		}})
	}
	a := filesystem.Fake(t, newManager(), "")
	must(t, a.PutString(ctx, "a.txt", "a"))
	t.Run("other", func(t *testing.T) {
		b := filesystem.Fake(t, newManager(), "")
		if ok, _ := b.Exists(ctx, "a.txt"); ok {
			t.Error("the second fake sees the first fake's file")
		}
		must(t, b.PutString(ctx, "b.txt", "b"))
	})
	if ok, _ := a.Exists(ctx, "a.txt"); !ok {
		t.Error("the second fake's cleanup removed the first fake's file")
	}
	if ok, _ := a.Exists(ctx, "b.txt"); ok {
		t.Error("the first fake sees the second fake's file")
	}
}

// The drivers of the contrib modules say how to add them.
func TestUnregisteredDriverNamesItsModule(t *testing.T) {
	for driver, want := range map[string][2]string{
		"s3":   {"contrib/aws/s3 ", "s3.Register(app.Storage())"},
		"ftp":  {"contrib/ftp ", "ftp.Register(app.Storage())"},
		"sftp": {"contrib/sftp ", "sftp.Register(app.Storage())"},
	} {
		m := filesystem.NewManager(filesystem.Config{Disks: map[string]map[string]any{"d": {"driver": driver}}})
		_, err := m.Disk("d")
		if err == nil || !strings.Contains(err.Error(), want[0]) || !strings.Contains(err.Error(), want[1]) {
			t.Errorf("%s: %v, want it to name %q and %q", driver, err, want[0], want[1])
		}
	}
}
