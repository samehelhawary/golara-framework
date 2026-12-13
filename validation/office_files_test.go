package validation_test

import (
	"archive/zip"
	"bytes"
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/http/httptest"
	"github.com/samehelhawary/golara-framework/validation"
)

// zipOf builds a zip archive of the named entries, in order.
func zipOf(t *testing.T, entries ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for i := 0; i < len(entries); i += 2 {
		w, err := zw.Create(entries[i])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(entries[i+1]))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Office documents are zip archives; their type comes from what the
// archive holds, so mimes:docx accepts a Word file.
func TestMimesRecognisesZipDocuments(t *testing.T) {
	docx := zipOf(t, "[Content_Types].xml", "<Types/>", "_rels/.rels", "<Relationships/>", "word/document.xml", "<w:document/>")
	xlsx := zipOf(t, "[Content_Types].xml", "<Types/>", "xl/workbook.xml", "<workbook/>")
	odt := zipOf(t, "mimetype", "application/vnd.oasis.opendocument.text", "content.xml", "<office:document-content/>")
	plain := zipOf(t, "notes.txt", "hello")

	cases := []struct {
		name  string
		body  []byte
		rule  string
		valid bool
		mime  string
	}{
		{"letter.docx", docx, "mimes:docx", true, "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
		{"sheet.xlsx", xlsx, "mimes:xlsx", true, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
		{"text.odt", odt, "mimes:odt", true, "application/vnd.oasis.opendocument.text"},
		{"letter.docx", docx, "mimes:zip", false, ""},
		{"archive.zip", plain, "mimes:zip", true, "application/zip"},
		{"archive.docx", plain, "mimes:docx", false, ""},
	}
	for _, tc := range cases {
		f := httptest.CreateFileWithContent(tc.name, tc.body)
		if tc.mime != "" && f.MimeType() != tc.mime {
			t.Errorf("%s: MimeType() = %q, want %q", tc.name, f.MimeType(), tc.mime)
		}
		res := validation.Rules{"doc": tc.rule}.MustCompile().Validate(context.Background(), map[string]any{"doc": f})
		if res.Passes() != tc.valid {
			t.Errorf("%s with %s: passes = %v, want %v (%v)", tc.name, tc.rule, res.Passes(), tc.valid, res.Err())
		}
	}
}
