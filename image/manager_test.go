package image

import (
	"context"
	"encoding/base64"
	"errors"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/samehelhawary/golara-framework/http/client"
)

func TestDefaultDriver(t *testing.T) {
	// Source: ImageManagerTest::test_default_driver_returns_configured_value, test_default_driver_falls_back_to_gd
	if n := NewManager(Options{}).DefaultDriverName(); n != "pure" {
		t.Errorf("default = %s", n)
	}
	if n := NewManager(Options{Default: "vips"}).DefaultDriverName(); n != "vips" {
		t.Errorf("configured = %s", n)
	}
	d, err := NewManager(Options{}).Driver()
	if _, ok := d.(*Pure); !ok || err != nil {
		t.Errorf("driver = %T %v", d, err)
	}
}

func TestExtendAndCache(t *testing.T) {
	// Source: test_extend_registers_custom_driver, test_driver_caches_resolved_instances,
	// test_extend_overwrites_previous_registration, test_driver_caches_separately_by_name
	m := NewManager(Options{})
	var built atomic.Int32
	m.Extend("custom", func() (Driver, error) { built.Add(1); return &fakeDriver{w: 1}, nil })
	a, _ := m.Driver("custom")
	b, _ := m.Driver("custom")
	if a != b || built.Load() != 1 {
		t.Errorf("not cached: %d", built.Load())
	}
	p, _ := m.Driver("pure")
	if p == a {
		t.Error("drivers share a cache entry")
	}
	m.Extend("custom", func() (Driver, error) { return &fakeDriver{w: 2}, nil })
	c, _ := m.Driver("custom")
	if c.(*fakeDriver).w != 2 {
		t.Error("extend did not overwrite")
	}
	m.SetDefaultDriver("custom")
	if d, _ := m.Driver(); d != c {
		t.Error("SetDefaultDriver")
	}
	m.Extend("broken", func() (Driver, error) { return nil, errors.New("no libvips") })
	if _, err := m.Driver("broken"); err == nil || err.Error() != "no libvips" {
		t.Errorf("factory err = %v", err)
	}
}

func TestUnsupportedDriver(t *testing.T) {
	// Source: ImageManagerTest::test_throws_for_unsupported_driver
	_, err := NewManager(Options{}).Driver("imagick")
	if err == nil || !strings.Contains(err.Error(), "driver [imagick] is not supported") {
		t.Errorf("err = %v", err)
	}
	_, err = NewManager(Options{Default: "gd"}).Driver()
	if err == nil || !strings.Contains(err.Error(), "driver [gd] is not supported") {
		t.Errorf("default err = %v", err)
	}
}

func TestTransformUsingAppliesToDrivers(t *testing.T) {
	// Source: test_transform_using_applies_handlers_to_new_driver_instances,
	// test_transform_using_applies_handlers_to_resolved_driver_instances
	m := NewManager(Options{})
	resolved, _ := m.Driver("pure")
	h := Handle(func(_ context.Context, img any, _ halve) (any, error) { return img, nil })
	m.TransformUsing("pure", h)
	if _, ok := resolved.(*Pure).For(halve{}); !ok {
		t.Error("not applied to the resolved driver")
	}
	m.TransformUsing("custom", h)
	m.Extend("custom", func() (Driver, error) { return &fakeDriver{}, nil })
	fresh, _ := m.Driver("custom")
	if _, ok := fresh.(*fakeDriver).For(halve{}); !ok {
		t.Error("not applied to a new driver")
	}
}

func TestFromSources(t *testing.T) {
	src := fakeJPEG(t, 6, 4)
	m := NewManager(Options{})
	check := func(name string, img *Image) {
		t.Helper()
		if w, h, err := img.Dimensions(ctx); w != 6 || h != 4 || err != nil {
			t.Errorf("%s = %dx%d %v", name, w, h, err)
		}
	}
	// Source: test_from_bytes_returns_image_with_contents
	check("bytes", m.FromBytes(src))
	// Source: test_from_path_returns_image_from_file_path, test_from_path_is_lazy
	path := filepath.Join(t.TempDir(), "a.jpg")
	lazy := m.FromPath(path) // the file does not exist yet
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	check("path", lazy)
	// Source: test_from_stream_returns_image, test_from_stream_is_lazy
	check("reader", m.FromReader(strings.NewReader(string(src))))
	// Source: test_from_stream_throws_for_invalid_data
	if _, err := m.FromReader(strings.NewReader("")).ToBytes(ctx); !errors.Is(err, ErrInvalidData) {
		t.Errorf("empty stream err = %v", err)
	}
	if _, err := m.FromReader(errReader{}).ToBytes(ctx); err == nil {
		t.Error("read error not returned")
	}
	// Source: test_from_base64_returns_image, test_from_base64_throws_for_invalid_data
	check("base64", m.FromBase64(base64.StdEncoding.EncodeToString(src)))
	if _, err := m.FromBase64("!!not base64").ToBytes(ctx); !errors.Is(err, ErrInvalidData) {
		t.Errorf("base64 err = %v", err)
	}
	// Source: test_from_upload_returns_image_from_uploaded_file
	u := &upload{data: src}
	up := m.FromUpload(u)
	check("upload", up)
	check("upload variant", up.Grayscale())
	if u.opens != 1 {
		t.Errorf("upload opened %d times", u.opens)
	}
	if _, err := m.FromUpload(failingUpload{}).ToBytes(ctx); err == nil {
		t.Error("open error not returned")
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

type failingUpload struct{}

func (failingUpload) Open() (multipart.File, error) { return nil, errors.New("open failed") }

func TestFromStorage(t *testing.T) {
	// Source: test_from_storage_returns_image_from_storage_disk_path, test_from_storage_is_lazy,
	// test_from_storage_accepts_backed_enum_disk (disk names are strings)
	disk := newMemDisk()
	m := NewManager(Options{})
	img := m.FromStorage("photos/a.jpg", "s3")
	if _, err := img.ToBytes(ctx); !errors.Is(err, ErrNoDisks) {
		t.Errorf("no disks err = %v", err)
	}
	m.UseDisks(func(_ context.Context, name string) (Disk, error) {
		if name != "s3" {
			return nil, errNotFound
		}
		return disk, nil
	})
	disk.files["photos/a.jpg"] = fakeJPEG(t, 3, 2)
	if w, _, err := img.Dimensions(ctx); w != 3 || err != nil {
		t.Errorf("storage = %d %v", w, err)
	}
	if _, err := m.FromStorage("missing.jpg", "s3").ToBytes(ctx); !errors.Is(err, errNotFound) {
		t.Errorf("missing err = %v", err)
	}
}

func TestFromURL(t *testing.T) {
	// Source: test_from_url_returns_image, test_from_url_is_lazy, test_from_url_is_only_fetched_once,
	// test_from_url_throws_for_unsuccessful_response
	src := fakeJPEG(t, 5, 5)
	var hits atomic.Int32
	f := client.NewFactory().Fake(client.FakeMap{
		"example.com/a.jpg": client.StubFunc(func(*client.Request) (*client.FakeResponse, error) {
			hits.Add(1)
			return client.ResponseOf(src), nil
		}),
		"example.com/missing.jpg": client.ResponseOf("nope", 404),
	})
	m := NewManager(Options{HTTP: f})
	img := m.FromURL("https://example.com/a.jpg")
	if hits.Load() != 0 {
		t.Fatal("fetched eagerly")
	}
	for _, v := range []*Image{img, img.Grayscale(), img.Cover(2, 2)} {
		if _, err := v.ToBytes(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("fetched %d times", hits.Load())
	}
	if _, err := m.FromURL("https://example.com/missing.jpg").ToBytes(ctx); err == nil {
		t.Error("404 not an error")
	}
	if _, err := NewManager(Options{HTTP: client.NewFactory().Fake(client.FailedConnection("down"))}).FromURL("https://example.com/x").ToBytes(ctx); err == nil {
		t.Error("connection failure not an error")
	}
}

func TestPackageFunctions(t *testing.T) {
	// Source: Integration ImageTest::test_from_path_facade_creates_image, test_from_bytes_facade_creates_image,
	// test_from_base64_facade_creates_image
	prev := Default()
	t.Cleanup(func() { SetDefault(prev) })
	m := NewManager(Options{})
	SetDefault(m)
	src := fakeJPEG(t, 4, 4)
	path := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	m.UseDisks(func(context.Context, string) (Disk, error) {
		d := newMemDisk()
		d.files["a.jpg"] = src
		return d, nil
	})
	for name, img := range map[string]*Image{
		"bytes":   FromBytes(src),
		"read":    Read(strings.NewReader(string(src))),
		"base64":  FromBase64(base64.StdEncoding.EncodeToString(src)),
		"path":    FromPath(path),
		"storage": FromStorage("a.jpg"),
		"upload":  FromUpload(&upload{data: src}),
	} {
		if w, _, err := img.Dimensions(ctx); w != 4 || err != nil {
			t.Errorf("%s = %d %v", name, w, err)
		}
	}
	if img := FromURL("https://example.invalid/x"); img.m != m {
		t.Error("FromURL not on the default manager")
	}
	// An image without a manager uses the default one.
	if _, err := (&Image{src: &source{data: src, ok: true}, st: &state{}}).Grayscale().ToBytes(ctx); err != nil {
		t.Errorf("nil manager: %v", err)
	}
	if _, err := (&Image{src: &source{data: src, ok: true}, st: &state{}}).Store(ctx, ""); err != nil {
		t.Errorf("nil manager store: %v", err)
	}
}
