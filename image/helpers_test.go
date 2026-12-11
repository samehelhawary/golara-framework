package image

import (
	"bytes"
	"context"
	"encoding/binary"
	stdimage "image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"sync"
	"testing"
)

var ctx = context.Background()

// fakeJPEG is UploadedFile::fake()->image(): a w × h JPEG.
func fakeJPEG(t testing.TB, w, h int) []byte {
	t.Helper()
	img := stdimage.NewNRGBA(stdimage.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 255 / max(1, w)), uint8(y * 255 / max(1, h)), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// solidPNG is a w × h PNG of one colour.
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

// quadrantJPEG is a w × h JPEG, red in its top-left quadrant and blue
// elsewhere, with an EXIF orientation when o > 0.
func quadrantJPEG(t testing.TB, w, h, o int, bo binary.AppendByteOrder) []byte {
	t.Helper()
	img := stdimage.NewNRGBA(stdimage.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{0, 0, 255, 255}
			if x < w/2 && y < h/2 {
				c = color.NRGBA{255, 0, 0, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	if o == 0 {
		return b
	}
	return withExif(b, o, bo)
}

// withExif inserts an APP1 Exif segment with the orientation after SOI.
func withExif(jpg []byte, o int, bo binary.AppendByteOrder) []byte {
	var tiff []byte
	if bo == binary.AppendByteOrder(binary.LittleEndian) {
		tiff = append(tiff, 'I', 'I')
	} else {
		tiff = append(tiff, 'M', 'M')
	}
	tiff = bo.AppendUint16(tiff, 42)
	tiff = bo.AppendUint32(tiff, 8)
	tiff = bo.AppendUint16(tiff, 2) // two entries: an unrelated tag first
	tiff = bo.AppendUint16(tiff, 0x010F)
	tiff = bo.AppendUint16(tiff, 2)
	tiff = bo.AppendUint32(tiff, 4)
	tiff = append(tiff, 'a', 'c', 'm', 0)
	tiff = bo.AppendUint16(tiff, 0x0112)
	tiff = bo.AppendUint16(tiff, 3)
	tiff = bo.AppendUint32(tiff, 1)
	tiff = bo.AppendUint16(tiff, uint16(o))
	tiff = append(tiff, 0, 0)
	tiff = bo.AppendUint32(tiff, 0)
	seg := append([]byte("Exif\x00\x00"), tiff...)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, 0xFF, 0xE1)
	out = binary.BigEndian.AppendUint16(out, uint16(len(seg)+2))
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

func dims(t testing.TB, b []byte) (int, int, string) {
	t.Helper()
	cfg, format, err := stdimage.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("decode config: %v", err)
	}
	return cfg.Width, cfg.Height, format
}

func decode(t testing.TB, b []byte) stdimage.Image {
	t.Helper()
	img, _, err := stdimage.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// memDisk is an in-memory Disk.
type memDisk struct {
	mu     sync.Mutex
	files  map[string][]byte
	public map[string]bool
	reads  int
}

func newMemDisk() *memDisk { return &memDisk{files: map[string][]byte{}, public: map[string]bool{}} }

func (d *memDisk) Get(_ context.Context, path string) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reads++
	b, ok := d.files[path]
	if !ok {
		return nil, errNotFound
	}
	return b, nil
}

func (d *memDisk) Write(_ context.Context, path string, data []byte, public bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.files[path] = bytes.Clone(data)
	d.public[path] = public
	return nil
}

type testErr string

func (e testErr) Error() string { return string(e) }

const errNotFound = testErr("not found")

// upload is an Upload over bytes.
type upload struct {
	data  []byte
	opens int
}

type readCloser struct{ *bytes.Reader }

func (readCloser) Close() error { return nil }

func (u *upload) Open() (multipart.File, error) {
	u.opens++
	return readCloser{bytes.NewReader(u.data)}, nil
}
