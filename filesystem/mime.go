package filesystem

import (
	"mime"
	stdhttp "net/http"
	"path"
	"strings"
)

// inconclusive are the detected types that say little about a file:
// Flysystem's FinfoMimeTypeDetector falls back to the extension for them.
var inconclusive = map[string]bool{
	"application/x-empty":      true,
	"text/plain":               true,
	"text/x-asm":               true,
	"application/octet-stream": true,
	"inode/x-empty":            true,
}

// extensionTypes are common types by extension, so detection does not
// depend on the system's mime tables.
var extensionTypes = map[string]string{
	"txt": "text/plain", "html": "text/html", "htm": "text/html", "css": "text/css",
	"csv": "text/csv", "js": "text/javascript", "mjs": "text/javascript", "json": "application/json",
	"xml": "application/xml", "md": "text/markdown", "svg": "image/svg+xml",
	"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif",
	"webp": "image/webp", "avif": "image/avif", "bmp": "image/bmp", "ico": "image/vnd.microsoft.icon",
	"pdf": "application/pdf", "zip": "application/zip", "gz": "application/gzip",
	"mp3": "audio/mpeg", "wav": "audio/wav", "ogg": "audio/ogg", "mp4": "video/mp4",
	"webm": "video/webm", "woff": "font/woff", "woff2": "font/woff2", "wasm": "application/wasm",
}

// MimeTypeByExtension returns the content type of a path's extension, or
// "" when it is unknown.
func MimeTypeByExtension(p string) string {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(p), "."))
	if ext == "" {
		return ""
	}
	if t, ok := extensionTypes[ext]; ok {
		return t
	}
	if t := mime.TypeByExtension("." + ext); t != "" {
		mt, _, err := mime.ParseMediaType(t)
		if err == nil {
			return mt
		}
	}
	return ""
}

// DetectMimeType detects the content type of a file from the first bytes
// of its content; for an inconclusive result (plain text, empty, binary)
// the extension decides when it is known.
func DetectMimeType(p string, head []byte) string {
	detected := "application/x-empty"
	if len(head) > 0 {
		detected, _, _ = mime.ParseMediaType(stdhttp.DetectContentType(head))
	}
	if inconclusive[detected] {
		if t := MimeTypeByExtension(p); t != "" {
			return t
		}
	}
	return detected
}
