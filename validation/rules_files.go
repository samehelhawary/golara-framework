package validation

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif" // register decoders for the dimensions rule
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"mime"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
)

func init() {
	registerRule(ruleDef{Name: "file", Fn: func(v *Value, _ *Params) bool { _, ok := fileOf(v.Value); return ok }})
	registerRule(ruleDef{Name: "image", Fn: ruleImage, MaxArgs: 1})
	registerRule(ruleDef{Name: "mimes", Fn: ruleMimes, MinArgs: 1, MaxArgs: -1})
	registerRule(ruleDef{Name: "mimetypes", Fn: ruleMimetypes, MinArgs: 1, MaxArgs: -1})
	registerRule(ruleDef{Name: "extensions", Fn: ruleExtensions, MinArgs: 1, MaxArgs: -1})
	registerRule(ruleDef{Name: "dimensions", Fn: ruleDimensions, MinArgs: 1, MaxArgs: -1, Prepare: prepareDimensions})
}

func fileOf(v any) (*http.UploadedFile, bool) {
	f, ok := v.(*http.UploadedFile)
	return f, ok && f != nil && f.Header() != nil
}

func readAll(f *http.UploadedFile) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

// head returns the first bytes of the file, for content sniffing.
func head(f *http.UploadedFile, n int) []byte {
	r, err := f.Open()
	if err != nil {
		return nil
	}
	defer r.Close()
	buf := make([]byte, n)
	m, _ := io.ReadFull(r, buf)
	return buf[:m]
}

// fileMime is the file's content type as PHP's finfo reports it: the
// sniffed type, refined for the formats Go's sniffer does not know (SVG,
// AVIF, HEIC).
func fileMime(f *http.UploadedFile) string {
	mt := f.MimeType()
	switch mt {
	case "text/xml", "text/plain", "application/xml", "text/html":
		if bytes.Contains(bytes.ToLower(head(f, 1024)), []byte("<svg")) {
			return "image/svg+xml"
		}
	case "application/octet-stream":
		if h := head(f, 12); len(h) >= 12 && string(h[4:8]) == "ftyp" {
			switch string(h[8:12]) {
			case "avif", "avis":
				return "image/avif"
			case "heic", "heix", "hevc", "hevx":
				return "image/heic"
			case "mif1", "msf1":
				return "image/heif"
			}
		}
	}
	return mt
}

// mimeExtensions maps content types to the extension guessExtension gives.
var mimeExtensions = map[string]string{
	"image/jpeg": "jpg", "image/png": "png", "image/gif": "gif", "image/webp": "webp",
	"image/bmp": "bmp", "image/x-ms-bmp": "bmp", "image/avif": "avif", "image/heic": "heic",
	"image/heif": "heif", "image/svg+xml": "svg", "image/x-icon": "ico", "image/vnd.microsoft.icon": "ico",
	"application/pdf": "pdf", "application/zip": "zip", "application/x-gzip": "gz", "application/gzip": "gz",
	"application/json": "json", "text/plain": "txt", "text/html": "html", "text/css": "css",
	"text/csv": "csv", "text/xml": "xml", "application/xml": "xml", "text/javascript": "js",
	"audio/mpeg": "mp3", "audio/wave": "wav", "audio/wav": "wav", "audio/ogg": "oga", "application/ogg": "ogx",
	"video/mp4": "mp4", "video/webm": "webm", "video/avi": "avi", "font/woff": "woff", "font/woff2": "woff2",
	"font/ttf": "ttf", "font/otf": "otf", "application/vnd.ms-fontobject": "eot", "application/wasm": "wasm",
	"application/x-rar-compressed": "rar", "application/x-7z-compressed": "7z",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   "docx",
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         "xlsx",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": "pptx",
	"application/vnd.oasis.opendocument.text":                                   "odt",
	"application/vnd.oasis.opendocument.spreadsheet":                            "ods",
	"application/vnd.oasis.opendocument.presentation":                           "odp",
	"application/epub+zip": "epub",
}

// guessExtension is the extension for the file's sniffed content type, or
// "" when the type is unknown.
func guessExtension(f *http.UploadedFile) string {
	mt := fileMime(f)
	if ext, ok := mimeExtensions[mt]; ok {
		return ext
	}
	if mt == "application/octet-stream" {
		return ""
	}
	if exts, err := mime.ExtensionsByType(mt); err == nil && len(exts) > 0 {
		return strings.TrimPrefix(exts[0], ".")
	}
	return ""
}

var phpExtensions = []string{"php", "php3", "php4", "php5", "php7", "php8", "phtml", "phar"}

// Source: ValidatesAttributes::shouldBlockPhpUpload
func blocksPHPUpload(f *http.UploadedFile, params []string) bool {
	if slices.Contains(params, "php") {
		return false
	}
	return slices.Contains(phpExtensions, strings.TrimSpace(strings.ToLower(f.ClientExtension())))
}

var imageMimes = []string{"jpg", "jpeg", "png", "gif", "bmp", "webp", "avif", "heic", "heif"}

// Source: ValidatesAttributes::validateImage
func ruleImage(v *Value, p *Params) bool {
	mimes := imageMimes
	if slices.Contains(p.Args, "allow_svg") {
		mimes = append(slices.Clip(mimes), "svg")
	}
	return checkMimes(v.Value, mimes)
}

// Source: ValidatesAttributes::validateMimes
func ruleMimes(v *Value, p *Params) bool { return checkMimes(v.Value, p.Args) }

func checkMimes(value any, params []string) bool {
	f, ok := fileOf(value)
	if !ok || blocksPHPUpload(f, params) {
		return false
	}
	if slices.Contains(params, "jpg") || slices.Contains(params, "jpeg") {
		params = append(slices.Clip(params), "jpg", "jpeg")
	}
	ext := guessExtension(f)
	return ext != "" && slices.Contains(params, ext)
}

// Source: ValidatesAttributes::validateMimetypes
func ruleMimetypes(v *Value, p *Params) bool {
	f, ok := fileOf(v.Value)
	if !ok || blocksPHPUpload(f, p.Args) {
		return false
	}
	mt := fileMime(f)
	family, _, _ := strings.Cut(mt, "/")
	return slices.Contains(p.Args, mt) || slices.Contains(p.Args, family+"/*")
}

// Source: ValidatesAttributes::validateExtensions
func ruleExtensions(v *Value, p *Params) bool {
	f, ok := fileOf(v.Value)
	if !ok || blocksPHPUpload(f, p.Args) {
		return false
	}
	return slices.Contains(p.Args, strings.ToLower(f.ClientExtension()))
}

// dimensionConstraints are the parsed dimensions arguments.
type dimensionConstraints map[string]string

func prepareDimensions(args []string) (any, error) {
	out := dimensionConstraints{}
	for _, a := range args {
		k, val, _ := strings.Cut(a, "=")
		k = strings.TrimSpace(k)
		switch k {
		case "width", "height", "min_width", "min_height", "max_width", "max_height":
			if _, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err != nil {
				return nil, fmt.Errorf("dimensions: %s must be a number", k)
			}
		case "ratio", "min_ratio", "max_ratio":
			if _, ok := parseRatio(val); !ok {
				return nil, fmt.Errorf("dimensions: invalid %s %q", k, val)
			}
		default:
			return nil, fmt.Errorf("dimensions: unknown constraint %q", k)
		}
		out[k] = strings.TrimSpace(val)
	}
	return out, nil
}

// parseRatio parses "3/2" or "1.5" (sscanf "%f/%d").
func parseRatio(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	num, den, hasDen := strings.Cut(s, "/")
	n, err := strconv.ParseFloat(strings.TrimSpace(num), 64)
	if err != nil {
		return 0, false
	}
	d := 1.0
	if hasDen {
		di, err := strconv.Atoi(strings.TrimSpace(den))
		if err != nil {
			return 0, false
		}
		if di != 0 {
			d = float64(di)
		}
	}
	if n == 0 {
		n = 1 // array_filter drops a zero numerator
	}
	return n / d, true
}

// Source: ValidatesAttributes::validateDimensions
func ruleDimensions(v *Value, p *Params) bool {
	f, ok := fileOf(v.Value)
	if !ok {
		return false
	}
	if mt := fileMime(f); mt == "image/svg+xml" || mt == "image/svg" {
		return allowsSVGDimensions(v)
	}
	r, err := f.Open()
	if err != nil {
		return false
	}
	cfg, _, err := image.DecodeConfig(r)
	_ = r.Close()
	if err != nil {
		return false
	}
	c, ok := p.State.(dimensionConstraints)
	if !ok {
		st, err := prepareDimensions(p.Args)
		if err != nil {
			return false
		}
		c = st.(dimensionConstraints)
	}
	w, h := float64(cfg.Width), float64(cfg.Height)
	num := func(k string) (float64, bool) {
		s, ok := c[k]
		if !ok {
			return 0, false
		}
		n, _ := strconv.ParseFloat(s, 64)
		return n, true
	}
	if n, ok := num("width"); ok && n != w {
		return false
	}
	if n, ok := num("min_width"); ok && n > w {
		return false
	}
	if n, ok := num("max_width"); ok && n < w {
		return false
	}
	if n, ok := num("height"); ok && n != h {
		return false
	}
	if n, ok := num("min_height"); ok && n > h {
		return false
	}
	if n, ok := num("max_height"); ok && n < h {
		return false
	}
	if h == 0 {
		return false
	}
	precision := 1 / (math.Max((w+h)/2, h) + 1)
	if s, ok := c["ratio"]; ok {
		r, _ := parseRatio(s)
		if math.Abs(r-w/h) > precision {
			return false
		}
	}
	if s, ok := c["min_ratio"]; ok {
		r, _ := parseRatio(s)
		if r-w/h > precision {
			return false
		}
	}
	if s, ok := c["max_ratio"]; ok {
		r, _ := parseRatio(s)
		if w/h-r > precision {
			return false
		}
	}
	return true
}

// Source: ValidatesAttributes::allowsSvgForDimensions
func allowsSVGDimensions(v *Value) bool {
	if args, ok := ruleArgsOf(v, v.Attribute, "image"); ok && slices.Contains(args, "allow_svg") {
		return true
	}
	if args, ok := ruleArgsOf(v, v.Attribute, "mimes"); ok {
		for _, a := range args {
			if strings.EqualFold(a, "svg") {
				return true
			}
		}
	}
	if args, ok := ruleArgsOf(v, v.Attribute, "mimetypes"); ok {
		for _, a := range args {
			if l := strings.ToLower(a); l == "image/svg+xml" || l == "image/svg" {
				return true
			}
		}
	}
	return false
}
