//go:build vips

package vips

import (
	"bytes"
	"context"
	"fmt"
	stdimage "image"
	"math"
	"sync"

	"github.com/davidbyttow/govips/v2/vips"
	"golang.org/x/image/bmp"

	"github.com/samehelhawary/golara-framework/image"
)

// maxCoord is libvips' largest coordinate, used as "unconstrained".
const maxCoord = 10_000_000

var (
	startOnce sync.Once
	startErr  error
)

func start(opts Options) error {
	startOnce.Do(func() {
		vips.LoggingSettings(nil, vips.LogLevelError)
		startErr = vips.Startup(&vips.Config{
			ConcurrencyLevel: opts.ConcurrencyLevel,
			MaxCacheMem:      opts.MaxCacheMem,
			MaxCacheSize:     opts.MaxCacheSize,
		})
	})
	return startErr
}

// Driver is the libvips driver. Its native image type for custom handlers
// is *vips.ImageRef.
type Driver struct {
	image.Handlers
	maxPixels int64
}

var _ image.Driver = (*Driver)(nil)

// New starts libvips (once per process) and returns a driver.
func New(opts Options) (image.Driver, error) {
	if err := start(opts); err != nil {
		return nil, err
	}
	maxPixels := opts.MaxPixels
	if maxPixels == 0 {
		maxPixels = image.DefaultMaxPixels
	}
	return &Driver{maxPixels: maxPixels}, nil
}

// Register adds the driver to m under Name.
func Register(m *image.Manager, opts Options) error {
	if err := start(opts); err != nil {
		return err
	}
	m.Extend(Name, func() (image.Driver, error) { return New(opts) })
	return nil
}

func (d *Driver) load(b []byte) (*vips.ImageRef, error) {
	if vips.DetermineImageType(b) == vips.ImageTypeUnknown {
		return nil, fmt.Errorf("%w: the image format [%s] is not supported", image.ErrUnsupportedFormat, image.DetectMimeType(b))
	}
	ref, err := vips.NewImageFromBuffer(b)
	if err != nil {
		return nil, err
	}
	if w, h := ref.Width(), ref.Height(); d.maxPixels > 0 && int64(w)*int64(h) > d.maxPixels {
		ref.Close()
		return nil, fmt.Errorf("%w: %dx%d is more than %d pixels", image.ErrTooLarge, w, h, d.maxPixels)
	}
	return ref, nil
}

// Process implements image.Driver.
func (d *Driver) Process(ctx context.Context, contents []byte, p image.Pipeline) ([]byte, error) {
	ref, steps, err := d.loadFor(contents, p.Transformations)
	if err != nil {
		return nil, err
	}
	defer func() { ref.Close() }()
	original := ref.Format()
	for _, t := range steps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if h, ok := d.For(t); ok {
			out, err := h.Apply(ctx, ref, t)
			if err != nil {
				return nil, err
			}
			next, ok := out.(*vips.ImageRef)
			if !ok || next == nil {
				return nil, fmt.Errorf("%w: the handler for [%s] returned %T, not a *vips.ImageRef", image.ErrUnsupportedTransformation, t.TransformationName(), out)
			}
			if next != ref {
				ref.Close()
				ref = next
			}
			continue
		}
		if err := apply(ref, t); err != nil {
			return nil, err
		}
	}
	format := p.Output.Format
	if format == "" {
		format = formatOf(original)
	}
	return export(ref, format, p.Output.QualityOrDefault())
}

// loadFor loads contents for the steps and returns the steps left to
// apply. When the steps start with a thumbnail step (Cover, Scale, or
// Resize to a fixed size), alone or after Orient, libvips makes the
// thumbnail while it decodes: it decodes a JPEG at 1/2, 1/4 or 1/8 of its
// size, and WebP at any scale, instead of decoding every pixel and
// resizing them, which is several times faster for photos. That thumbnail
// also turns the image upright, so the fast path is taken only after
// Orient, or when the image has no orientation to apply. A handler
// registered for the step keeps it on the usual path.
func (d *Driver) loadFor(contents []byte, steps []image.Transformation) (*vips.ImageRef, []image.Transformation, error) {
	ref, err := d.load(contents) // reads the header only, and checks the size
	if err != nil {
		return nil, nil, err
	}
	i := 0
	if len(steps) > 0 {
		if _, ok := steps[0].(image.Orient); ok {
			i = 1
		}
	}
	if i >= len(steps) || (i == 0 && ref.Orientation() > 1) {
		return ref, steps, nil
	}
	if _, custom := d.For(steps[i]); custom {
		return ref, steps, nil
	}
	w, h, crop, size, ok := thumbnailStep(steps[i])
	if !ok {
		return ref, steps, nil
	}
	thumb, err := vips.LoadThumbnailFromBuffer(contents, w, h, crop, size, nil)
	if err != nil {
		return ref, steps, nil // the usual path reports what is wrong
	}
	ref.Close()
	return thumb, steps[i+1:], nil
}

// thumbnail resizes ref with libvips' thumbnail, without turning it
// upright, which libvips does by default: as in the pure driver, that is
// what Orient is for. The orientation stays for a later Orient.
func thumbnail(ref *vips.ImageRef, w, h int, crop vips.Interesting, size vips.Size) error {
	o := ref.Orientation()
	if o > 1 {
		if err := ref.RemoveOrientation(); err != nil {
			return err
		}
	}
	if err := ref.ThumbnailWithSize(w, h, crop, size); err != nil {
		return err
	}
	if o > 1 {
		return ref.SetOrientation(o)
	}
	return nil
}

// thumbnailStep is t as the arguments of a libvips thumbnail, when it is
// one: what apply does with thumbnail.
func thumbnailStep(t image.Transformation) (w, h int, crop vips.Interesting, size vips.Size, ok bool) {
	switch t := t.(type) {
	case image.Cover:
		return t.Width, t.Height, vips.InterestingCentre, vips.SizeBoth, true
	case image.Scale:
		w, h := t.Width, t.Height
		if w <= 0 {
			w = maxCoord
		}
		if h <= 0 {
			h = maxCoord
		}
		return w, h, vips.InterestingNone, vips.SizeDown, true
	case image.Resize:
		// A dimension of 0 keeps the image's own, which is known only
		// after decoding and turning it.
		if t.Width > 0 && t.Height > 0 {
			return t.Width, t.Height, vips.InterestingNone, vips.SizeForce, true
		}
	}
	return 0, 0, 0, 0, false
}

func apply(ref *vips.ImageRef, t image.Transformation) error {
	switch t := t.(type) {
	case image.Orient:
		return ref.AutoRotate()
	case image.Cover:
		return thumbnail(ref, t.Width, t.Height, vips.InterestingCentre, vips.SizeBoth)
	case image.Contain:
		bg, err := background(ref, t.Background)
		if err != nil {
			return err
		}
		f := math.Min(float64(t.Width)/float64(ref.Width()), float64(t.Height)/float64(ref.Height()))
		if err := ref.Resize(f, vips.KernelLanczos3); err != nil {
			return err
		}
		if err := withAlphaFor(ref, bg); err != nil {
			return err
		}
		return ref.EmbedBackgroundRGBA((t.Width-ref.Width())/2, (t.Height-ref.Height())/2, t.Width, t.Height, bg)
	case image.Crop:
		if t.X >= 0 && t.Y >= 0 && t.X+t.Width <= ref.Width() && t.Y+t.Height <= ref.Height() {
			return ref.ExtractArea(t.X, t.Y, t.Width, t.Height)
		}
		clear := &vips.ColorRGBA{}
		if err := withAlphaFor(ref, clear); err != nil {
			return err
		}
		return ref.EmbedBackgroundRGBA(-t.X, -t.Y, t.Width, t.Height, clear)
	case image.Resize:
		w, h := t.Width, t.Height
		if w <= 0 {
			w = ref.Width()
		}
		if h <= 0 {
			h = ref.Height()
		}
		return thumbnail(ref, w, h, vips.InterestingNone, vips.SizeForce)
	case image.Rotate:
		return rotate(ref, t)
	case image.Scale:
		w, h := t.Width, t.Height
		if w <= 0 {
			w = maxCoord
		}
		if h <= 0 {
			h = maxCoord
		}
		return thumbnail(ref, w, h, vips.InterestingNone, vips.SizeDown)
	case image.Blur:
		if t.Amount == 0 {
			return nil
		}
		return ref.GaussianBlur(float64(t.Amount) / 2)
	case image.Sharpen:
		if t.Amount == 0 {
			return nil
		}
		return ref.Sharpen(1, 2, float64(t.Amount)/5)
	case image.Grayscale:
		return ref.ToColorSpace(vips.InterpretationBW)
	case image.FlipVertically:
		return ref.Flip(vips.DirectionVertical)
	case image.FlipHorizontally:
		return ref.Flip(vips.DirectionHorizontal)
	case image.Brightness:
		return linear(ref, 1, float64(t.Amount)*2.55)
	case image.Contrast:
		f := float64(100+t.Amount) / 100
		return linear(ref, f, 128*(1-f))
	}
	return fmt.Errorf("%w: the image transformation [%s] is not supported", image.ErrUnsupportedTransformation, t.TransformationName())
}

func rotate(ref *vips.ImageRef, t image.Rotate) error {
	a := math.Mod(t.Angle, 360)
	if a < 0 {
		a += 360
	}
	switch a {
	case 0:
		return nil
	case 90:
		return ref.Rotate(vips.Angle90)
	case 180:
		return ref.Rotate(vips.Angle180)
	case 270:
		return ref.Rotate(vips.Angle270)
	}
	bg, err := background(ref, t.Background)
	if err != nil {
		return err
	}
	if err := withAlphaFor(ref, bg); err != nil {
		return err
	}
	return ref.Similarity(1, a, bg, 0, 0, 0, 0)
}

// linear applies a*x+b to the colour bands, leaving alpha alone.
func linear(ref *vips.ImageRef, a, b float64) error {
	n := ref.Bands()
	as, bs := make([]float64, n), make([]float64, n)
	for i := range n {
		as[i], bs[i] = a, b
	}
	if ref.HasAlpha() {
		as[n-1], bs[n-1] = 1, 0
	}
	return ref.Linear(as, bs)
}

// withAlphaFor adds an alpha band when bg is not opaque.
func withAlphaFor(ref *vips.ImageRef, bg *vips.ColorRGBA) error {
	if bg.A == 255 || ref.HasAlpha() {
		return nil
	}
	return ref.AddAlpha()
}

func background(ref *vips.ImageRef, v string) (*vips.ColorRGBA, error) {
	switch v {
	case "":
		return &vips.ColorRGBA{R: 255, G: 255, B: 255, A: 255}, nil
	case "transparent":
		return &vips.ColorRGBA{}, nil
	case image.Dominant:
		c, err := dominant(ref)
		if err != nil {
			return nil, err
		}
		return &vips.ColorRGBA{R: c[0], G: c[1], B: c[2], A: 255}, nil
	}
	c, err := image.ParseHexColor(v)
	if err != nil {
		return nil, err
	}
	return &vips.ColorRGBA{R: c.R, G: c.G, B: c.B, A: c.A}, nil
}

// dominant shrinks a copy to one pixel and reads its colour.
func dominant(ref *vips.ImageRef) ([3]uint8, error) {
	cp, err := ref.Copy()
	if err != nil {
		return [3]uint8{}, err
	}
	defer cp.Close()
	if cp.HasAlpha() {
		// Sample the colour bands only: the source drops alpha.
		if err := cp.ExtractBand(0, cp.Bands()-1); err != nil {
			return [3]uint8{}, err
		}
	}
	if err := cp.ThumbnailWithSize(1, 1, vips.InterestingNone, vips.SizeForce); err != nil {
		return [3]uint8{}, err
	}
	px, err := cp.GetPoint(0, 0)
	if err != nil {
		return [3]uint8{}, err
	}
	var c [3]uint8
	for i := range 3 {
		v := px[0]
		if len(px) >= 3 {
			v = px[i]
		}
		c[i] = uint8(math.Max(0, math.Min(255, math.Round(v))))
	}
	return c, nil
}

func formatOf(t vips.ImageType) image.Format {
	switch t {
	case vips.ImageTypePNG:
		return image.PNG
	case vips.ImageTypeGIF:
		return image.GIF
	case vips.ImageTypeWEBP:
		return image.WebP
	case vips.ImageTypeAVIF:
		return image.AVIF
	case vips.ImageTypeHEIF:
		return image.HEIC
	case vips.ImageTypeJXL:
		return image.JXL
	case vips.ImageTypeBMP:
		return image.BMP
	}
	return image.JPG
}

func export(ref *vips.ImageRef, f image.Format, q int) ([]byte, error) {
	var (
		out []byte
		err error
	)
	switch f {
	case image.JPG, image.JPEG:
		if ref.HasAlpha() {
			if err := ref.Flatten(&vips.Color{R: 255, G: 255, B: 255}); err != nil {
				return nil, err
			}
		}
		p := vips.NewJpegExportParams()
		p.Quality = q
		out, _, err = ref.ExportJpeg(p)
	case image.PNG:
		out, _, err = ref.ExportPng(vips.NewPngExportParams())
	case image.GIF:
		out, _, err = ref.ExportGIF(vips.NewGifExportParams())
	case image.WebP:
		p := vips.NewWebpExportParams()
		p.Quality = q
		out, _, err = ref.ExportWebp(p)
	case image.AVIF:
		p := vips.NewAvifExportParams()
		p.Quality = q
		out, _, err = ref.ExportAvif(p)
	case image.HEIC, image.HEIF:
		p := vips.NewHeifExportParams()
		p.Quality = q
		out, _, err = ref.ExportHeif(p)
	case image.JXL:
		p := vips.NewJxlExportParams()
		p.Quality = q
		out, _, err = ref.ExportJxl(p)
	case image.BMP:
		var img stdimage.Image
		if img, err = ref.ToGoImage(); err == nil {
			var buf bytes.Buffer
			err = bmp.Encode(&buf, img)
			out = buf.Bytes()
		}
	default:
		return nil, fmt.Errorf("%w: the [%s] format is not supported", image.ErrUnsupportedFormat, f)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Dimensions implements image.Driver; HEIF images report their display
// size.
func (d *Driver) Dimensions(_ context.Context, contents []byte) (int, int, error) {
	ref, err := vips.NewImageFromBuffer(contents)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", image.ErrNoDimensions, err)
	}
	defer ref.Close()
	return ref.Width(), ref.Height(), nil
}

// DominantColor implements image.Driver.
func (d *Driver) DominantColor(_ context.Context, contents []byte) (string, error) {
	ref, err := d.load(contents)
	if err != nil {
		return "", err
	}
	defer ref.Close()
	c, err := dominant(ref)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2]), nil
}
