package filesystem

import (
	"context"
	"mime/multipart"
	"strings"
)

// File is a file to store with PutFile: an upload (*http.UploadedFile)
// or a local file (http.NewFile), the source framework's File and
// UploadedFile.
type File interface {
	// Open opens the content.
	Open() (multipart.File, error)
	// HashName returns a random name with the guessed extension.
	HashName() string
}

// PutFile stores f in dir under its HashName and returns the stored
// path: the source framework's putFile.
//
//	path, err := disk.PutFile(c, "avatars", upload)
func (a *Adapter) PutFile(ctx context.Context, dir string, f File, opts ...PutOption) (string, error) {
	return a.PutFileAs(ctx, dir, f, f.HashName(), opts...)
}

// PutFileAs stores f in dir under name and returns the stored path
// ("dir/name"): the source framework's putFileAs.
func (a *Adapter) PutFileAs(ctx context.Context, dir string, f File, name string, opts ...PutOption) (string, error) {
	src, err := f.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()
	p := strings.Trim(dir+"/"+name, "/")
	if err := a.Put(ctx, p, src, opts...); err != nil {
		return "", err
	}
	return p, nil
}
