package image

import (
	"bytes"
	"context"
	"fmt"
	stdimage "image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"strconv"
	"strings"

	"github.com/disintegration/imaging"
	"golang.org/x/image/bmp"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

// DefaultMaxPixels is the largest image (width × height) the pure driver
// decodes unless configured otherwise: 100 megapixels.
const DefaultMaxPixels = 100_000_000

// PureOptions configures the pure driver.
type PureOptions struct {
	// MaxPixels bounds width × height; 0 means DefaultMaxPixels, a negative
	// value disables the check.
	MaxPixels int64
}

// Pure is the pure-Go driver, the default. It decodes JPEG, PNG, GIF (the
// first frame), BMP and WebP and encodes JPEG, PNG, GIF and BMP. Its
// native image type for custom handlers is the standard library's
// image.Image.
type Pure struct {
	Handlers
	maxPixels int64
}

var _ Driver = (*Pure)(nil)

// NewPure returns a pure driver.
func NewPure(opts PureOptions) *Pure {
	maxPixels := opts.MaxPixels
	if maxPixels == 0 {
		maxPixels = DefaultMaxPixels
	}
	return &Pure{maxPixels: maxPixels}
}

func (p *Pure) decode(b []byte) (stdimage.Image, string, error) {
	mt := DetectMimeType(b)
	if !supportedInput(mt) {
		return nil, mt, fmt.Errorf("%w: the image format [%s] is not supported", ErrUnsupportedFormat, mt)
	}
	cfg, _, err := stdimage.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, mt, fmt.Errorf("%w: the pure driver cannot decode [%s]: %w", ErrUnsupportedFormat, mt, err)
	}
	if p.maxPixels > 0 && int64(cfg.Width)*int64(cfg.Height) > p.maxPixels {
		return nil, mt, fmt.Errorf("%w: %dx%d is more than %d pixels", ErrTooLarge, cfg.Width, cfg.Height, p.maxPixels)
	}
	img, _, err := stdimage.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, mt, err
	}
	return img, mt, nil
}

// Process implements Driver.
func (p *Pure) Process(ctx context.Context, contents []byte, pl Pipeline) ([]byte, error) {
	img, mt, err := p.decode(contents)
	if err != nil {
		return nil, err
	}
	for _, t := range pl.Transformations {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if h, ok := p.For(t); ok {
			out, err := h.Apply(ctx, img, t)
			if err != nil {
				return nil, err
			}
			next, ok := out.(stdimage.Image)
			if !ok || next == nil {
				return nil, fmt.Errorf("%w: the handler for [%s] returned %T, not an image.Image", ErrUnsupportedTransformation, t.TransformationName(), out)
			}
			img = next
			continue
		}
		if img, err = p.apply(img, t, contents); err != nil {
			return nil, err
		}
	}
	format := pl.Output.Format
	if format == "" {
		format = formatOf(mt)
	}
	return encode(img, format, pl.Output.QualityOrDefault())
}

func (p *Pure) apply(img stdimage.Image, t Transformation, original []byte) (stdimage.Image, error) {
	switch t := t.(type) {
	case Orient:
		return orient(img, exifOrientation(original)), nil
	case Cover:
		return imaging.Fill(img, t.Width, t.Height, imaging.Center, imaging.Lanczos), nil
	case Contain:
		bg, err := background(img, t.Background)
		if err != nil {
			return nil, err
		}
		return contain(img, t.Width, t.Height, bg), nil
	case Crop:
		dst := imaging.New(t.Width, t.Height, color.NRGBA{})
		b := img.Bounds()
		draw.Draw(dst, dst.Bounds(), img, b.Min.Add(stdimage.Pt(t.X, t.Y)), draw.Src)
		return dst, nil
	case Resize:
		w, h := t.Width, t.Height
		b := img.Bounds()
		if w <= 0 {
			w = b.Dx()
		}
		if h <= 0 {
			h = b.Dy()
		}
		return imaging.Resize(img, w, h, imaging.Lanczos), nil
	case Rotate:
		bg, err := background(img, t.Background)
		if err != nil {
			return nil, err
		}
		return imaging.Rotate(img, -t.Angle, bg), nil
	case Scale:
		w, h := scaleDown(img.Bounds().Dx(), img.Bounds().Dy(), t.Width, t.Height)
		if w == img.Bounds().Dx() && h == img.Bounds().Dy() {
			return img, nil
		}
		return imaging.Resize(img, w, h, imaging.Lanczos), nil
	case Blur:
		if t.Amount == 0 {
			return img, nil
		}
		return imaging.Blur(img, float64(t.Amount)/2), nil
	case Sharpen:
		return sharpen(img, t.Amount), nil
	case Grayscale:
		return imaging.Grayscale(img), nil
	case FlipVertically:
		return imaging.FlipV(img), nil
	case FlipHorizontally:
		return imaging.FlipH(img), nil
	case Brightness:
		return imaging.AdjustBrightness(img, float64(t.Amount)), nil
	case Contrast:
		return imaging.AdjustContrast(img, float64(t.Amount)), nil
	}
	return nil, fmt.Errorf("%w: the image transformation [%s] is not supported", ErrUnsupportedTransformation, t.TransformationName())
}

// Dimensions implements Driver.
func (p *Pure) Dimensions(_ context.Context, contents []byte) (int, int, error) {
	cfg, _, err := stdimage.DecodeConfig(bytes.NewReader(contents))
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", ErrNoDimensions, err)
	}
	return cfg.Width, cfg.Height, nil
}

// DominantColor implements Driver.
func (p *Pure) DominantColor(_ context.Context, contents []byte) (string, error) {
	img, _, err := p.decode(contents)
	if err != nil {
		return "", err
	}
	return hexColor(dominant(img)), nil
}

// formatOf maps an input MIME type to the format re-encoded by default.
func formatOf(mimeType string) Format {
	switch mimeType {
	case "image/png":
		return PNG
	case "image/gif":
		return GIF
	case "image/bmp":
		return BMP
	case "image/webp":
		return WebP
	}
	return JPG
}

func encode(img stdimage.Image, f Format, quality int) ([]byte, error) {
	var buf bytes.Buffer
	var err error
	switch f {
	case JPG, JPEG:
		err = jpeg.Encode(&buf, flatten(img), &jpeg.Options{Quality: quality})
	case PNG:
		err = png.Encode(&buf, img)
	case GIF:
		err = gif.Encode(&buf, img, &gif.Options{NumColors: 256})
	case BMP:
		err = bmp.Encode(&buf, flatten(img))
	default:
		return nil, fmt.Errorf("%w: the pure driver cannot encode [%s]; use the vips driver (contrib/vips)", ErrUnsupportedFormat, f)
	}
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// flatten composites img onto white, for formats without alpha, and
// returns an *image.RGBA, which the JPEG encoder handles without a
// per-pixel interface call.
func flatten(img stdimage.Image) *stdimage.RGBA {
	if n, ok := img.(*stdimage.NRGBA); ok && n.Opaque() {
		// Opaque NRGBA and RGBA pixels are identical.
		return &stdimage.RGBA{Pix: n.Pix, Stride: n.Stride, Rect: n.Rect}
	}
	if r, ok := img.(*stdimage.RGBA); ok && r.Opaque() {
		return r
	}
	b := img.Bounds()
	dst := stdimage.NewRGBA(stdimage.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), stdimage.White, stdimage.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
	return dst
}

func orient(img stdimage.Image, o int) stdimage.Image {
	switch o {
	case 2:
		return imaging.FlipH(img)
	case 3:
		return imaging.Rotate180(img)
	case 4:
		return imaging.FlipV(img)
	case 5:
		return imaging.Transpose(img)
	case 6:
		return imaging.Rotate270(img)
	case 7:
		return imaging.Transverse(img)
	case 8:
		return imaging.Rotate90(img)
	}
	return img
}

// contain fits img inside w × h (up or down) and centres it on a w × h
// canvas of bg.
func contain(img stdimage.Image, w, h int, bg color.Color) stdimage.Image {
	b := img.Bounds()
	f := math.Min(float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()))
	nw := max(1, min(w, int(math.Round(float64(b.Dx())*f))))
	nh := max(1, min(h, int(math.Round(float64(b.Dy())*f))))
	fitted := imaging.Resize(img, nw, nh, imaging.Lanczos)
	dst := imaging.New(w, h, bg)
	return imaging.Overlay(dst, fitted, stdimage.Pt((w-nw)/2, (h-nh)/2), 1)
}

// scaleDown returns the size that fits inside maxW × maxH (0 is
// unconstrained) keeping the aspect ratio, never upscaling.
func scaleDown(w, h, maxW, maxH int) (int, int) {
	f := 1.0
	if maxW > 0 {
		f = math.Min(f, float64(maxW)/float64(w))
	}
	if maxH > 0 {
		f = math.Min(f, float64(maxH)/float64(h))
	}
	if f >= 1 {
		return w, h
	}
	return max(1, int(math.Round(float64(w)*f))), max(1, int(math.Round(float64(h)*f)))
}

// sharpen applies an unsharp mask whose strength grows with amount
// (10 ≈ one unsharp pass).
func sharpen(img stdimage.Image, amount int) stdimage.Image {
	if amount <= 0 {
		return img
	}
	src := imaging.Clone(img)
	blurred := imaging.Blur(src, 1)
	k := float64(amount) / 10
	out := imaging.New(src.Bounds().Dx(), src.Bounds().Dy(), color.NRGBA{})
	for i := 0; i < len(src.Pix); i += 4 {
		for c := range 3 {
			v := float64(src.Pix[i+c]) + k*(float64(src.Pix[i+c])-float64(blurred.Pix[i+c]))
			out.Pix[i+c] = uint8(math.Max(0, math.Min(255, math.Round(v))))
		}
		out.Pix[i+3] = src.Pix[i+3]
	}
	return out
}

// dominant returns the alpha-weighted average colour, opaque.
func dominant(img stdimage.Image) color.NRGBA {
	src := imaging.Clone(img)
	var r, g, b, a float64
	for i := 0; i < len(src.Pix); i += 4 {
		w := float64(src.Pix[i+3])
		r += float64(src.Pix[i]) * w
		g += float64(src.Pix[i+1]) * w
		b += float64(src.Pix[i+2]) * w
		a += w
	}
	if a == 0 {
		return color.NRGBA{A: 255}
	}
	return color.NRGBA{uint8(math.Round(r / a)), uint8(math.Round(g / a)), uint8(math.Round(b / a)), 255}
}

func hexColor(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// background resolves a background value: "" is white, Dominant the
// image's dominant colour, "transparent", or a hex colour (#rgb, #rrggbb,
// #rrggbbaa, with or without #).
func background(img stdimage.Image, v string) (color.Color, error) {
	switch strings.ToLower(v) {
	case "":
		return color.White, nil
	case Dominant:
		return dominant(img), nil
	case "transparent":
		return color.Transparent, nil
	}
	c, err := ParseHexColor(v)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// ParseHexColor parses #rgb, #rrggbb or #rrggbbaa (the # is optional).
func ParseHexColor(s string) (color.NRGBA, error) {
	h := strings.TrimPrefix(s, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) == 6 {
		h += "ff"
	}
	if len(h) != 8 {
		return color.NRGBA{}, fmt.Errorf("%w: invalid colour %q", ErrInvalidArgument, s)
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return color.NRGBA{}, fmt.Errorf("%w: invalid colour %q", ErrInvalidArgument, s)
	}
	return color.NRGBA{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}, nil
}
