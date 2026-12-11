package image

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	stdimage "image"
	"image/color"
	"image/gif"
	"os"
	"strings"
	"testing"

	"github.com/disintegration/imaging"
	"golang.org/x/image/bmp"
)

func process(t *testing.T, contents []byte, p Pipeline) []byte {
	t.Helper()
	out, err := NewPure(PureOptions{}).Process(ctx, contents, p)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func pipe(ts ...Transformation) Pipeline { return Pipeline{Transformations: ts} }

func TestPureGeometry(t *testing.T) {
	cases := []struct {
		name         string
		w, h         int
		step         Transformation
		wantW, wantH int
	}{
		// Source: GdDriverTest::test_processes_cover
		{"cover", 200, 200, Cover{100, 50}, 100, 50},
		// Source: test_processes_contain
		{"contain", 400, 200, Contain{200, 200, "#ffffff"}, 200, 200},
		{"contain upscales into the box", 50, 25, Contain{200, 200, ""}, 200, 200},
		// Source: test_processes_crop
		{"crop", 400, 200, Crop{100, 50, 10, 20}, 100, 50},
		{"crop past the edge", 40, 40, Crop{30, 30, 30, 30}, 30, 30},
		// Source: test_processes_resize
		{"resize", 400, 200, Resize{200, 200}, 200, 200},
		{"resize width only keeps height", 400, 200, Resize{100, 0}, 100, 200},
		{"resize height only keeps width", 400, 200, Resize{0, 50}, 400, 50},
		// Source: test_processes_rotate
		{"rotate", 100, 50, Rotate{90, ""}, 50, 100},
		{"rotate 180", 100, 50, Rotate{180, ""}, 100, 50},
		// Source: test_processes_scale, _width_only, _height_only, test_scale_does_not_upscale
		{"scale", 400, 200, Scale{200, 200}, 200, 100},
		{"scale width", 400, 200, Scale{200, 0}, 200, 100},
		{"scale height", 400, 200, Scale{0, 100}, 200, 100},
		{"scale no upscale", 100, 80, Scale{800, 600}, 100, 80},
		// Source: test_processes_orient (no EXIF: unchanged)
		{"orient", 100, 100, Orient{}, 100, 100},
		// Source: test_processes_flip_vertically, test_processes_flip_horizontally
		{"flip v", 100, 60, FlipVertically{}, 100, 60},
		{"flip h", 100, 60, FlipHorizontally{}, 100, 60},
		{"grayscale", 30, 20, Grayscale{}, 30, 20},
		{"brightness", 30, 20, Brightness{20}, 30, 20},
		{"contrast", 30, 20, Contrast{-20}, 30, 20},
	}
	for _, c := range cases {
		out := process(t, fakeJPEG(t, c.w, c.h), pipe(c.step))
		if w, h, _ := dims(t, out); w != c.wantW || h != c.wantH {
			t.Errorf("%s: %dx%d, want %dx%d", c.name, w, h, c.wantW, c.wantH)
		}
	}
}

func TestPureFilters(t *testing.T) {
	// Source: GdDriverTest::test_processes_blur, test_processes_grayscale, test_processes_sharpen
	src := fakeJPEG(t, 100, 100)
	plain := process(t, src, Pipeline{})
	for _, s := range []Transformation{Blur{10}, Grayscale{}, Sharpen{10}} {
		out := process(t, src, pipe(s))
		if bytes.Equal(out, plain) {
			t.Errorf("%s changed nothing", s.TransformationName())
		}
	}
	for _, s := range []Transformation{Blur{0}, Sharpen{0}} {
		if !bytes.Equal(process(t, src, pipe(s)), plain) {
			t.Errorf("%s with amount 0 changed the image", s.TransformationName())
		}
	}
	// Grayscale pixels have equal channels.
	g := imaging.Clone(decode(t, process(t, solidPNG(t, color.NRGBA{200, 30, 90, 255}, 4, 4), Pipeline{Transformations: []Transformation{Grayscale{}}, Output: Output{Format: PNG}})))
	if g.Pix[0] != g.Pix[1] || g.Pix[1] != g.Pix[2] {
		t.Errorf("not gray: %v", g.Pix[:4])
	}
}

func TestPureFlipMovesPixels(t *testing.T) {
	src := quadrantJPEG(t, 40, 20, 0, nil)
	if c := corner(t, process(t, src, pipe(FlipHorizontally{}))); c != "top-right" {
		t.Errorf("flop red at %s", c)
	}
	if c := corner(t, process(t, src, pipe(FlipVertically{}))); c != "bottom-left" {
		t.Errorf("flip red at %s", c)
	}
	// Rotate is clockwise, as in the source.
	if c := corner(t, process(t, src, pipe(Rotate{90, ""}))); c != "top-right" {
		t.Errorf("rotate 90 red at %s", c)
	}
}

// corner reports which quadrant of the image is red.
func corner(t *testing.T, b []byte) string {
	t.Helper()
	img := decode(t, b)
	bd := img.Bounds()
	points := map[string]stdimage.Point{
		"top-left":     {bd.Dx() / 4, bd.Dy() / 4},
		"top-right":    {bd.Dx() * 3 / 4, bd.Dy() / 4},
		"bottom-left":  {bd.Dx() / 4, bd.Dy() * 3 / 4},
		"bottom-right": {bd.Dx() * 3 / 4, bd.Dy() * 3 / 4},
	}
	found := ""
	for name, p := range points {
		r, _, b, _ := img.At(p.X, p.Y).RGBA()
		if r>>8 > 200 && b>>8 < 60 {
			if found != "" {
				return "several"
			}
			found = name
		}
	}
	return found
}

func TestPureOrientAllExifValues(t *testing.T) {
	// Source: GdDriverTest::test_processes_orient; orientations 1–8 in both byte orders.
	want := map[int]struct {
		w, h   int
		corner string
	}{
		1: {40, 20, "top-left"},
		2: {40, 20, "top-right"},
		3: {40, 20, "bottom-right"},
		4: {40, 20, "bottom-left"},
		5: {20, 40, "top-left"},
		6: {20, 40, "top-right"},
		7: {20, 40, "bottom-right"},
		8: {20, 40, "bottom-left"},
	}
	for _, bo := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
		for o, w := range want {
			out := process(t, quadrantJPEG(t, 40, 20, o, bo), pipe(Orient{}))
			gw, gh, _ := dims(t, out)
			if gw != w.w || gh != w.h {
				t.Errorf("orientation %d (%v): %dx%d, want %dx%d", o, bo, gw, gh, w.w, w.h)
			}
			if c := corner(t, out); c != w.corner {
				t.Errorf("orientation %d (%v): red at %s, want %s", o, bo, c, w.corner)
			}
		}
	}
	// Without Orient, the EXIF orientation is ignored.
	if w, _, _ := dims(t, process(t, quadrantJPEG(t, 40, 20, 6, binary.BigEndian), pipe(Grayscale{}))); w != 40 {
		t.Error("orientation applied without Orient")
	}
}

func TestPureFormats(t *testing.T) {
	src := fakeJPEG(t, 30, 20)
	cases := []struct {
		f    Format
		name string
	}{
		// Source: test_processes_optimize_to_jpeg, _png, _gif, _bmp
		{JPG, "jpeg"}, {JPEG, "jpeg"}, {PNG, "png"}, {GIF, "gif"}, {BMP, "bmp"},
	}
	for _, c := range cases {
		out := process(t, src, Pipeline{Output: Output{Format: c.f}})
		w, h, name := dims(t, out)
		// Source: test_format_conversion_preserves_dimensions
		if name != c.name || w != 30 || h != 20 {
			t.Errorf("%s: %s %dx%d", c.f, name, w, h)
		}
		// Re-encoding the output keeps its format.
		again := process(t, out, Pipeline{Transformations: []Transformation{Grayscale{}}})
		if _, _, n := dims(t, again); n != c.name {
			t.Errorf("%s re-encoded as %s", c.f, n)
		}
	}
	// Source: test_processes_optimize_to_webp, _avif (the pure driver cannot encode them)
	for _, f := range []Format{WebP, AVIF, HEIC, JXL} {
		if _, err := NewPure(PureOptions{}).Process(ctx, src, Pipeline{Output: Output{Format: f}}); !errors.Is(err, ErrUnsupportedFormat) || !strings.Contains(err.Error(), "contrib/vips") {
			t.Errorf("%s err = %v", f, err)
		}
	}
	// Source: test_returns_image_without_options, test_quality_preserves_dimensions
	if w, h, n := dims(t, process(t, src, Pipeline{Output: Output{Quality: 50}})); w != 30 || h != 20 || n != "jpeg" {
		t.Errorf("quality only: %s %dx%d", n, w, h)
	}
	// Source: test_quality_affects_file_size
	low := process(t, fakeJPEG(t, 100, 100), Pipeline{Output: Output{JPG, 1}})
	high := process(t, fakeJPEG(t, 100, 100), Pipeline{Output: Output{JPG, 100}})
	if len(low) >= len(high) {
		t.Errorf("low %d >= high %d", len(low), len(high))
	}
}

func TestPureDecodesOtherInputs(t *testing.T) {
	// GIF, BMP and WebP inputs decode; a GIF keeps its first frame.
	var g, b bytes.Buffer
	img := decode(t, fakeJPEG(t, 8, 6))
	if err := gif.Encode(&g, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := bmp.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string][]byte{"gif": g.Bytes(), "bmp": b.Bytes(), "webp": tinyWebP} {
		out := process(t, in, Pipeline{Transformations: []Transformation{Scale{4, 0}}, Output: Output{Format: PNG}})
		if name != "webp" {
			out = process(t, in, pipe(Scale{4, 0}))
		} else {
			name = "png"
		}
		if w, _, n := dims(t, out); w != 4 || n != name {
			t.Errorf("%s: %s width %d", name, n, w)
		}
	}
	// WebP input without an output format cannot be re-encoded by the pure driver.
	if _, err := NewPure(PureOptions{}).Process(ctx, tinyWebP, Pipeline{}); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("webp re-encode err = %v", err)
	}
}

func TestPureRejectsBadInput(t *testing.T) {
	// Source: GdDriverTest::test_throws_for_unsupported_input_format
	_, err := NewPure(PureOptions{}).Process(ctx, []byte("not-an-image"), Pipeline{})
	if !errors.Is(err, ErrUnsupportedFormat) || !strings.Contains(err.Error(), "[text/plain]") {
		t.Errorf("err = %v", err)
	}
	// Source: GdDriverTest::test_processes_avif_input (the pure driver cannot decode AVIF)
	avif := append([]byte("\x00\x00\x00\x1cftypavif"), make([]byte, 20)...)
	if _, err := NewPure(PureOptions{}).Process(ctx, avif, Pipeline{}); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("avif err = %v", err)
	}
	// A truncated JPEG.
	if _, err := NewPure(PureOptions{}).Process(ctx, fakeJPEG(t, 20, 20)[:300], Pipeline{}); err == nil {
		t.Error("truncated jpeg decoded")
	}
	// A bad background colour.
	if _, err := NewPure(PureOptions{}).Process(ctx, fakeJPEG(t, 5, 5), pipe(Contain{5, 5, "#zzz"})); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("bad colour err = %v", err)
	}
	if _, err := NewPure(PureOptions{}).Process(ctx, fakeJPEG(t, 5, 5), pipe(Rotate{10, "nope"})); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("bad colour err = %v", err)
	}
}

func TestPureMaxPixels(t *testing.T) {
	src := fakeJPEG(t, 100, 100)
	if _, err := NewPure(PureOptions{MaxPixels: 9_999}).Process(ctx, src, Pipeline{}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("err = %v", err)
	}
	if _, err := NewPure(PureOptions{MaxPixels: 10_000}).Process(ctx, src, Pipeline{}); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	if _, err := NewPure(PureOptions{MaxPixels: -1}).Process(ctx, src, Pipeline{}); err != nil {
		t.Errorf("disabled: %v", err)
	}
	// The check uses only the header: a huge declared size is refused
	// without decoding pixels.
	huge := pngHeader(100_000, 100_000)
	if _, err := NewPure(PureOptions{}).Process(ctx, huge, Pipeline{}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("bomb err = %v", err)
	}
	m := NewManager(Options{MaxPixels: 100})
	if _, err := m.FromBytes(src).Grayscale().ToBytes(ctx); !errors.Is(err, ErrTooLarge) {
		t.Errorf("manager option err = %v", err)
	}
}

// pngHeader is a PNG signature and IHDR declaring w × h, with no data.
func pngHeader(w, h uint32) []byte {
	chunk := []byte("IHDR")
	chunk = binary.BigEndian.AppendUint32(chunk, w)
	chunk = binary.BigEndian.AppendUint32(chunk, h)
	chunk = append(chunk, 8, 6, 0, 0, 0)
	b := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0d")
	b = append(b, chunk...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(chunk))
}

func TestPureDominantColor(t *testing.T) {
	d := NewPure(PureOptions{})
	// Source: GdDriverTest::test_dominant_color_returns_hex_for_solid_image
	if c, err := d.DominantColor(ctx, solidPNG(t, color.NRGBA{0, 128, 255, 255}, 10, 10)); c != "#0080ff" || err != nil {
		t.Errorf("solid = %s %v", c, err)
	}
	// Source: test_dominant_color_ignores_alpha_channel
	if c, _ := d.DominantColor(ctx, solidPNG(t, color.NRGBA{0, 128, 255, 128}, 10, 10)); c != "#0080ff" {
		t.Errorf("semi-transparent = %s", c)
	}
	if c, _ := d.DominantColor(ctx, solidPNG(t, color.NRGBA{}, 4, 4)); c != "#000000" {
		t.Errorf("transparent = %s", c)
	}
	if _, err := d.DominantColor(ctx, []byte("nope")); err == nil {
		t.Error("bad input")
	}
	// Source: test_processes_contain_with_dominant_background, test_processes_rotate_with_dominant_background
	out := process(t, solidPNG(t, color.NRGBA{255, 0, 0, 255}, 400, 200), Pipeline{Transformations: []Transformation{Contain{200, 200, Dominant}}, Output: Output{Format: PNG}})
	img := imaging.Clone(decode(t, out))
	if w, h := img.Bounds().Dx(), img.Bounds().Dy(); w != 200 || h != 200 {
		t.Fatalf("contain = %dx%d", w, h)
	}
	if p := img.NRGBAAt(100, 5); p.R < 250 || p.G > 5 {
		t.Errorf("padding = %v, want red", p)
	}
	out = process(t, solidPNG(t, color.NRGBA{0, 255, 0, 255}, 100, 50), Pipeline{Transformations: []Transformation{Rotate{45, Dominant}}, Output: Output{Format: PNG}})
	if p := imaging.Clone(decode(t, out)).NRGBAAt(0, 0); p.G < 250 || p.R > 5 {
		t.Errorf("rotate corner = %v, want green", p)
	}
	// Transparent and short-hex backgrounds.
	out = process(t, solidPNG(t, color.NRGBA{255, 0, 0, 255}, 40, 20), Pipeline{Transformations: []Transformation{Contain{40, 40, "transparent"}}, Output: Output{Format: PNG}})
	if p := imaging.Clone(decode(t, out)).NRGBAAt(20, 1); p.A != 0 {
		t.Errorf("transparent padding = %v", p)
	}
	out = process(t, solidPNG(t, color.NRGBA{255, 0, 0, 255}, 40, 20), Pipeline{Transformations: []Transformation{Contain{40, 40, "00f"}}, Output: Output{Format: PNG}})
	if p := imaging.Clone(decode(t, out)).NRGBAAt(20, 1); p.B != 255 || p.R != 0 {
		t.Errorf("blue padding = %v", p)
	}
	// JPEG output flattens transparency onto white.
	out = process(t, solidPNG(t, color.NRGBA{}, 8, 8), Pipeline{Output: Output{Format: JPG}})
	if r, g, b, _ := decode(t, out).At(4, 4).RGBA(); r>>8 < 245 || g>>8 < 245 || b>>8 < 245 {
		t.Errorf("flattened = %d %d %d", r>>8, g>>8, b>>8)
	}
}

func TestPureDimensions(t *testing.T) {
	// Source: GdDriverTest::test_dimensions_returns_the_decoded_size
	d := NewPure(PureOptions{})
	out := process(t, fakeJPEG(t, 320, 240), Pipeline{Transformations: []Transformation{Cover{200, 150}}, Output: Output{Format: PNG}})
	if w, h, err := d.Dimensions(ctx, out); w != 200 || h != 150 || err != nil {
		t.Errorf("dims = %dx%d %v", w, h, err)
	}
	if _, _, err := d.Dimensions(ctx, []byte("x")); !errors.Is(err, ErrNoDimensions) {
		t.Errorf("err = %v", err)
	}
}

type halve struct{}

func (halve) TransformationName() string { return "halve" }

type unknownStep struct{}

func (unknownStep) TransformationName() string { return "unknown" }

func TestPureCustomTransformation(t *testing.T) {
	// Source: GdDriverTest::test_processes_custom_transformation
	d := NewPure(PureOptions{})
	var received Transformation
	d.TransformUsing(Handle(func(_ context.Context, img stdimage.Image, h halve) (stdimage.Image, error) {
		received = h
		return imaging.Resize(img, img.Bounds().Dx()/2, 0, imaging.Box), nil
	}))
	out, err := d.Process(ctx, fakeJPEG(t, 100, 100), pipe(halve{}))
	if err != nil {
		t.Fatal(err)
	}
	if w, h, _ := dims(t, out); w != 50 || h != 50 || received != (halve{}) {
		t.Errorf("custom = %dx%d %v", w, h, received)
	}
	// A handler can override a built-in step.
	d.TransformUsing(Handle(func(_ context.Context, img stdimage.Image, _ Grayscale) (stdimage.Image, error) {
		return imaging.Resize(img, 10, 10, imaging.Box), nil
	}))
	out, _ = d.Process(ctx, fakeJPEG(t, 100, 100), pipe(Grayscale{}))
	if w, _, _ := dims(t, out); w != 10 {
		t.Errorf("override width = %d", w)
	}
	// Unknown steps and failing handlers are errors.
	if _, err := d.Process(ctx, fakeJPEG(t, 10, 10), pipe(unknownStep{})); !errors.Is(err, ErrUnsupportedTransformation) || !strings.Contains(err.Error(), "[unknown]") {
		t.Errorf("unknown err = %v", err)
	}
	d.TransformUsing(Handle(func(context.Context, stdimage.Image, unknownStep) (stdimage.Image, error) {
		return nil, errors.New("handler failed")
	}))
	if _, err := d.Process(ctx, fakeJPEG(t, 10, 10), pipe(unknownStep{})); err == nil || err.Error() != "handler failed" {
		t.Errorf("handler err = %v", err)
	}
	// A handler for another driver's image type is refused.
	d.TransformUsing(Handle(func(_ context.Context, img string, _ halve) (string, error) { return img, nil }))
	if _, err := d.Process(ctx, fakeJPEG(t, 10, 10), pipe(halve{})); !errors.Is(err, ErrUnsupportedTransformation) {
		t.Errorf("wrong type err = %v", err)
	}
	d2 := NewPure(PureOptions{})
	d2.TransformUsing(Handler{Matches: func(Transformation) bool { return true }, Apply: func(context.Context, any, Transformation) (any, error) { return "x", nil }})
	if _, err := d2.Process(ctx, fakeJPEG(t, 10, 10), pipe(halve{})); !errors.Is(err, ErrUnsupportedTransformation) {
		t.Errorf("non-image result err = %v", err)
	}
}

func TestPureHonoursContext(t *testing.T) {
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := NewPure(PureOptions{}).Process(c, fakeJPEG(t, 10, 10), pipe(Grayscale{})); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func TestParseHexColor(t *testing.T) {
	cases := map[string]color.NRGBA{
		"#fff":      {255, 255, 255, 255},
		"000":       {0, 0, 0, 255},
		"#0080ff":   {0, 128, 255, 255},
		"#0080ff80": {0, 128, 255, 128},
	}
	for in, want := range cases {
		if got, err := ParseHexColor(in); got != want || err != nil {
			t.Errorf("%s = %v %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "#ff", "#gggggg", "#12345"} {
		if _, err := ParseHexColor(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

// tinyWebP is a lossless WebP from golang.org/x/image's test data.
var tinyWebP = func() []byte {
	b, err := os.ReadFile("testdata/gopher.webp")
	if err != nil {
		panic(err)
	}
	return b
}()
