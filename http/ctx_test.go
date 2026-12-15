package http

import (
	"bytes"
	"context"
	stderrors "errors"
	"mime/multipart"
	stdhttp "net/http"
	stdhttptest "net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
)

func newRecorder() *stdhttptest.ResponseRecorder { return stdhttptest.NewRecorder() }

func TestParams(t *testing.T) {
	c, _ := newCtx(t, req("GET", "/", nil))
	for i := range 10 {
		c.addParam("p"+string(rune('0'+i)), "v"+string(rune('0'+i)))
	}
	if c.Param("p0") != "v0" || c.Param("p9") != "v9" || c.Param("nope") != "" {
		t.Error("Param lookup across inline and spilled params failed")
	}
	if len(c.Params()) != 10 || c.Params()[9].Key != "p9" {
		t.Errorf("Params = %v", c.Params())
	}
	c.SetParam("p1", "x")
	c.SetParam("p9", "y")
	c.SetParam("new", "z")
	if c.Param("p1") != "x" || c.Param("p9") != "y" || c.Param("new") != "z" {
		t.Error("SetParam failed")
	}
	c.resetParams()
	if len(c.Params()) != 0 {
		t.Error("ResetParams failed")
	}
	if _, ok := c.LookupParam("p1"); ok {
		t.Error("param survived reset")
	}
}

type ctxKey struct{}

func TestContextBehaviour(t *testing.T) {
	base := context.WithValue(context.Background(), ctxKey{}, "from-request")
	deadline := time.Now().Add(time.Hour)
	base, cancel := context.WithDeadline(base, deadline)
	c, _ := newCtx(t, req("GET", "/", nil).WithContext(base))

	if c.Value(ctxKey{}) != "from-request" {
		t.Error("Value must delegate to the request context")
	}
	c.Set(ctxKey{}, "override")
	if v, _ := c.Get(ctxKey{}); v != "override" || c.Value(ctxKey{}) != "override" {
		t.Error("Set values must win")
	}
	if d, ok := c.Deadline(); !ok || !d.Equal(deadline) {
		t.Error("Deadline wrong")
	}
	if c.Context() != base || c.Err() != nil {
		t.Error("Context/Err wrong")
	}
	cancel()
	<-c.Done()
	if !stderrors.Is(c.Err(), context.Canceled) {
		t.Error("cancellation not visible")
	}
}

func TestReleaseClearsState(t *testing.T) {
	r := formReq("POST", "/?q=1", "a=1")
	rec := newRecorder()
	c := acquireCtx(rec, r)
	c.addParam("id", "7")
	c.Set(ctxKey{}, "v")
	c.setRoute(fakeRoute{name: "x"})
	c.SetInputOptions(InputOptions{Trim: true})
	c.setTrustedProxy(func(string) bool { return true })
	_ = c.Input("a")
	c.Status(500)
	releaseCtx(c)

	c2 := acquireCtx(newRecorder(), req("GET", "/", nil))
	defer releaseCtx(c2)
	if c2.Param("id") != "" || c2.Route() != nil || c2.Input("a") != nil || c2.InputOptions().Trim || c2.state.trusted != nil || c2.state.status != 0 {
		t.Error("pooled Ctx kept state from the previous request")
	}
	if _, ok := c2.Get(ctxKey{}); ok {
		t.Error("pooled Ctx kept values")
	}
}

func multipartReq(t *testing.T, fields map[string]string, files map[string][]string, contents string) *stdhttp.Request {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	for field, names := range files {
		for _, name := range names {
			fw, err := w.CreateFormFile(field, name)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = fw.Write([]byte(contents))
		}
	}
	_ = w.Close()
	return req("POST", "/", &body, "Content-Type", w.FormDataContentType())
}

func TestUploads(t *testing.T) {
	// Source: HttpRequestTest::testFileMethod, testHasFileMethod, testAllInputReturnsInputAndFiles,
	// testAllInputReturnsNestedInputAndFiles; HttpUploadedFileTest
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 20)
	r := multipartReq(t,
		map[string]string{"name": "Taylor", "user[city]": "Cairo"},
		map[string][]string{"avatar": {"me.PNG"}, "photos[]": {"a.png", "b.png"}, "user[doc]": {"d.png"}, "docs[1]": {"second.png"}, "docs[0]": {"first.png"}},
		png)
	c, _ := newCtx(t, r)

	if c.Input("name") != "Taylor" || c.Input("user.city") != "Cairo" {
		t.Errorf("multipart fields: %v", c.All())
	}
	f, err := c.FormFile("avatar")
	if err != nil {
		t.Fatal(err)
	}
	if f.ClientName() != "me.PNG" || f.ClientExtension() != "PNG" || f.MimeType() != "image/png" || f.Extension() != "png" || f.Size() != int64(len(png)) || f.Header() == nil {
		t.Errorf("upload metadata: %s %s %s %s %d", f.ClientName(), f.ClientExtension(), f.MimeType(), f.Extension(), f.Size())
	}
	if f.ClientMimeType() != "application/octet-stream" {
		t.Errorf("ClientMimeType = %s", f.ClientMimeType())
	}
	if hn := f.HashName(); len(hn) != 44 || !strings.HasSuffix(hn, ".png") {
		t.Errorf("HashName = %s", hn)
	}
	if photos := c.FormFiles("photos"); len(photos) != 2 || photos[1].ClientName() != "b.png" {
		t.Errorf("FormFiles(photos) = %d", len(photos))
	}
	if docs := c.FormFiles("docs"); len(docs) != 2 || docs[0].ClientName() != "first.png" {
		t.Error("indexed files must come in index order")
	}
	if nested, err := c.FormFile("user.doc"); err != nil || nested.ClientName() != "d.png" {
		t.Errorf("nested file: %v", err)
	}
	if _, err := c.FormFile("nope"); !stderrors.Is(err, ErrNoFile) {
		t.Errorf("missing file err = %v", err)
	}
	if !c.HasFile("avatar") || c.HasFile("nope") || !c.Has("avatar") || !c.Filled("photos") {
		t.Error("HasFile/Has/Filled for files wrong")
	}
	all := c.All()
	if _, ok := all["avatar"].(*UploadedFile); !ok {
		t.Errorf("All must include files: %v", all)
	}
	user := all["user"].(map[string]any)
	if user["city"] != "Cairo" || user["doc"] == nil {
		t.Errorf("All must merge nested input and files: %v", user)
	}

	dir := filepath.Join(t.TempDir(), "uploads")
	path, err := f.Store(dir)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != png {
		t.Error("stored content differs")
	}
	if p, err := f.StoreAs(dir, "named.png"); err != nil || filepath.Base(p) != "named.png" {
		t.Errorf("StoreAs = %s, %v", p, err)
	}
	for _, bad := range []string{"", "../x", "a/b", "..", "."} {
		if _, err := f.StoreAs(dir, bad); err == nil {
			t.Errorf("StoreAs(%q) should fail", bad)
		}
	}
	blocker := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(blocker, nil, 0o644)
	if _, err := f.StoreAs(filepath.Join(blocker, "sub"), "x.png"); err == nil {
		t.Error("StoreAs under a file should fail")
	}
}

func TestUploadEdgeCases(t *testing.T) {
	// Source: HttpRequestTest::testInputWithEmptyFilename, testMultipleFileUploadWithEmptyValue
	text := multipartReq(t, nil, map[string][]string{"doc": {"notes.weird"}}, "hello world")
	c, _ := newCtx(t, text)
	f, err := c.FormFile("doc")
	if err != nil {
		t.Fatal(err)
	}
	if f.MimeType() != "text/plain" || f.Extension() != "txt" {
		t.Errorf("text upload: %s %s", f.MimeType(), f.Extension())
	}
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()

	bin := multipartReq(t, nil, map[string][]string{"blob": {"data.bin"}}, "\x00\x01\x02\x03")
	b, _ := newCtx(t, bin)
	bf, _ := b.FormFile("blob")
	if bf.MimeType() != "application/octet-stream" || bf.Extension() != "bin" {
		t.Errorf("binary upload: %s %s", bf.MimeType(), bf.Extension())
	}
	noExt := NewUploadedFile(&multipart.FileHeader{Filename: "x"})
	if noExt.MimeType() != "application/octet-stream" || noExt.Extension() != "" || len(noExt.HashName()) != 40 {
		t.Error("unopenable header should fall back to octet-stream")
	}
	if _, err := noExt.Store(t.TempDir()); err == nil {
		t.Error("Store of unopenable file should fail")
	}

	empty := multipartReq(t, nil, map[string][]string{"f": {"empty.txt"}}, "")
	e, _ := newCtx(t, empty)
	if e.HasFile("f") {
		t.Error("empty upload must not count for HasFile")
	}

	broken := req("POST", "/", strings.NewReader("--x\r\nbroken"), "Content-Type", "multipart/form-data; boundary=x")
	bc, _ := newCtx(t, broken)
	if _, err := bc.FormFile("f"); errors.StatusOf(err) != 400 {
		t.Errorf("broken multipart = %v", err)
	}

	plain, _ := newCtx(t, req("GET", "/", nil))
	if plain.FormFiles("x") != nil && len(plain.FormFiles("x")) != 0 {
		t.Error("no files expected")
	}

	// Temp files of large uploads are removed on release.
	old := SetDefaultMaxMemory(1)
	t.Cleanup(func() { SetDefaultMaxMemory(old) })
	big := multipartReq(t, nil, map[string][]string{"f": {"big.txt"}}, strings.Repeat("x", 4096))
	bigCtx := acquireCtx(newRecorder(), big)
	if !bigCtx.HasFile("f") {
		t.Fatal("big upload missing")
	}
	var tmp string
	for _, hs := range bigCtx.state.form.File {
		for _, h := range hs {
			if file, err := h.Open(); err == nil {
				if osf, ok := file.(*os.File); ok {
					tmp = osf.Name()
				}
				_ = file.Close()
			}
		}
	}
	releaseCtx(bigCtx)
	if tmp != "" {
		if _, err := os.Stat(tmp); !os.IsNotExist(err) {
			t.Errorf("temp file %s not removed", tmp)
		}
	}
}

func TestSetInputOptionsReparsesMultipart(t *testing.T) {
	c, _ := newCtx(t, multipartReq(t, map[string]string{"a": " x "}, nil, ""))
	_ = c.Input("a")
	c.SetInputOptions(InputOptions{Trim: true})
	if c.Input("a") != "x" {
		t.Errorf("multipart re-parse: %q", c.Input("a"))
	}
}

func TestFinishRunsBeforeHeaderHooksForEmptyResponses(t *testing.T) {
	rec := stdhttptest.NewRecorder()
	c := acquireCtx(rec, stdhttptest.NewRequest("GET", "/", nil))
	defer releaseCtx(c)
	ran := 0
	c.W.BeforeWriteHeader(func() { ran++; c.W.Header().Set("X-Hook", "1") })
	c.AfterResponse(func(*Ctx) { ran += 10 })
	finish(c)
	finish(c) // idempotent: every hook runs once
	if rec.Code != 200 || rec.Header().Get("X-Hook") != "1" || ran != 11 {
		t.Errorf("code=%d hook=%q ran=%d", rec.Code, rec.Header().Get("X-Hook"), ran)
	}
}

func TestBeforeHeaderHookCanReplaceTheStatus(t *testing.T) {
	rec := stdhttptest.NewRecorder()
	c := acquireCtx(rec, stdhttptest.NewRequest("PUT", "/", nil))
	defer releaseCtx(c)
	c.W.SetStatus(500) // outside a hook: nothing
	c.W.BeforeWriteHeader(func() {
		if c.W.Status() == 302 {
			c.W.SetStatus(303)
		}
	})
	_ = c.Redirect(302, "/next")
	c.W.SetStatus(500) // after the headers: nothing
	if rec.Code != 303 || c.W.Status() != 303 {
		t.Errorf("sent %d, recorded %d, want 303", rec.Code, c.W.Status())
	}
}

func TestReleasedCtxIsACanceledContext(t *testing.T) {
	c := acquireCtx(newRecorder(), stdhttptest.NewRequest("GET", "/", nil))
	releaseCtx(c)
	if c.Err() == nil {
		t.Error("Err() = nil after release, want context.Canceled")
	}
	select {
	case <-c.Done():
	default:
		t.Error("Done() is open after release")
	}
	if c.Value("k") != nil {
		t.Error("Value() is not nil after release")
	}
}

func TestFromContext(t *testing.T) {
	c := acquireCtx(newRecorder(), stdhttptest.NewRequest("GET", "/", nil))
	defer releaseCtx(c)
	type key struct{}
	if FromContext(c) != c || FromContext(context.WithValue(c, key{}, 1)) != c {
		t.Error("FromContext should find the Ctx it is given or derives from")
	}
	if FromContext(c.Context()) != nil || FromContext(context.Background()) != nil {
		t.Error("FromContext should be nil for a context that does not come from a Ctx")
	}
}

// The database layer hands database/sql a request's own context, through
// Ctx.Context, because the Ctx is pooled and reset when the request ends.
func TestCtxContextIsTheRequestContext(t *testing.T) {
	type key struct{}
	r := stdhttptest.NewRequest("GET", "/", nil)
	r = r.WithContext(context.WithValue(r.Context(), key{}, "v"))
	c := acquireCtx(newRecorder(), r)
	got := c.Context()
	releaseCtx(c)
	if got != r.Context() || got.Value(key{}) != "v" {
		t.Error("Ctx.Context is not the request's context")
	}
}
