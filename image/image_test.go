package image

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/samehelhawary/golara-framework/support/str"
)

func newTestImage(t *testing.T) *Image {
	return NewManager(Options{}).FromBytes(fakeJPEG(t, 10, 10))
}

func steps(i *Image) []Transformation { return i.Pipeline().Transformations }

func TestBuilderReturnsNewInstances(t *testing.T) {
	// Source: ImageTest::test_cover_returns_new_instance … test_using_returns_new_instance,
	// test_original_is_not_mutated
	img := newTestImage(t)
	builders := map[string]func(*Image) *Image{
		"cover":     func(i *Image) *Image { return i.Cover(10, 10) },
		"scale":     func(i *Image) *Image { return i.Scale(10, 10) },
		"contain":   func(i *Image) *Image { return i.Contain(10, 10) },
		"crop":      func(i *Image) *Image { return i.Crop(10, 10, 0, 0) },
		"resize":    func(i *Image) *Image { return i.Resize(10, 10) },
		"rotate":    func(i *Image) *Image { return i.Rotate(90) },
		"orient":    func(i *Image) *Image { return i.Orient() },
		"blur":      func(i *Image) *Image { return i.Blur() },
		"grayscale": func(i *Image) *Image { return i.Grayscale() },
		"sharpen":   func(i *Image) *Image { return i.Sharpen() },
		"flipV":     func(i *Image) *Image { return i.FlipVertically() },
		"flipH":     func(i *Image) *Image { return i.FlipHorizontally() },
		"optimize":  func(i *Image) *Image { return i.Optimize() },
		"quality":   func(i *Image) *Image { return i.Quality(50) },
		"webp":      func(i *Image) *Image { return i.ToWebp() },
		"jpg":       func(i *Image) *Image { return i.ToJpg() },
		"png":       func(i *Image) *Image { return i.ToPng() },
		"gif":       func(i *Image) *Image { return i.ToGif() },
		"avif":      func(i *Image) *Image { return i.ToAvif() },
		"heic":      func(i *Image) *Image { return i.ToHeic() },
		"jxl":       func(i *Image) *Image { return i.ToJxl() },
		"bmp":       func(i *Image) *Image { return i.ToBmp() },
		"using":     func(i *Image) *Image { return i.Using("vips") },
	}
	for name, b := range builders {
		if got := b(img); got == img {
			t.Errorf("%s returned the receiver", name)
		}
	}
	if img.Pipeline().HasChanges() || img.DriverName() != "" {
		t.Errorf("original mutated: %+v", img.Pipeline())
	}
}

func TestChainedOperationsAccumulate(t *testing.T) {
	// Source: ImageTest::test_chained_operations_accumulate, test_multiple_operations_chained
	img := newTestImage(t).Cover(100, 100).Blur(3).Grayscale().ToWebp().Quality(80)
	p := img.Pipeline()
	want := []Transformation{Cover{100, 100}, Blur{3}, Grayscale{}}
	if len(p.Transformations) != 3 {
		t.Fatalf("steps = %v", p.Transformations)
	}
	for k, w := range want {
		if p.Transformations[k] != w {
			t.Errorf("step %d = %#v, want %#v", k, p.Transformations[k], w)
		}
	}
	if p.Output != (Output{WebP, 80}) {
		t.Errorf("output = %+v", p.Output)
	}
}

func TestVariantsAreIndependent(t *testing.T) {
	// Source: ImageTest::test_variants_from_same_source_are_independent, test_three_variants_from_same_source
	base := newTestImage(t)
	a, b, c := base.Cover(10, 10), base.Scale(20, 20), base.ToPng()
	if len(steps(a)) != 1 || len(steps(b)) != 1 || len(steps(c)) != 0 || c.Pipeline().Output.Format != PNG {
		t.Errorf("variants share state: %v %v %v", steps(a), steps(b), c.Pipeline())
	}
	if _, ok := steps(a)[0].(Cover); !ok {
		t.Error("cover variant lost its step")
	}
	// Source: test_scale_does_not_set_cover, test_cover_does_not_set_scale
	if _, ok := steps(b)[0].(Scale); !ok {
		t.Error("scale variant has the wrong step")
	}
}

func TestArgumentsAndDefaults(t *testing.T) {
	img := newTestImage(t)
	cases := []struct {
		name string
		got  Transformation
		want Transformation
	}{
		// Source: test_cover_sets_both_dimensions
		{"cover", steps(img.Cover(300, 200))[0], Cover{300, 200}},
		{"cover clamps", steps(img.Cover(0, -1))[0], Cover{1, 1}},
		// Source: test_contain_sets_dimensions_and_background, test_contain_sets_dominant_background
		{"contain", steps(img.Contain(300, 200, "#ff0000"))[0], Contain{300, 200, "#ff0000"}},
		{"contain dominant", steps(img.Contain(300, 200, Dominant))[0], Contain{300, 200, "dominant"}},
		// Source: test_crop_sets_dimensions_and_position
		{"crop", steps(img.Crop(100, 50, 10, 20))[0], Crop{100, 50, 10, 20}},
		// Source: test_resize_sets_both_dimensions, _width_only, _height_only
		{"resize", steps(img.Resize(300, 200))[0], Resize{300, 200}},
		{"resize width", steps(img.Resize(300, 0))[0], Resize{300, 0}},
		{"resize height", steps(img.Resize(0, 200))[0], Resize{0, 200}},
		// Source: test_rotate_sets_angle_and_background, test_rotate_sets_dominant_background
		{"rotate", steps(img.Rotate(45, "#000"))[0], Rotate{45, "#000"}},
		{"rotate dominant", steps(img.Rotate(45, Dominant))[0], Rotate{45, "dominant"}},
		// Source: test_scale_sets_both_dimensions, _width_only, _height_only
		{"scale", steps(img.Scale(300, 200))[0], Scale{300, 200}},
		{"scale width", steps(img.Scale(300, 0))[0], Scale{300, 0}},
		{"scale height", steps(img.Scale(0, 200))[0], Scale{0, 200}},
		// Source: test_orient_sets_option
		{"orient", steps(img.Orient())[0], Orient{}},
		// Source: test_blur_has_default, test_sharpen_has_default, test_sharpen_sets_option
		{"blur default", steps(img.Blur())[0], Blur{5}},
		{"blur clamps", steps(img.Blur(500))[0], Blur{100}},
		{"blur zero", steps(img.Blur(0))[0], Blur{0}},
		{"sharpen default", steps(img.Sharpen())[0], Sharpen{10}},
		{"sharpen", steps(img.Sharpen(25))[0], Sharpen{25}},
		{"sharpen clamps", steps(img.Sharpen(-5))[0], Sharpen{0}},
		{"brightness", steps(img.Brightness(150))[0], Brightness{100}},
		{"contrast", steps(img.Contrast(-150))[0], Contrast{-100}},
		// Source: test_flip_vertically_sets_option, test_flip_horizontally_sets_option,
		// test_flip_alias_sets_vertical_option, test_flop_alias_sets_horizontal_option
		{"flip vertically", steps(img.FlipVertically())[0], FlipVertically{}},
		{"flip horizontally", steps(img.FlipHorizontally())[0], FlipHorizontally{}},
		{"flip", steps(img.Flip())[0], FlipVertically{}},
		{"flop", steps(img.Flop())[0], FlipHorizontally{}},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %#v, want %#v", c.name, c.got, c.want)
		}
	}
	// Source: test_flip_vertically_and_horizontally_together
	if s := steps(img.FlipVertically().FlipHorizontally()); len(s) != 2 {
		t.Errorf("flips = %v", s)
	}
	// Source: test_later_operation_overrides_earlier (both recorded, applied in order)
	if s := steps(img.Cover(10, 10).Cover(20, 20)); s[len(s)-1] != (Cover{20, 20}) {
		t.Errorf("later cover = %v", s)
	}
}

func TestDimensionRequired(t *testing.T) {
	// Source: ImageTest::test_resize_requires_at_least_one_dimension, test_scale_requires_at_least_one_dimension
	for name, img := range map[string]*Image{
		"resize": newTestImage(t).Resize(0, 0),
		"scale":  newTestImage(t).Scale(0, -3),
	} {
		if !errors.Is(img.Err(), ErrInvalidArgument) {
			t.Errorf("%s err = %v", name, img.Err())
		}
		if _, err := img.ToBytes(ctx); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s ToBytes err = %v", name, err)
		}
		// The error survives later builder calls.
		if _, err := img.Grayscale().ToBytes(ctx); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s chained err = %v", name, err)
		}
	}
}

func TestOutputOptions(t *testing.T) {
	img := newTestImage(t)
	cases := []struct {
		name string
		got  Output
		want Output
	}{
		// Source: test_optimize_has_defaults, test_optimize_sets_both_format_and_quality
		{"optimize", img.Optimize().Pipeline().Output, Output{WebP, 70}},
		{"optimize png", img.Optimize(PNG).Pipeline().Output, Output{PNG, 70}},
		{"optimize gif", img.Optimize(GIF).Pipeline().Output, Output{GIF, 70}},
		{"optimize avif", img.Optimize(AVIF).Pipeline().Output, Output{AVIF, 70}},
		{"optimize heic", img.Optimize(HEIC).Pipeline().Output, Output{HEIC, 70}},
		{"optimize jxl", img.Optimize(JXL).Pipeline().Output, Output{JXL, 70}},
		// Source: test_optimize_normalizes_heif_to_heic, test_optimize_allows_jpeg_spelling
		{"heif", img.Optimize(HEIF).Pipeline().Output, Output{HEIC, 70}},
		{"jpeg", img.Optimize(JPEG).Pipeline().Output, Output{JPEG, 70}},
		// Source: test_quality_sets_option, test_to_*_sets_format, test_to_jpeg_is_alias_for_to_jpg
		{"quality", img.Quality(55).Pipeline().Output, Output{"", 55}},
		{"quality clamps", img.Quality(0).Pipeline().Output, Output{"", 1}},
		{"quality clamps high", img.Quality(500).Pipeline().Output, Output{"", 100}},
		{"webp", img.ToWebp().Pipeline().Output, Output{WebP, 0}},
		{"jpg", img.ToJpg().Pipeline().Output, Output{JPG, 0}},
		{"jpeg", img.ToJpeg().Pipeline().Output, Output{JPG, 0}},
		{"png", img.ToPng().Pipeline().Output, Output{PNG, 0}},
		{"gif", img.ToGif().Pipeline().Output, Output{GIF, 0}},
		{"avif", img.ToAvif().Pipeline().Output, Output{AVIF, 0}},
		{"heic", img.ToHeic().Pipeline().Output, Output{HEIC, 0}},
		{"jxl", img.ToJxl().Pipeline().Output, Output{JXL, 0}},
		{"bmp", img.ToBmp().Pipeline().Output, Output{BMP, 0}},
		// Source: test_quality_survives_format_conversion, test_format_and_quality_can_be_set_separately
		{"quality then format", img.Quality(40).ToPng().Pipeline().Output, Output{PNG, 40}},
		{"format then quality", img.ToGif().Quality(40).Pipeline().Output, Output{GIF, 40}},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %+v, want %+v", c.name, c.got, c.want)
		}
	}
	// Source: test_optimize_throws_for_unsupported_format, test_optimize_throws_for_jpg_with_wrong_spelling
	for _, f := range []Format{"tiff", "jpgg"} {
		if _, err := img.Optimize(f).ToBytes(ctx); !errors.Is(err, ErrUnsupportedFormat) || !strings.Contains(err.Error(), "["+string(f)+"]") {
			t.Errorf("%s err = %v", f, err)
		}
	}
	// Source: test_has_changes_with_only_quality_set, test_image_pipeline_has_no_changes_by_default,
	// test_image_pipeline_has_changes_with_zero_blur / _sharpen, test_image_output_options_default_quality_constant
	if img.Pipeline().HasChanges() || !img.Quality(1).Pipeline().HasChanges() ||
		!img.Blur(0).Pipeline().HasChanges() || !img.Sharpen(0).Pipeline().HasChanges() {
		t.Error("HasChanges is wrong")
	}
	if DefaultQuality != 70 || (Output{}).QualityOrDefault() != 70 || (Output{Quality: 5}).QualityOrDefault() != 5 {
		t.Error("default quality")
	}
}

func TestToBytes(t *testing.T) {
	src := fakeJPEG(t, 10, 10)
	m := NewManager(Options{})
	// Source: test_to_bytes_without_operations_returns_original
	b, err := m.FromBytes(src).ToBytes(ctx)
	if err != nil || string(b) != string(src) {
		t.Fatalf("unchanged image: %v", err)
	}
	// Source: test_to_bytes_returns_same_result_on_multiple_calls, test_to_bytes_is_idempotent
	img := m.FromBytes(src).Cover(5, 5)
	b1, err1 := img.ToBytes(ctx)
	b2, err2 := img.ToBytes(ctx)
	if err1 != nil || err2 != nil || &b1[0] != &b2[0] {
		t.Fatalf("not cached: %v %v", err1, err2)
	}
	if w, h, _ := dims(t, b1); w != 5 || h != 5 {
		t.Errorf("size = %dx%d", w, h)
	}
}

func TestLazySource(t *testing.T) {
	// Source: ImageTest::test_to_bytes_with_closure, test_closure_is_not_called_until_to_bytes;
	// ImageManagerTest::test_from_stream_contents_are_only_read_once,
	// test_from_stream_contents_are_shared_between_clones
	var calls atomic.Int32
	src := fakeJPEG(t, 20, 20)
	m := NewManager(Options{})
	img := newImage(m, &source{load: func(_ context.Context) ([]byte, error) {
		calls.Add(1)
		return src, nil
	}}, nil)
	a, b := img.Cover(5, 5), img.Scale(10, 10)
	if calls.Load() != 0 {
		t.Fatal("loaded eagerly")
	}
	for _, v := range []*Image{a, b, img} {
		if _, err := v.ToBytes(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("loads = %d", calls.Load())
	}
	// Source: ImageManagerTest::test_lazy_contents_are_not_shared_between_different_images
	other := newImage(m, &source{load: func(context.Context) ([]byte, error) { return fakeJPEG(t, 3, 3), nil }}, nil)
	if w, _, _ := other.Dimensions(ctx); w != 3 {
		t.Errorf("other width = %d", w)
	}
}

func TestFailedLoadIsRetried(t *testing.T) {
	var calls int
	img := newImage(NewManager(Options{}), &source{load: func(context.Context) ([]byte, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("temporary")
		}
		return fakeJPEG(t, 4, 4), nil
	}}, nil)
	if _, err := img.ToBytes(ctx); err == nil {
		t.Fatal("first load succeeded")
	}
	if _, err := img.ToBytes(ctx); err != nil || calls != 2 {
		t.Fatalf("retry: %v, calls %d", err, calls)
	}
}

func TestBranchingAfterToBytes(t *testing.T) {
	// Source: Integration ImageTest::test_branching_after_to_bytes_does_not_reapply_stale_transformations,
	// ImageTest::test_clone_resets_processed_flag
	img := NewManager(Options{}).FromBytes(fakeJPEG(t, 400, 200)).Crop(200, 100, 0, 0)
	if _, err := img.ToBytes(ctx); err != nil {
		t.Fatal(err)
	}
	next := img.Crop(50, 50, 100, 30)
	if s := steps(next); len(s) != 1 || s[0] != (Crop{50, 50, 100, 30}) {
		t.Fatalf("branch pipeline = %v", s)
	}
	b, err := next.ToBytes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if w, h, _ := dims(t, b); w != 50 || h != 50 {
		t.Errorf("size = %dx%d", w, h)
	}
}

func TestMetadata(t *testing.T) {
	img := NewManager(Options{}).FromBytes(fakeJPEG(t, 12, 7))
	// Source: test_mime_type_detects_jpeg, test_extension_returns_jpg_for_jpeg
	if mt, _ := img.MimeType(ctx); mt != "image/jpeg" {
		t.Errorf("mime = %s", mt)
	}
	if ext, _ := img.Extension(ctx); ext != "jpg" {
		t.Errorf("ext = %s", ext)
	}
	// Source: test_dimensions_returns_width_and_height, test_width_returns_int, test_height_returns_int
	if w, h, err := img.Dimensions(ctx); w != 12 || h != 7 || err != nil {
		t.Errorf("dims = %dx%d %v", w, h, err)
	}
	if w, _ := img.Width(ctx); w != 12 {
		t.Errorf("width = %d", w)
	}
	if h, _ := img.Height(ctx); h != 7 {
		t.Errorf("height = %d", h)
	}
	// Source: Integration test_mime_type_after_format_conversion, test_extension_after_format_conversion,
	// test_hash_name_changes_extension_after_format_conversion
	png := img.ToPng()
	if mt, _ := png.MimeType(ctx); mt != "image/png" {
		t.Errorf("png mime = %s", mt)
	}
	if n, _ := png.HashName(ctx); !strings.HasSuffix(n, ".png") {
		t.Errorf("png hash name = %s", n)
	}
	// Source: test_dimensions_throws_when_dimensions_cannot_be_determined, test_extension_returns_bin_for_unknown_mime
	bad := NewManager(Options{}).FromBytes([]byte("not an image"))
	if _, _, err := bad.Dimensions(ctx); !errors.Is(err, ErrNoDimensions) {
		t.Errorf("bad dims err = %v", err)
	}
	if ext, _ := bad.Extension(ctx); ext != "bin" {
		t.Errorf("bad ext = %s", ext)
	}
	// Source: test_dimensions_on_tiny_image
	if w, h, _ := NewManager(Options{}).FromBytes(fakeJPEG(t, 1, 1)).Dimensions(ctx); w != 1 || h != 1 {
		t.Errorf("tiny = %dx%d", w, h)
	}
}

func TestDimensionsDefersToDriverForHEIC(t *testing.T) {
	// Source: ImageTest::test_dimensions_defers_to_the_driver_for_heic_images,
	// test_dimensions_falls_back_to_native_reader_when_the_driver_cannot_decode_heic
	heic := append([]byte("\x00\x00\x00\x18ftypheic"), make([]byte, 20)...)
	m := NewManager(Options{})
	m.Extend("fake", func() (Driver, error) { return &fakeDriver{w: 640, h: 480}, nil })
	m.SetDefaultDriver("fake")
	if w, h, err := m.FromBytes(heic).Dimensions(ctx); w != 640 || h != 480 || err != nil {
		t.Errorf("heic = %dx%d %v", w, h, err)
	}
	m.Extend("fake", func() (Driver, error) { return &fakeDriver{dimErr: errors.New("cannot decode")}, nil })
	if _, _, err := m.FromBytes(heic).Dimensions(ctx); !errors.Is(err, ErrNoDimensions) {
		t.Errorf("fallback err = %v", err)
	}
}

func TestHashName(t *testing.T) {
	str.FakeRandomStrings(t, strings.Repeat("a", 40), strings.Repeat("b", 40))
	img := newTestImage(t)
	// Source: test_hash_name_returns_name_with_extension, test_hash_name_with_path,
	// test_hash_name_is_consistent_on_same_instance
	n1, _ := img.HashName(ctx)
	n2, _ := img.HashName(ctx, "avatars")
	if n1 != strings.Repeat("a", 40)+".jpg" || n2 != "avatars/"+n1 {
		t.Errorf("names = %s %s", n1, n2)
	}
	// Source: test_clone_does_not_share_hash_name_cache
	if n3, _ := img.Grayscale().HashName(ctx); n3 == n1 {
		t.Errorf("clone shares hash name %s", n3)
	}
}

func TestEncodings(t *testing.T) {
	src := fakeJPEG(t, 5, 5)
	img := NewManager(Options{}).FromBytes(src)
	// Source: test_to_base64_returns_encoded_string, test_to_data_uri_returns_data_uri,
	// test_to_data_uri_contains_valid_base64, test_to_string_returns_data_uri, test_magic_to_string_returns_data_uri
	b64, _ := img.ToBase64(ctx)
	if b64 != base64.StdEncoding.EncodeToString(src) {
		t.Error("base64 differs")
	}
	uri, _ := img.ToDataURI(ctx)
	if uri != "data:image/jpeg;base64,"+b64 {
		t.Errorf("data uri = %.40s", uri)
	}
	var sb strings.Builder
	if err := img.Encode(ctx, &sb); err != nil || sb.String() != string(src) {
		t.Errorf("encode: %v", err)
	}
	// Source: test_serialization_throws_exception
	if _, err := json.Marshal(img); !errors.Is(err, ErrNotSerializable) {
		t.Errorf("marshal err = %v", err)
	}
	if uri, err := NewManager(Options{}).FromBytes(nil).Optimize("x").ToDataURI(ctx); uri != "" || err == nil {
		t.Error("ToDataURI of a failing image")
	}
	for _, f := range []func(context.Context) (string, error){img.Optimize("x").ToBase64, img.Optimize("x").ToDataURI, img.Optimize("x").MimeType, img.Optimize("x").Extension} {
		if _, err := f(ctx); err == nil {
			t.Error("error not returned")
		}
	}
	if err := img.Optimize("x").Encode(ctx, &sb); err == nil {
		t.Error("encode error not returned")
	}
}

func TestServeHTTP(t *testing.T) {
	// Source: ImageTest::test_to_response_returns_response_with_image_bytes,
	// test_to_response_sets_content_type_header
	src := fakeJPEG(t, 5, 5)
	img := NewManager(Options{}).FromBytes(src).ToPng()
	rec := httptest.NewRecorder()
	img.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || rec.Body.Len() == 0 {
		t.Errorf("response = %d %v %d", rec.Code, rec.Header(), rec.Body.Len())
	}
	rec = httptest.NewRecorder()
	img.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/", nil))
	if rec.Body.Len() != 0 || rec.Header().Get("Content-Length") == "" {
		t.Error("HEAD wrote a body")
	}
	rec = httptest.NewRecorder()
	img.Optimize("x").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != 500 {
		t.Errorf("failure code = %d", rec.Code)
	}
}

func TestFileAndConditionals(t *testing.T) {
	// Source: test_file_returns_uploaded_file_when_provided, test_file_returns_null_when_not_provided,
	// test_clone_preserves_uploaded_file, test_file_returns_null_for_non_upload
	u := &upload{data: fakeJPEG(t, 5, 5)}
	img := NewManager(Options{}).FromUpload(u)
	if img.File() != u || img.Cover(2, 2).File() != u || newTestImage(t).File() != nil {
		t.Error("file not kept")
	}
	// Source: Conditionable
	if s := steps(img.When(true, (*Image).Grayscale).Unless(true, (*Image).Orient)); len(s) != 1 {
		t.Errorf("conditionals = %v", s)
	}
	if s := steps(img.When(false, (*Image).Grayscale).Unless(false, (*Image).Orient)); len(s) != 1 || s[0] != (Orient{}) {
		t.Errorf("conditionals = %v", s)
	}
	// Source: test_using_sets_driver_string, test_using_gd_shortcut
	if img.Using("vips").DriverName() != "vips" {
		t.Error("using")
	}
}

func TestDriverErrorsAreWrapped(t *testing.T) {
	// Source: ImageTest::test_driver_exception_is_wrapped_in_image_exception, test_wrapped_exception_preserves_original
	boom := errors.New("boom")
	m := NewManager(Options{})
	m.Extend("fake", func() (Driver, error) { return &fakeDriver{err: boom}, nil })
	_, err := m.FromBytes(fakeJPEG(t, 2, 2)).Using("fake").Grayscale().ToBytes(ctx)
	var ie *Error
	if !errors.As(err, &ie) || !errors.Is(err, boom) || err.Error() != "image: failed to process image: boom" {
		t.Errorf("err = %v", err)
	}
	// The package's own errors are not wrapped again.
	m.Extend("fake", func() (Driver, error) { return &fakeDriver{err: ErrTooLarge}, nil })
	if _, err := m.FromBytes(fakeJPEG(t, 2, 2)).Using("fake").Grayscale().ToBytes(ctx); errors.As(err, &ie) || !errors.Is(err, ErrTooLarge) {
		t.Errorf("own err = %v", err)
	}
	// An unknown driver.
	if _, err := m.FromBytes(nil).Using("nope").Grayscale().ToBytes(ctx); err == nil || !strings.Contains(err.Error(), "driver [nope] is not supported") {
		t.Errorf("unknown driver err = %v", err)
	}
}

func TestStore(t *testing.T) {
	// Source: Integration ImageTest::test_store_saves_to_disk, test_store_as_saves_with_custom_name,
	// test_store_publicly_sets_visibility, test_store_publicly_as, test_store_with_empty_path,
	// test_store_with_default_disk, test_store_with_string_disk_option
	str.FakeRandomStrings(t, strings.Repeat("h", 40))
	disks := map[string]*memDisk{"": newMemDisk(), "s3": newMemDisk()}
	m := NewManager(Options{Disks: func(_ context.Context, name string) (Disk, error) {
		d, ok := disks[name]
		if !ok {
			return nil, errNotFound
		}
		return d, nil
	}})
	img := m.FromBytes(fakeJPEG(t, 50, 50)).Cover(10, 10)
	p, err := img.Store(ctx, "avatars")
	if err != nil || p != "avatars/"+strings.Repeat("h", 40)+".jpg" || disks[""].public[p] {
		t.Fatalf("store = %s %v", p, err)
	}
	if w, _, _ := dims(t, disks[""].files[p]); w != 10 {
		t.Errorf("stored width = %d", w)
	}
	if p, err := img.StorePublicly(ctx, "", "s3"); err != nil || !disks["s3"].public[p] || strings.Contains(p, "/") {
		t.Errorf("public = %s %v", p, err)
	}
	if p, err := img.StoreAs(ctx, "/a/b/", "x.jpg", "s3"); err != nil || p != "a/b/x.jpg" || disks["s3"].public[p] {
		t.Errorf("store as = %s %v", p, err)
	}
	if p, err := img.StorePubliclyAs(ctx, "", "y.jpg"); err != nil || p != "y.jpg" || !disks[""].public[p] {
		t.Errorf("public as = %s %v", p, err)
	}
	if _, err := img.StoreAs(ctx, "a", ""); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("empty name err = %v", err)
	}
	if _, err := img.StorePubliclyAs(ctx, "a", ""); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("empty name err = %v", err)
	}
	if _, err := img.Store(ctx, "a", "missing"); !errors.Is(err, errNotFound) {
		t.Errorf("missing disk err = %v", err)
	}
	if _, err := NewManager(Options{}).FromBytes(fakeJPEG(t, 2, 2)).Store(ctx, ""); !errors.Is(err, ErrNoDisks) {
		t.Errorf("no disks err = %v", err)
	}
	if _, err := img.Optimize("x").Store(ctx, ""); err == nil {
		t.Error("store of a failing image")
	}
	writeFail := NewManager(Options{Disks: func(context.Context, string) (Disk, error) { return failingDisk{}, nil }})
	if _, err := writeFail.FromBytes(fakeJPEG(t, 2, 2)).StoreAs(ctx, "", "a.jpg"); err == nil {
		t.Error("write failure not returned")
	}
}

type failingDisk struct{}

func (failingDisk) Get(context.Context, string) ([]byte, error) { return nil, errNotFound }
func (failingDisk) Write(context.Context, string, []byte, bool) error {
	return errors.New("disk full")
}

// fakeDriver records calls.
type fakeDriver struct {
	Handlers
	w, h   int
	err    error
	dimErr error
}

func (d *fakeDriver) Process(_ context.Context, b []byte, _ Pipeline) ([]byte, error) {
	return b, d.err
}

func (d *fakeDriver) Dimensions(context.Context, []byte) (int, int, error) {
	return d.w, d.h, d.dimErr
}

func (d *fakeDriver) DominantColor(context.Context, []byte) (string, error) {
	return "#123456", d.err
}
