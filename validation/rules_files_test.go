package validation

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

func pngBytes(t testing.TB, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.White)
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpegBytes(t testing.TB, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func gifBytes(t testing.TB, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.Encode(&b, image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.Black, color.White}), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const svgDoc = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`

// Cases ported from tests/Validation/ValidationValidatorTest.php
// (testValidateFile, testValidateImage, testValidateImageDoesNotAllowPhpExtensionsOnImageMime,
// testValidateMimetypes, testValidateMime, testValidateExtension,
// testValidateImageDimensions, testValidateSize/Max/Min with files).
func TestFileRules(t *testing.T) {
	png1 := upload(t, "photo.png", pngBytes(t, 3, 2))
	jpg := upload(t, "photo.jpg", jpegBytes(t, 4, 4))
	gf := upload(t, "anim.gif", gifBytes(t, 2, 2))
	svg := upload(t, "logo.svg", []byte(svgDoc))
	txt := upload(t, "notes.txt", []byte("hello world"))
	phpImg := upload(t, "shell.php", pngBytes(t, 1, 1))
	pdf := upload(t, "doc.pdf", []byte("%PDF-1.4\n%...."))
	avif := upload(t, "a.avif", append([]byte{0, 0, 0, 0x1c}, []byte("ftypavif\x00\x00\x00\x00")...))
	heic := upload(t, "a.heic", append([]byte{0, 0, 0, 0x1c}, []byte("ftypheic\x00\x00\x00\x00")...))
	heif := upload(t, "a.heif", append([]byte{0, 0, 0, 0x1c}, []byte("ftypmif1\x00\x00\x00\x00")...))
	unknown := upload(t, "a.bin", []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12})
	big := upload(t, "big.txt", bytes.Repeat([]byte("a"), 3*1024))

	runCases(t, []ruleCase{
		{"file", X(png1), true},
		{"file", X("not a file"), false},
		{"file", X((*http.UploadedFile)(nil)), false},
		{"image", X(png1), true},
		{"image", X(jpg), true},
		{"image", X(gf), true},
		{"image", X(avif), true},
		{"image", X(heic), true},
		{"image", X(heif), true},
		{"image", X(txt), false},
		{"image", X(svg), false},
		{"image:allow_svg", X(svg), true},
		{"image", X(phpImg), false},
		{"image", X("x.png"), false},
		{"mimes:png", X(png1), true},
		{"mimes:jpeg", X(jpg), true},
		{"mimes:jpg", X(jpg), true},
		{"mimes:pdf", X(pdf), true},
		{"mimes:txt", X(txt), true},
		{"mimes:png", X(txt), false},
		{"mimes:png", X(phpImg), false},
		{"mimes:png,php", X(phpImg), true},
		{"mimes:bin", X(unknown), false},
		{"mimetypes:image/png", X(png1), true},
		{"mimetypes:image/*", X(jpg), true},
		{"mimetypes:image/jpeg", X(png1), false},
		{"mimetypes:image/svg+xml", X(svg), true},
		{"mimetypes:text/plain", X(txt), true},
		{"mimetypes:image/png", X(phpImg), false},
		{"mimetypes:image/png", X("x"), false},
		{"extensions:png", X(png1), true},
		{"extensions:jpg,png", X(jpg), true},
		{"extensions:png", X(jpg), false},
		{"extensions:php", X(phpImg), true},
		{"extensions:png", X(1.0), false},
		// sizes are kilobytes
		{"file|max:2", X(big), false},
		{"file|max:3", X(big), true},
		{"file|min:3", X(big), true},
		{"file|size:3", X(big), true},
		{"file|between:1,2", X(big), false},
		// testValidateImageDimensions
		{"dimensions:min_width=1", X(png1), true},
		{"dimensions:min_width=5", X(png1), false},
		{"dimensions:max_width=2", X(png1), false},
		{"dimensions:width=3,height=2", X(png1), true},
		{"dimensions:width=3,height=3", X(png1), false},
		{"dimensions:width=2", X(png1), false},
		{"dimensions:min_height=3", X(png1), false},
		{"dimensions:max_height=1", X(png1), false},
		{"dimensions:max_height=2", X(png1), true},
		{"dimensions:ratio=3/2", X(png1), true},
		{"dimensions:ratio=1.5", X(png1), true},
		{"dimensions:ratio=1", X(png1), false},
		{"dimensions:min_ratio=1", X(png1), true},
		{"dimensions:min_ratio=2", X(png1), false},
		{"dimensions:max_ratio=1", X(png1), false},
		{"dimensions:max_ratio=2/1", X(png1), true},
		{"dimensions:ratio=0/1", X(jpg), true},
		{"dimensions:ratio=1/0", X(jpg), true},
		{"dimensions:width=4", X(jpg), true},
		{"dimensions:width=2", X(gf), true},
		{"dimensions:width=1", X(txt), false},
		{"dimensions:width=1", X("x"), false},
		{"dimensions:width=1", X(svg), false},
		{"image:allow_svg|dimensions:width=1", X(svg), true},
		{"mimes:svg|dimensions:width=1", X(svg), true},
		{"mimetypes:image/svg+xml|dimensions:width=1", X(svg), true},
		// encoding reads file contents
		{"encoding:utf-8", X(txt), true},
		{"encoding:ascii", X(png1), false},
	})
	for _, bad := range []string{"dimensions:width=a", "dimensions:ratio=a/b", "dimensions:ratio=1/b", "dimensions:depth=3"} {
		if _, err := (Rules{"x": bad}).Compile(); err == nil {
			t.Errorf("%s compiled", bad)
		}
	}
	if guessExtension(upload(t, "a.css", []byte("body { color: red }"))) != "txt" {
		t.Error("text sniffing")
	}
	if guessExtension(upload(t, "a.ogg", []byte("OggS\x00\x02\x00\x00\x00\x00\x00\x00\x00\x00"))) == "" {
		t.Error("ogg sniffing")
	}
}

func TestFileHelpersWithoutState(t *testing.T) {
	// Rules called directly, without Prepare, prepare their arguments lazily.
	f := upload(t, "a.png", pngBytes(t, 2, 2))
	v := NewValue(testCtx(), "x", f, true, X(f))
	if !ruleDimensions(v, &Params{Args: []string{"width=2"}}) {
		t.Error("lazy dimensions")
	}
	if ruleDimensions(v, &Params{Args: []string{"bogus=2"}}) {
		t.Error("bad dimensions accepted")
	}
	if !ruleEmail(NewValue(testCtx(), "x", "a@b.co", true, nil), &Params{Args: []string{"filter"}}) {
		t.Error("lazy email")
	}
	if ruleEmail(NewValue(testCtx(), "x", "a@b.co", true, nil), &Params{Args: []string{"bogus"}}) {
		t.Error("bad email mode accepted")
	}
	if !ruleUUID(NewValue(testCtx(), "x", "a0a2a2d2-0b87-4a18-83f2-2529882be2de", true, nil), &Params{Args: []string{"4"}}) {
		t.Error("lazy uuid")
	}
	if ruleUUID(NewValue(testCtx(), "x", "a0a2a2d2-0b87-4a18-83f2-2529882be2de", true, nil), &Params{Args: []string{"x"}}) {
		t.Error("bad uuid accepted")
	}
	if !ruleTimezone(NewValue(testCtx(), "x", "UTC", true, nil), &Params{}) {
		t.Error("lazy timezone")
	}
	if ruleTimezone(NewValue(testCtx(), "x", "UTC", true, nil), &Params{Args: []string{"mars"}}) {
		t.Error("bad timezone accepted")
	}
	if regexRule(true)(NewValue(testCtx(), "x", "a", true, nil), &Params{Args: []string{"/a/"}}) != true {
		t.Error("lazy regex")
	}
	if regexRule(true)(NewValue(testCtx(), "x", "a", true, nil), &Params{Args: []string{"bad"}}) {
		t.Error("bad regex accepted")
	}
}
