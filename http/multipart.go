package http

import (
	"bytes"
	stderrors "errors"
	"io"
	"mime"
	"mime/multipart"
	stdhttp "net/http"
	"net/url"
)

// parseMultipart parses a multipart body into r.MultipartForm, r.Form and
// r.PostForm, as r.ParseMultipartForm does, but without the file inputs
// that were sent without a file. A browser sends an empty part with
// filename="" for a file input left empty; Go's reader would make that a
// text field "", which a "file" rule then refuses. PHP drops such a part
// (UPLOAD_ERR_NO_FILE), so in the source framework the input is simply
// missing, and so it is here.
func parseMultipart(r *stdhttp.Request, maxMemory int64) error {
	mr, err := r.MultipartReader()
	if err != nil {
		return err
	}
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return err
	}
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		pw.CloseWithError(copyWithoutEmptyFiles(pw, mr, params["boundary"]))
	}()
	form, err := multipart.NewReader(pr, params["boundary"]).ReadForm(maxMemory)
	// Stop the copy if ReadForm gave up early, and wait for its end: the
	// body is not read after this returns.
	_ = pr.CloseWithError(io.ErrClosedPipe)
	<-done
	if err != nil {
		return err
	}
	if r.Form == nil {
		if err := r.ParseForm(); err != nil { // the query string
			return err
		}
	}
	if r.PostForm == nil {
		r.PostForm = url.Values{}
	}
	for k, v := range form.Value {
		r.Form[k] = append(r.Form[k], v...)
		r.PostForm[k] = append(r.PostForm[k], v...)
	}
	r.MultipartForm = form
	return nil
}

// copyWithoutEmptyFiles writes the parts of mr to w as a multipart body
// with the same boundary, leaving out file parts without a file name and
// without content.
func copyWithoutEmptyFiles(w io.Writer, mr *multipart.Reader, boundary string) error {
	mw := multipart.NewWriter(w)
	if err := mw.SetBoundary(boundary); err != nil {
		return err
	}
	for {
		p, err := mr.NextRawPart()
		if stderrors.Is(err, io.EOF) {
			return mw.Close()
		}
		if err != nil {
			return err
		}
		var body io.Reader = p
		if emptyFileInput(p) {
			// Only the first byte tells whether it is empty.
			var first [1]byte
			n, err := io.ReadFull(p, first[:])
			ended := stderrors.Is(err, io.EOF) || stderrors.Is(err, io.ErrUnexpectedEOF)
			if n == 0 && ended {
				continue
			}
			if err != nil && !ended {
				return err
			}
			body = io.MultiReader(bytes.NewReader(first[:n]), p)
		}
		dst, err := mw.CreatePart(p.Header)
		if err != nil {
			return err
		}
		if _, err := io.Copy(dst, body); err != nil {
			return err
		}
	}
}

// emptyFileInput reports whether p is a file part whose file name is
// empty: what a browser sends for a file input without a file.
func emptyFileInput(p *multipart.Part) bool {
	_, params, err := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
	if err != nil {
		return false
	}
	name, ok := params["filename"]
	return ok && name == ""
}
