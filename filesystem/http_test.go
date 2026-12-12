package filesystem_test

import (
	"context"
	"io"
	stdhttp "net/http"
	stdhttptest "net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
	"github.com/samehelhawary/golara-framework/routing"
)

var httpKit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()

// serve runs h for a request and returns the recorded response.
func serve(t *testing.T, h http.Handler, r *stdhttp.Request) *stdhttptest.ResponseRecorder {
	t.Helper()
	w := stdhttptest.NewRecorder()
	c := httpKit.Acquire(w, r)
	defer httpKit.Release(c)
	if err := h(c); err != nil {
		http.RenderError(c, nil, err, http.RenderOptions{})
	}
	httpKit.Finish(c)
	return w
}

func TestResponseAndDownload(t *testing.T) {
	// Source: FilesystemAdapterTest::testResponse, testDownload,
	// testDownloadNonAsciiFilename, testDownloadNonAsciiEmptyFilename,
	// testDownloadPercentInFilename, testDownloadFilenameWithoutAsciiEquivalent,
	// testMimeTypeIsNotCalledAlreadyProvidedToResponse
	ctx := context.Background()
	a := memAdapter(t, nil)
	must(t, a.PutString(ctx, "file.txt", "Hello World"))
	must(t, a.PutString(ctx, "привет.txt", "Hello World"))
	must(t, a.PutString(ctx, "Hello%World.txt", "Hello World"))

	get := httpGet("/")
	w := serve(t, func(c *http.Ctx) error { return a.Response(c, "file.txt", "", nil, "") }, get)
	if w.Body.String() != "Hello World" || w.Header().Get("Content-Disposition") != "inline; filename=file.txt" ||
		w.Header().Get("Content-Type") != "text/plain" || w.Header().Get("Content-Length") != "11" {
		t.Errorf("Response = %d %q %v", w.Code, w.Body, w.Header())
	}
	cases := []struct{ path, name, want string }{
		{"file.txt", "hello.txt", "attachment; filename=hello.txt"},
		{"file.txt", "привет.txt", "attachment; filename=privet.txt; filename*=utf-8''%D0%BF%D1%80%D0%B8%D0%B2%D0%B5%D1%82.txt"},
		{"привет.txt", "", "attachment; filename=privet.txt; filename*=utf-8''%D0%BF%D1%80%D0%B8%D0%B2%D0%B5%D1%82.txt"},
		{"Hello%World.txt", "Hello%World.txt", "attachment; filename=HelloWorld.txt; filename*=utf-8''Hello%25World.txt"},
		{"file.txt", "請求書", "attachment; filename=___; filename*=utf-8''%E8%AB%8B%E6%B1%82%E6%9B%B8"},
		{"file.txt", "my file.txt", `attachment; filename="my file.txt"`},
	}
	for _, tt := range cases {
		w := serve(t, func(c *http.Ctx) error { return a.Download(c, tt.path, tt.name, nil) }, httpGet("/"))
		if got := w.Header().Get("Content-Disposition"); got != tt.want {
			t.Errorf("Download(%q, %q) disposition = %q, want %q", tt.path, tt.name, got, tt.want)
		}
	}
	w = serve(t, func(c *http.Ctx) error {
		return a.Response(c, "file.txt", "", map[string]string{"Content-Type": "text/x-custom", "Content-Disposition": "custom"}, "")
	}, httpGet("/"))
	if w.Header().Get("Content-Type") != "text/x-custom" || w.Header().Get("Content-Disposition") != "custom" {
		t.Errorf("given headers not kept: %v", w.Header())
	}
	w = serve(t, func(c *http.Ctx) error { return a.Response(c, "missing.txt", "", nil, "") }, httpGet("/"))
	if w.Code != stdhttp.StatusNotFound {
		t.Errorf("missing file = %d", w.Code)
	}

	// Ranges work for seekable streams.
	req := httpGet("/")
	req.Header.Set("Range", "bytes=0-4")
	w = serve(t, func(c *http.Ctx) error { return a.Response(c, "file.txt", "", nil, "") }, req)
	if w.Code != stdhttp.StatusPartialContent || w.Body.String() != "Hello" {
		t.Errorf("range = %d %q", w.Code, w.Body)
	}

	// A non-seekable stream is copied with its size.
	plain, _ := filesystem.NewAdapter("plain", plainStreams{filesystem.NewMemory()}, nil)
	must(t, plain.PutString(ctx, "f.bin", "abc"))
	w = serve(t, func(c *http.Ctx) error { return plain.Serve(c, "f.bin", "", nil) }, httpGet("/"))
	if w.Body.String() != "abc" || w.Header().Get("Content-Length") != "3" {
		t.Errorf("plain stream = %q %v", w.Body, w.Header())
	}
	w = serve(t, func(c *http.Ctx) error { return plain.Serve(c, "f.bin", "", nil) }, stdhttptest.NewRequest("HEAD", "/", nil))
	if w.Body.Len() != 0 {
		t.Error("HEAD wrote a body")
	}
	plain.ServeUsing(func(c *http.Ctx, p string, headers map[string]string) error { return c.String(200, "served "+p) })
	w = serve(t, func(c *http.Ctx) error { return plain.Serve(c, "f.bin", "", nil) }, httpGet("/"))
	if w.Body.String() != "served f.bin" {
		t.Errorf("ServeUsing = %q", w.Body)
	}
}

func httpGet(target string) *stdhttp.Request { return stdhttptest.NewRequest("GET", target, nil) }

// plainStreams hides the seeker of a memory disk's streams.
type plainStreams struct{ *filesystem.Memory }

func (p plainStreams) ReadStream(ctx context.Context, path string) (io.ReadCloser, error) {
	rc, err := p.Memory.ReadStream(ctx, path)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(rc), nil
}

// servedApp is a router with a served local disk, as the application
// registers it.
func servedApp(t *testing.T, production bool, cfg map[string]any) (*routing.Router, *filesystem.Manager) {
	t.Helper()
	disk := map[string]any{"driver": "local", "root": t.TempDir(), "serve": true}
	for k, v := range cfg {
		disk[k] = v
	}
	m := filesystem.NewManager(filesystem.Config{Disks: map[string]map[string]any{"local": disk}})
	r := routing.New()
	r.SetURLGenerator(routing.NewURLGenerator(r, routing.WithKeys("secret-key"), routing.WithRootURL("http://localhost")))
	m.ServeSignedURLsUsing(func(ctx context.Context) filesystem.SignedURLs {
		c, _ := ctx.(*http.Ctx)
		return r.URL().For(c)
	})
	served, err := m.Served()
	must(t, err)
	valid := func(c *http.Ctx) bool { return r.URL().VerifySignature(c, routing.Relative()) == nil }
	for _, sd := range served {
		r.Get(sd.URI+"/{path}", filesystem.ServeFileHandler(m, sd, production, valid)).Where("path", ".*").As("storage." + sd.Name)
		r.Put(sd.URI+"/{path}", filesystem.ReceiveFileHandler(m, sd, production, valid)).Where("path", ".*").As("storage." + sd.Name + ".upload")
	}
	must(t, r.Compile())
	return r, m
}

func do(r stdhttp.Handler, method, target string, body string) *stdhttptest.ResponseRecorder {
	w := stdhttptest.NewRecorder()
	r.ServeHTTP(w, stdhttptest.NewRequest(method, target, strings.NewReader(body)))
	return w
}

func TestServeFile(t *testing.T) {
	// Source: ServeFileTest::testItCanServeAnExistingFile,
	// testItWill404OnMissingFile, testItWill403OnWrongSignature,
	// testItCanServeAFileWithUriDelimitersInThePath,
	// testTemporaryUrlPreservesPathSeparatorsInNestedPaths,
	// testUriDelimitersInThePathCannotHideAnExpiredUrl
	ctx := context.Background()
	r, m := servedApp(t, false, nil)
	d := m.MustDisk("local")
	must(t, d.PutString(ctx, "serve-file-test.txt", "Hello World"))
	// Windows file names cannot hold "?": the source runs these cases on
	// Linux and macOS only.
	delimiters := runtime.GOOS != "windows"
	if delimiters {
		must(t, d.PutString(ctx, "serve-file-test.txt?pad=x", "Hello Question"))
	}
	must(t, d.PutString(ctx, "nested/folder/serve-file-test.txt", "Hello Nested"))
	if !d.ProvidesTemporaryURLs() || !d.ProvidesTemporaryUploadURLs() {
		t.Fatal("a served disk does not provide temporary URLs")
	}
	later := time.Now().Add(time.Minute)

	u, err := d.TemporaryURL(ctx, "serve-file-test.txt", later)
	must(t, err)
	if !strings.HasPrefix(u, "http://localhost/storage/serve-file-test.txt?expires=") {
		t.Errorf("TemporaryURL = %q", u)
	}
	w := do(r, "GET", u, "")
	if w.Code != 200 || w.Body.String() != "Hello World" ||
		w.Header().Get("Cache-Control") != "no-store, no-cache, must-revalidate, max-age=0" ||
		w.Header().Get("Content-Security-Policy") != "default-src 'none'; style-src 'unsafe-inline'; sandbox" {
		t.Errorf("serve = %d %q %v", w.Code, w.Body, w.Header())
	}

	if delimiters {
		u, _ = d.TemporaryURL(ctx, "serve-file-test.txt?pad=x", later)
		if w := do(r, "GET", u, ""); w.Body.String() != "Hello Question" {
			t.Errorf("URI delimiters: %d %q (%s)", w.Code, w.Body, u)
		}
	}
	u, _ = d.TemporaryURL(ctx, "nested/folder/serve-file-test.txt", later)
	if !strings.Contains(u, "nested/folder/serve-file-test.txt") {
		t.Errorf("separators not preserved: %q", u)
	}
	if w := do(r, "GET", u, ""); w.Body.String() != "Hello Nested" {
		t.Errorf("nested: %d %q", w.Code, w.Body)
	}
	u, _ = d.TemporaryURL(ctx, "missing.txt", later)
	if w := do(r, "GET", u, ""); w.Code != 404 {
		t.Errorf("missing file = %d", w.Code)
	}
	if w := do(r, "GET", "/storage/serve-file-test.txt?expires=9999999999&signature=wrong", ""); w.Code != 403 {
		t.Errorf("wrong signature = %d", w.Code)
	}
	u, _ = d.TemporaryURL(ctx, "serve-file-test.txt?pad=x", time.Now().Add(-time.Minute))
	if w := do(r, "GET", u, ""); w.Code != 403 {
		t.Errorf("expired URL with delimiters = %d", w.Code)
	}
	// An upload URL cannot download (ServeFile refuses upload=1).
	up, _ := d.TemporaryUploadURL(ctx, "serve-file-test.txt", later)
	if w := do(r, "GET", up.URL, ""); w.Code != 403 {
		t.Errorf("download through an upload URL = %d", w.Code)
	}

	prod, pm := servedApp(t, true, nil)
	must(t, pm.MustDisk("local").PutString(ctx, "a.txt", "a"))
	if w := do(prod, "GET", "/storage/a.txt", ""); w.Code != 404 {
		t.Errorf("production unsigned = %d, want 404", w.Code)
	}

	public, pubm := servedApp(t, false, map[string]any{"visibility": "public"})
	must(t, pubm.MustDisk("local").PutString(ctx, "a.txt", "public"))
	if w := do(public, "GET", "/storage/a.txt", ""); w.Code != 200 || w.Body.String() != "public" {
		t.Errorf("public disk without a signature = %d %q", w.Code, w.Body)
	}
	if w := do(public, "GET", "/storage/../a.txt", ""); w.Code != 404 {
		t.Errorf("traversal = %d", w.Code)
	}
}

func TestReceiveFile(t *testing.T) {
	// Source: ReceiveFileTest::testItCanReceiveAFile, testItWill403OnWrongSignature,
	// testItWill403OnExpiredUrl, testDownloadUrlCannotBeUsedForUpload,
	// testUploadUrlCannotBeUsedForDownload, testItCanReceiveAFileWithUriDelimitersInThePath,
	// testTemporaryUploadUrlPreservesPathSeparatorsInNestedPaths,
	// testUriDelimitersInThePathCannotHideAnExpiredUploadUrl
	ctx := context.Background()
	r, m := servedApp(t, false, nil)
	d := m.MustDisk("local")
	later := time.Now().Add(time.Minute)

	up, err := d.TemporaryUploadURL(ctx, "uploads/file.txt", later)
	must(t, err)
	if len(up.Headers) != 0 || !strings.Contains(up.URL, "uploads/file.txt") || !strings.Contains(up.URL, "upload=1") {
		t.Errorf("TemporaryUploadURL = %+v", up)
	}
	if w := do(r, "PUT", up.URL, "uploaded"); w.Code != 204 {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	d.AssertExists(t, "uploads/file.txt", "uploaded")

	if runtime.GOOS != "windows" { // "?" in file names: Linux and macOS, as in the source
		up, _ = d.TemporaryUploadURL(ctx, "file.txt?pad=x", later)
		if w := do(r, "PUT", up.URL, "question"); w.Code != 204 {
			t.Errorf("upload with delimiters = %d", w.Code)
		}
		d.AssertExists(t, "file.txt?pad=x", "question")
	}

	if w := do(r, "PUT", "/storage/x.txt?expires=9999999999&upload=1&signature=wrong", "x"); w.Code != 403 {
		t.Errorf("wrong signature = %d", w.Code)
	}
	up, _ = d.TemporaryUploadURL(ctx, "late.txt", time.Now().Add(-time.Minute))
	if w := do(r, "PUT", up.URL, "x"); w.Code != 403 {
		t.Errorf("expired = %d", w.Code)
	}
	up, _ = d.TemporaryUploadURL(ctx, "late.txt?pad=x", time.Now().Add(-time.Minute))
	if w := do(r, "PUT", up.URL, "x"); w.Code != 403 {
		t.Errorf("expired with delimiters = %d", w.Code)
	}
	dl, _ := d.TemporaryURL(ctx, "x.txt", later)
	if w := do(r, "PUT", dl, "x"); w.Code != 403 {
		t.Errorf("upload through a download URL = %d", w.Code)
	}
	d.AssertMissing(t, "x.txt", "late.txt")

	prod, _ := servedApp(t, true, nil)
	if w := do(prod, "PUT", "/storage/x.txt", "x"); w.Code != 404 {
		t.Errorf("production unsigned upload = %d", w.Code)
	}
}
