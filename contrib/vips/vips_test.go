//go:build vips

package vips

import (
	"bytes"
	"context"
	"errors"
	stdimage "image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"github.com/davidbyttow/govips/v2/vips"

	"github.com/samehelhawary/golara-framework/image"
)

var ctx = context.Background()

func fakeJPEG(t testing.TB, w, h int) []byte {
	t.Helper()
	img := stdimage.NewNRGBA(stdimage.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 255 / w), uint8(y * 255 / h), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func solidPNG(t testing.TB, c color.NRGBA, w, h int) []byte {
	t.Helper()
	img := stdimage.NewNRGBA(stdimage.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func driver(t *testing.T) image.Driver {
	t.Helper()
	d, err := New(Options{})
	if err != nil {
		t.Skipf("libvips unavailable: %v", err)
	}
	return d
}

func process(t *testing.T, d image.Driver, in []byte, p image.Pipeline) []byte {
	t.Helper()
	out, err := d.Process(ctx, in, p)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func size(t *testing.T, d image.Driver, b []byte) (int, int) {
	t.Helper()
	w, h, err := d.Dimensions(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	return w, h
}

func pipe(ts ...image.Transformation) image.Pipeline { return image.Pipeline{Transformations: ts} }

func TestGeometry(t *testing.T) {
	// Source: ImagickDriverTest::test_processes_cover … test_scale_does_not_upscale
	d := driver(t)
	cases := []struct {
		name         string
		w, h         int
		step         image.Transformation
		wantW, wantH int
	}{
		{"cover", 200, 200, image.Cover{Width: 100, Height: 50}, 100, 50},
		{"contain", 400, 200, image.Contain{Width: 200, Height: 200, Background: "#ffffff"}, 200, 200},
		{"contain dominant", 400, 200, image.Contain{Width: 200, Height: 200, Background: image.Dominant}, 200, 200},
		{"crop", 400, 200, image.Crop{Width: 100, Height: 50, X: 10, Y: 20}, 100, 50},
		{"crop past the edge", 40, 40, image.Crop{Width: 30, Height: 30, X: 30, Y: 30}, 30, 30},
		{"resize", 400, 200, image.Resize{Width: 200, Height: 200}, 200, 200},
		{"resize width", 400, 200, image.Resize{Width: 100}, 100, 200},
		{"rotate", 100, 50, image.Rotate{Angle: 90}, 50, 100},
		{"scale", 400, 200, image.Scale{Width: 200, Height: 200}, 200, 100},
		{"scale width", 400, 200, image.Scale{Width: 200}, 200, 100},
		{"scale height", 400, 200, image.Scale{Height: 100}, 200, 100},
		{"scale no upscale", 100, 80, image.Scale{Width: 800, Height: 600}, 100, 80},
		{"orient", 100, 100, image.Orient{}, 100, 100},
		{"flip v", 100, 60, image.FlipVertically{}, 100, 60},
		{"flip h", 100, 60, image.FlipHorizontally{}, 100, 60},
		{"blur", 100, 60, image.Blur{Amount: 10}, 100, 60},
		{"sharpen", 100, 60, image.Sharpen{Amount: 10}, 100, 60},
		{"grayscale", 100, 60, image.Grayscale{}, 100, 60},
		{"brightness", 100, 60, image.Brightness{Amount: 20}, 100, 60},
		{"contrast", 100, 60, image.Contrast{Amount: -20}, 100, 60},
	}
	for _, c := range cases {
		out := process(t, d, fakeJPEG(t, c.w, c.h), pipe(c.step))
		if w, h := size(t, d, out); w != c.wantW || h != c.wantH {
			t.Errorf("%s: %dx%d, want %dx%d", c.name, w, h, c.wantW, c.wantH)
		}
	}
	out := process(t, d, fakeJPEG(t, 100, 50), pipe(image.Rotate{Angle: 45, Background: image.Dominant}))
	if len(out) == 0 {
		t.Error("rotate 45")
	}
}

func TestFormats(t *testing.T) {
	// Source: ImagickDriverTest::test_processes_optimize_to_webp, _jpeg, _png, _gif, _avif, _heic, _jxl, _bmp,
	// test_processes_avif_input, test_processes_heic_input, test_processes_jxl_input
	d := driver(t)
	src := fakeJPEG(t, 30, 20)
	for _, f := range []image.Format{image.JPG, image.PNG, image.GIF, image.WebP, image.BMP, image.AVIF, image.HEIC, image.JXL} {
		out, err := d.Process(ctx, src, image.Pipeline{Output: image.Output{Format: f}})
		if err != nil {
			if f == image.AVIF || f == image.HEIC || f == image.JXL {
				t.Logf("%s not available in this libvips: %v", f, err)
				continue
			}
			t.Errorf("%s: %v", f, err)
			continue
		}
		if mt := image.DetectMimeType(out); mt != f.MimeType() && !(f == image.HEIC && strings.HasPrefix(mt, "image/hei")) {
			t.Errorf("%s encoded as %s", f, mt)
		}
		if w, h := size(t, d, out); w != 30 || h != 20 {
			t.Errorf("%s: %dx%d", f, w, h)
		}
		// Decoding the output again works (AVIF/HEIC/JXL input).
		back := process(t, d, out, image.Pipeline{Transformations: []image.Transformation{image.Cover{Width: 10, Height: 5}}, Output: image.Output{Format: image.JPG}})
		if w, h := size(t, d, back); w != 10 || h != 5 {
			t.Errorf("%s round trip: %dx%d", f, w, h)
		}
	}
	// Source: test_quality_affects_file_size
	low := process(t, d, fakeJPEG(t, 100, 100), image.Pipeline{Output: image.Output{Format: image.JPG, Quality: 1}})
	high := process(t, d, fakeJPEG(t, 100, 100), image.Pipeline{Output: image.Output{Format: image.JPG, Quality: 100}})
	if len(low) >= len(high) {
		t.Errorf("low %d >= high %d", len(low), len(high))
	}
}

func TestDominantColor(t *testing.T) {
	// Source: ImagickDriverTest::test_dominant_color_returns_hex_for_solid_image, test_dominant_color_ignores_alpha_channel
	d := driver(t)
	if c, err := d.DominantColor(ctx, solidPNG(t, color.NRGBA{0, 128, 255, 255}, 10, 10)); c != "#0080ff" || err != nil {
		t.Errorf("solid = %s %v", c, err)
	}
	if c, _ := d.DominantColor(ctx, solidPNG(t, color.NRGBA{0, 128, 255, 128}, 10, 10)); c != "#0080ff" {
		t.Errorf("semi-transparent = %s", c)
	}
}

type halve struct{}

func (halve) TransformationName() string { return "halve" }

func TestCustomTransformationAndErrors(t *testing.T) {
	d := driver(t)
	d.TransformUsing(image.Handle(func(_ context.Context, ref *vips.ImageRef, _ halve) (*vips.ImageRef, error) {
		return ref, ref.Resize(0.5, vips.KernelLanczos3)
	}))
	out := process(t, d, fakeJPEG(t, 100, 100), pipe(halve{}))
	if w, _ := size(t, d, out); w != 50 {
		t.Errorf("custom width = %d", w)
	}
	// Source: ImagickDriverTest::test_throws_for_unsupported_input_format
	if _, err := d.Process(ctx, []byte("not-an-image"), image.Pipeline{}); !errors.Is(err, image.ErrUnsupportedFormat) {
		t.Errorf("bad input err = %v", err)
	}
	small, _ := New(Options{MaxPixels: 10})
	if _, err := small.Process(ctx, fakeJPEG(t, 10, 10), image.Pipeline{}); !errors.Is(err, image.ErrTooLarge) {
		t.Errorf("too large err = %v", err)
	}
}

func TestRegister(t *testing.T) {
	driver(t)
	m := image.NewManager(image.Options{})
	if err := Register(m, Options{}); err != nil {
		t.Fatal(err)
	}
	b, err := m.FromBytes(fakeJPEG(t, 200, 100)).Using(Name).Cover(50, 50).ToWebp().ToBytes(ctx)
	if err != nil || image.DetectMimeType(b) != "image/webp" {
		t.Fatalf("webp via manager: %v", err)
	}
}

type unknownStep struct{}

func (unknownStep) TransformationName() string { return "unknown" }

func TestMoreBranches(t *testing.T) {
	d := driver(t)
	src := fakeJPEG(t, 100, 50)
	// Rotations by right angles, negative and arbitrary angles with backgrounds.
	for angle, want := range map[float64][2]int{0: {100, 50}, 180: {100, 50}, 270: {50, 100}, -90: {50, 100}, 450: {50, 100}} {
		out := process(t, d, src, pipe(image.Rotate{Angle: angle}))
		if w, h := size(t, d, out); w != want[0] || h != want[1] {
			t.Errorf("rotate %v = %dx%d", angle, w, h)
		}
	}
	for _, bg := range []string{"", "transparent", "#00ff0080"} {
		if _, err := d.Process(ctx, src, image.Pipeline{Transformations: []image.Transformation{image.Rotate{Angle: 30, Background: bg}}, Output: image.Output{Format: image.PNG}}); err != nil {
			t.Errorf("rotate bg %q: %v", bg, err)
		}
	}
	// Transparent contain on an opaque image adds alpha; brightness keeps it.
	out := process(t, d, src, image.Pipeline{Transformations: []image.Transformation{image.Contain{Width: 120, Height: 120, Background: "transparent"}, image.Brightness{Amount: 10}}, Output: image.Output{Format: image.PNG}})
	if w, h := size(t, d, out); w != 120 || h != 120 {
		t.Errorf("transparent contain = %dx%d", w, h)
	}
	// JPEG output of an image with alpha is flattened.
	if _, err := d.Process(ctx, solidPNG(t, color.NRGBA{10, 20, 30, 100}, 8, 8), image.Pipeline{Output: image.Output{Format: image.JPG}}); err != nil {
		t.Errorf("flatten: %v", err)
	}
	// Zero amounts are no-ops; grayscale input has a one-band dominant colour.
	process(t, d, src, pipe(image.Blur{}, image.Sharpen{}))
	gray := process(t, d, src, image.Pipeline{Transformations: []image.Transformation{image.Grayscale{}}, Output: image.Output{Format: image.PNG}})
	if c, err := d.DominantColor(ctx, gray); err != nil || len(c) != 7 || c[1:3] != c[3:5] {
		t.Errorf("gray dominant = %s %v", c, err)
	}
	// Errors.
	if _, err := d.Process(ctx, src, pipe(unknownStep{})); !errors.Is(err, image.ErrUnsupportedTransformation) {
		t.Errorf("unknown err = %v", err)
	}
	if _, err := d.Process(ctx, src, pipe(image.Contain{Width: 5, Height: 5, Background: "#zz"})); !errors.Is(err, image.ErrInvalidArgument) {
		t.Errorf("bad colour err = %v", err)
	}
	if _, err := d.Process(ctx, src, pipe(image.Rotate{Angle: 10, Background: "nope"})); !errors.Is(err, image.ErrInvalidArgument) {
		t.Errorf("bad colour err = %v", err)
	}
	if _, err := d.Process(ctx, src, image.Pipeline{Output: image.Output{Format: "tiff"}}); !errors.Is(err, image.ErrUnsupportedFormat) {
		t.Errorf("tiff err = %v", err)
	}
	if _, _, err := d.Dimensions(ctx, []byte("x")); !errors.Is(err, image.ErrNoDimensions) {
		t.Errorf("dims err = %v", err)
	}
	if _, err := d.DominantColor(ctx, []byte("x")); err == nil {
		t.Error("dominant of garbage")
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := d.Process(c, src, pipe(image.Grayscale{})); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled err = %v", err)
	}
	d2 := driver(t)
	d2.TransformUsing(image.Handle(func(context.Context, *vips.ImageRef, unknownStep) (*vips.ImageRef, error) {
		return nil, errors.New("handler failed")
	}))
	if _, err := d2.Process(ctx, src, pipe(unknownStep{})); err == nil || err.Error() != "handler failed" {
		t.Errorf("handler err = %v", err)
	}
	d2.TransformUsing(image.Handler{Matches: func(image.Transformation) bool { return true }, Apply: func(context.Context, any, image.Transformation) (any, error) { return "x", nil }})
	if _, err := d2.Process(ctx, src, pipe(halve{})); !errors.Is(err, image.ErrUnsupportedTransformation) {
		t.Errorf("wrong result err = %v", err)
	}
	// A handler may return a new ImageRef.
	d3 := driver(t)
	d3.TransformUsing(image.Handle(func(_ context.Context, ref *vips.ImageRef, _ halve) (*vips.ImageRef, error) {
		cp, err := ref.Copy()
		if err != nil {
			return nil, err
		}
		return cp, cp.Resize(0.5, vips.KernelLanczos3)
	}))
	if w, _ := size(t, d3, process(t, d3, fakeJPEG(t, 80, 80), pipe(halve{}))); w != 40 {
		t.Errorf("new ref width = %d", w)
	}
}

// withOrientation adds an EXIF block with the orientation tag to a JPEG,
// as a camera does.
func withOrientation(jpg []byte, o uint16) []byte {
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, // little endian, first IFD at 8
		1, 0, // one entry
		0x12, 0x01, 3, 0, 1, 0, 0, 0, byte(o), byte(o >> 8), 0, 0, // 0x0112 SHORT, count 1
		0, 0, 0, 0} // no next IFD
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	seg := append([]byte{0xFF, 0xE1, byte((len(app1) + 2) >> 8), byte(len(app1) + 2)}, app1...)
	return append(append(append([]byte{}, jpg[:2]...), seg...), jpg[2:]...)
}

// corner is the colour at the top left of an image.
func corner(t *testing.T, b []byte) color.NRGBA {
	t.Helper()
	img, _, err := stdimage.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return color.NRGBAModel.Convert(img.At(2, 2)).(color.NRGBA)
}

// A thumbnail step at the start, alone or after Orient, is made while the
// image is decoded. The result is the one of the usual path: the same
// size, and upright only when Orient asks for it.
func TestThumbnailWhileDecoding(t *testing.T) {
	d := driver(t)
	// Stored 400x200, shown 200x400: the camera was turned (orientation 6,
	// "turn it 90 degrees clockwise"). The stored top left is red 0, green 0;
	// the bottom left (red 0, green 255) is the top left once upright.
	photo := withOrientation(fakeJPEG(t, 400, 200), 6)
	cases := []struct {
		name         string
		steps        []image.Transformation
		wantW, wantH int
		upright      bool
	}{
		{"orient and cover", []image.Transformation{image.Orient{}, image.Cover{Width: 50, Height: 50}}, 50, 50, true},
		{"orient and scale", []image.Transformation{image.Orient{}, image.Scale{Width: 100}}, 100, 200, true},
		{"orient and resize", []image.Transformation{image.Orient{}, image.Resize{Width: 60, Height: 30}}, 60, 30, true},
		{"orient, scale and grayscale", []image.Transformation{image.Orient{}, image.Scale{Height: 100}, image.Grayscale{}}, 50, 100, true},
		{"cover without orient", []image.Transformation{image.Cover{Width: 50, Height: 50}}, 50, 50, false},
		{"scale without orient", []image.Transformation{image.Scale{Width: 100}}, 100, 50, false},
		{"orient alone", []image.Transformation{image.Orient{}}, 200, 400, true},
	}
	for _, c := range cases {
		out := process(t, d, photo, pipe(c.steps...))
		if w, h := size(t, d, out); w != c.wantW || h != c.wantH {
			t.Errorf("%s: %dx%d, want %dx%d", c.name, w, h, c.wantW, c.wantH)
		}
		if px := corner(t, out); (px.G > 128) != c.upright {
			t.Errorf("%s: top left is %v, upright %v", c.name, px, c.upright)
		}
	}
	// Without an orientation the step is made while decoding too.
	out := process(t, d, fakeJPEG(t, 400, 200), pipe(image.Cover{Width: 40, Height: 40}))
	if w, h := size(t, d, out); w != 40 || h != 40 {
		t.Errorf("plain cover: %dx%d", w, h)
	}
}
