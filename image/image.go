package image

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	stdimage "image"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/support/str"
)

// Image is an immutable, lazily processed image. Builder methods return a
// new *Image and leave the receiver unchanged; output methods process the
// pipeline once per *Image and cache the result. An *Image is safe for
// concurrent use.
type Image struct {
	m        *Manager
	src      *source
	pipeline Pipeline
	driver   string
	file     Upload
	err      error
	st       *state
}

// state is the per-instance cache of output results.
type state struct {
	mu   sync.Mutex
	out  []byte
	done atomic.Bool

	hashOnce sync.Once
	hash     string
}

func newImage(m *Manager, src *source, file Upload) *Image {
	return &Image{m: m, src: src, file: file, st: &state{}}
}

// clone returns a copy with its own cache. Once the receiver has been
// processed the copy starts from the processed bytes with an empty
// pipeline, so earlier steps are never applied twice.
func (i *Image) clone() *Image {
	c := *i
	c.st = &state{}
	if i.st.done.Load() {
		c.src = &source{data: i.st.out, ok: true}
		c.pipeline = Pipeline{}
	} else {
		c.pipeline = i.pipeline.clone()
	}
	return &c
}

func (i *Image) withErr(err error) *Image {
	c := i.clone()
	if c.err == nil {
		c.err = err
	}
	return c
}

// Transform adds a transformation to the pipeline.
func (i *Image) Transform(t Transformation) *Image {
	c := i.clone()
	c.pipeline.Transformations = append(c.pipeline.Transformations, t)
	return c
}

// Cover resizes and crops to fill exactly width × height.
func (i *Image) Cover(width, height int) *Image {
	return i.Transform(Cover{max(1, width), max(1, height)})
}

// Contain fits the image inside width × height and pads it to that size
// with background: a hex colour or Dominant; the driver's default (white)
// when omitted.
func (i *Image) Contain(width, height int, background ...string) *Image {
	return i.Transform(Contain{max(1, width), max(1, height), first(background)})
}

// Crop cuts a width × height region at x, y.
func (i *Image) Crop(width, height, x, y int) *Image {
	return i.Transform(Crop{max(1, width), max(1, height), x, y})
}

// Resize resizes to width × height without keeping the aspect ratio. A
// dimension of 0 or less keeps the current one; at least one must be set.
func (i *Image) Resize(width, height int) *Image {
	if width <= 0 && height <= 0 {
		return i.withErr(fmt.Errorf("%w: at least one resize dimension must be specified", ErrInvalidArgument))
	}
	return i.Transform(Resize{max(0, width), max(0, height)})
}

// Rotate rotates clockwise by angle degrees, filling the corners with
// background (a hex colour or Dominant; white when omitted).
func (i *Image) Rotate(angle float64, background ...string) *Image {
	return i.Transform(Rotate{angle, first(background)})
}

// Scale scales down to fit inside width × height, keeping the aspect ratio
// and never upscaling. A dimension of 0 or less is unconstrained; at least
// one must be set.
func (i *Image) Scale(width, height int) *Image {
	if width <= 0 && height <= 0 {
		return i.withErr(fmt.Errorf("%w: at least one scale dimension must be specified", ErrInvalidArgument))
	}
	return i.Transform(Scale{max(0, width), max(0, height)})
}

// Orient applies the EXIF orientation.
func (i *Image) Orient() *Image { return i.Transform(Orient{}) }

// Blur blurs by amount (0–100, default 5).
func (i *Image) Blur(amount ...int) *Image {
	return i.Transform(Blur{clamp(optInt(amount, 5), 0, 100)})
}

// Grayscale converts to grayscale.
func (i *Image) Grayscale() *Image { return i.Transform(Grayscale{}) }

// Sharpen sharpens by amount (0–100, default 10).
func (i *Image) Sharpen(amount ...int) *Image {
	return i.Transform(Sharpen{clamp(optInt(amount, 10), 0, 100)})
}

// Brightness changes the brightness by amount (-100–100).
func (i *Image) Brightness(amount int) *Image {
	return i.Transform(Brightness{clamp(amount, -100, 100)})
}

// Contrast changes the contrast by amount (-100–100).
func (i *Image) Contrast(amount int) *Image {
	return i.Transform(Contrast{clamp(amount, -100, 100)})
}

// FlipVertically mirrors top to bottom.
func (i *Image) FlipVertically() *Image { return i.Transform(FlipVertically{}) }

// FlipHorizontally mirrors left to right.
func (i *Image) FlipHorizontally() *Image { return i.Transform(FlipHorizontally{}) }

// Flip mirrors top to bottom (FlipVertically).
func (i *Image) Flip() *Image { return i.FlipVertically() }

// Flop mirrors left to right (FlipHorizontally).
func (i *Image) Flop() *Image { return i.FlipHorizontally() }

// Optimize sets the output format (WebP when omitted) and the default
// quality. The default "pure" driver does not encode WebP: with it, pass
// a format it encodes (Optimize(image.JPEG)) or the output fails with
// ErrUnsupportedFormat.
func (i *Image) Optimize(format ...Format) *Image {
	f := WebP
	if len(format) > 0 {
		f = format[0]
	}
	return i.ToFormat(f).Quality(DefaultQuality)
}

// Quality sets the output quality (1–100).
func (i *Image) Quality(q int) *Image {
	c := i.clone()
	c.pipeline.Output.Quality = clamp(q, 1, 100)
	return c
}

// ToFormat sets the output format; heif is normalised to heic.
func (i *Image) ToFormat(f Format) *Image {
	f, err := parseFormat(f)
	if err != nil {
		return i.withErr(err)
	}
	c := i.clone()
	c.pipeline.Output.Format = f
	return c
}

// ToWebp converts to WebP.
func (i *Image) ToWebp() *Image { return i.ToFormat(WebP) }

// ToJpg converts to JPEG.
func (i *Image) ToJpg() *Image { return i.ToFormat(JPG) }

// ToJpeg converts to JPEG.
func (i *Image) ToJpeg() *Image { return i.ToJpg() }

// ToPng converts to PNG.
func (i *Image) ToPng() *Image { return i.ToFormat(PNG) }

// ToGif converts to GIF.
func (i *Image) ToGif() *Image { return i.ToFormat(GIF) }

// ToAvif converts to AVIF.
func (i *Image) ToAvif() *Image { return i.ToFormat(AVIF) }

// ToHeic converts to HEIC.
func (i *Image) ToHeic() *Image { return i.ToFormat(HEIC) }

// ToJxl converts to JPEG XL.
func (i *Image) ToJxl() *Image { return i.ToFormat(JXL) }

// ToBmp converts to BMP.
func (i *Image) ToBmp() *Image { return i.ToFormat(BMP) }

// Using selects the driver that processes the image.
func (i *Image) Using(driver string) *Image {
	c := i.clone()
	c.driver = driver
	return c
}

// When applies fn when cond is true (Conditionable).
func (i *Image) When(cond bool, fn func(*Image) *Image) *Image {
	if cond {
		return fn(i)
	}
	return i
}

// Unless applies fn when cond is false.
func (i *Image) Unless(cond bool, fn func(*Image) *Image) *Image { return i.When(!cond, fn) }

// Pipeline returns a copy of the pending pipeline.
func (i *Image) Pipeline() Pipeline { return i.pipeline.clone() }

// DriverName returns the driver chosen with Using, or "" for the default.
func (i *Image) DriverName() string { return i.driver }

// Err returns the error recorded by an invalid builder call, if any.
func (i *Image) Err() error { return i.err }

// File returns the uploaded file the image came from, or nil.
func (i *Image) File() Upload { return i.file }

func (i *Image) resolveDriver() (Driver, error) {
	m := i.m
	if m == nil {
		m = Default()
	}
	if i.driver != "" {
		return m.Driver(i.driver)
	}
	return m.Driver()
}

// ToBytes processes the pipeline and returns the encoded image. Without
// changes it returns the original bytes. The result is cached and must not
// be modified.
func (i *Image) ToBytes(ctx context.Context) ([]byte, error) {
	if i.err != nil {
		return nil, i.err
	}
	if i.st.done.Load() {
		return i.st.out, nil
	}
	if !i.pipeline.HasChanges() {
		return i.src.get(ctx)
	}
	i.st.mu.Lock()
	defer i.st.mu.Unlock()
	if i.st.done.Load() {
		return i.st.out, nil
	}
	data, err := i.src.get(ctx)
	if err != nil {
		return nil, err
	}
	d, err := i.resolveDriver()
	if err != nil {
		return nil, err
	}
	out, err := d.Process(ctx, data, i.pipeline)
	if err != nil {
		return nil, wrapProcess(err)
	}
	i.st.out = out
	i.st.done.Store(true)
	return out, nil
}

// Encode processes the image and writes it to w.
func (i *Image) Encode(ctx context.Context, w io.Writer) error {
	b, err := i.ToBytes(ctx)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

// ToBase64 returns the processed image base64-encoded.
func (i *Image) ToBase64(ctx context.Context) (string, error) {
	b, err := i.ToBytes(ctx)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// ToDataURI returns the processed image as a data: URI.
func (i *Image) ToDataURI(ctx context.Context) (string, error) {
	b, err := i.ToBytes(ctx)
	if err != nil {
		return "", err
	}
	return "data:" + DetectMimeType(b) + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

// MimeType returns the MIME type of the processed image.
func (i *Image) MimeType(ctx context.Context) (string, error) {
	b, err := i.ToBytes(ctx)
	if err != nil {
		return "", err
	}
	return DetectMimeType(b), nil
}

// Extension returns the file extension of the processed image ("bin" when
// unknown).
func (i *Image) Extension(ctx context.Context) (string, error) {
	t, err := i.MimeType(ctx)
	if err != nil {
		return "", err
	}
	return extensionFor(t), nil
}

// Dimensions returns the width and height of the processed image, read
// from its header where possible. HEIC, AVIF and JPEG XL are measured by
// the driver.
func (i *Image) Dimensions(ctx context.Context) (width, height int, err error) {
	b, err := i.ToBytes(ctx)
	if err != nil {
		return 0, 0, err
	}
	switch DetectMimeType(b) {
	case "image/heic", "image/heif", "image/avif", "image/jxl":
		if d, derr := i.resolveDriver(); derr == nil {
			if w, h, derr := d.Dimensions(ctx, b); derr == nil {
				return w, h, nil
			}
		}
	}
	cfg, _, err := stdimage.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", ErrNoDimensions, err)
	}
	return cfg.Width, cfg.Height, nil
}

// Width returns the processed image's width.
func (i *Image) Width(ctx context.Context) (int, error) {
	w, _, err := i.Dimensions(ctx)
	return w, err
}

// Height returns the processed image's height.
func (i *Image) Height(ctx context.Context) (int, error) {
	_, h, err := i.Dimensions(ctx)
	return h, err
}

// DominantColor returns the processed image's average colour as
// "#rrggbb", ignoring alpha.
func (i *Image) DominantColor(ctx context.Context) (string, error) {
	b, err := i.ToBytes(ctx)
	if err != nil {
		return "", err
	}
	d, err := i.resolveDriver()
	if err != nil {
		return "", err
	}
	c, err := d.DominantColor(ctx, b)
	return c, wrapProcess(err)
}

// HashName returns a random 40-character name with the processed image's
// extension, under dir when given. The random part is fixed per *Image.
func (i *Image) HashName(ctx context.Context, dir ...string) (string, error) {
	ext, err := i.Extension(ctx)
	if err != nil {
		return "", err
	}
	i.st.hashOnce.Do(func() { i.st.hash = str.Random(40) })
	name := i.st.hash + "." + ext
	if d := first(dir); d != "" {
		return d + "/" + name, nil
	}
	return name, nil
}

// Store writes the processed image to dir on a storage disk under a hashed
// name and returns its path; disk defaults to the default disk.
func (i *Image) Store(ctx context.Context, dir string, disk ...string) (string, error) {
	return i.store(ctx, dir, "", first(disk), false)
}

// StorePublicly is Store with public visibility.
func (i *Image) StorePublicly(ctx context.Context, dir string, disk ...string) (string, error) {
	return i.store(ctx, dir, "", first(disk), true)
}

// StoreAs writes the processed image to dir/name on a storage disk and
// returns its path. dir may be empty.
func (i *Image) StoreAs(ctx context.Context, dir, name string, disk ...string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("%w: a file name is required", ErrInvalidArgument)
	}
	return i.store(ctx, dir, name, first(disk), false)
}

// StorePubliclyAs is StoreAs with public visibility.
func (i *Image) StorePubliclyAs(ctx context.Context, dir, name string, disk ...string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("%w: a file name is required", ErrInvalidArgument)
	}
	return i.store(ctx, dir, name, first(disk), true)
}

func (i *Image) store(ctx context.Context, dir, name, disk string, public bool) (string, error) {
	if name == "" {
		var err error
		if name, err = i.HashName(ctx); err != nil {
			return "", err
		}
	}
	b, err := i.ToBytes(ctx)
	if err != nil {
		return "", err
	}
	m := i.m
	if m == nil {
		m = Default()
	}
	d, err := m.disk(ctx, disk)
	if err != nil {
		return "", err
	}
	path := strings.Trim(strings.Trim(dir, "/")+"/"+name, "/")
	if err := d.Write(ctx, path, b, public); err != nil {
		return "", err
	}
	return path, nil
}

// ServeHTTP writes the processed image with its Content-Type
// (the source's toResponse); a processing failure is a 500.
func (i *Image) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, err := i.ToBytes(r.Context())
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", DetectMimeType(b))
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(b)
	}
}

// MarshalJSON refuses to serialize an image, as the source does.
func (i *Image) MarshalJSON() ([]byte, error) { return nil, ErrNotSerializable }

func optInt(v []int, def int) int {
	if len(v) > 0 {
		return v[0]
	}
	return def
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }
