package mail

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Attachment is a file attached to a mailable (the source framework's
// Illuminate\Mail\Attachment): from a path, a storage disk or data,
// optionally renamed (As) and typed (WithMime).
type Attachment struct {
	name, mime string
	path       string
	storage    bool
	disk       string
	data       func(ctx context.Context) ([]byte, error)
	// fromData keeps what the data came from for assertions.
	raw []byte
}

// Attachable is a value that can be attached, such as a model holding a
// file (the source framework's Attachable contract).
type Attachable interface {
	ToMailAttachment() Attachment
}

// AttachmentFromPath attaches the file at path.
func AttachmentFromPath(path string) Attachment { return Attachment{path: path} }

// AttachmentFromData attaches what fn returns, as a file named name.
func AttachmentFromData(fn func(ctx context.Context) ([]byte, error), name string) Attachment {
	return Attachment{data: fn, name: name}
}

// AttachmentFromBytes attaches data as a file named name.
func AttachmentFromBytes(data []byte, name string) Attachment {
	return Attachment{data: func(context.Context) ([]byte, error) { return data, nil }, name: name, raw: data}
}

// AttachmentFromStorage attaches the file at path on the default
// filesystem disk.
func AttachmentFromStorage(path string) Attachment { return Attachment{path: path, storage: true} }

// AttachmentFromStorageDisk attaches the file at path on the disk.
func AttachmentFromStorageDisk(disk, path string) Attachment {
	return Attachment{path: path, storage: true, disk: disk}
}

// As names the attached file.
func (a Attachment) As(name string) Attachment {
	a.name = name
	return a
}

// WithMime sets the attached file's MIME type.
func (a Attachment) WithMime(mime string) Attachment {
	a.mime = mime
	return a
}

// Name is the attached file's name ("" until set, for path attachments
// the base name of the path is used).
func (a Attachment) Name() string { return a.name }

// Mime is the MIME type set with WithMime.
func (a Attachment) Mime() string { return a.mime }

// Path is the path the attachment reads, on its disk for storage
// attachments.
func (a Attachment) Path() string { return a.path }

// Disk is the disk of a storage attachment ("" for the default disk).
func (a Attachment) Disk() string { return a.disk }

// IsStorage reports whether the attachment reads a storage disk.
func (a Attachment) IsStorage() bool { return a.storage }

// StorageDisk is the part of a filesystem disk storage attachments read
// (*filesystem.Adapter implements it).
type StorageDisk interface {
	Get(ctx context.Context, path string) ([]byte, error)
	MimeType(ctx context.Context, path string) (string, error)
}

// ErrNoStorage is returned for a storage attachment when the mailer has
// no disks (see WithStorage).
var ErrNoStorage = errors.New("mail: no filesystem disks for storage attachments")

// resolve reads the attachment into a part.
func (a Attachment) resolve(ctx context.Context, disks func(name string) (StorageDisk, error)) (*Part, error) {
	p := &Part{Filename: a.name, ContentType: a.mime}
	switch {
	case a.data != nil:
		data, err := a.data(ctx)
		if err != nil {
			return nil, fmt.Errorf("mail: attachment %s: %w", a.name, err)
		}
		p.Data = data
	case a.storage:
		if disks == nil {
			return nil, ErrNoStorage
		}
		d, err := disks(a.disk)
		if err != nil {
			return nil, fmt.Errorf("mail: attachment %s: %w", a.path, err)
		}
		if p.Data, err = d.Get(ctx, a.path); err != nil {
			return nil, fmt.Errorf("mail: attachment %s: %w", a.path, err)
		}
		if p.ContentType == "" {
			p.ContentType, _ = d.MimeType(ctx, a.path)
		}
	default:
		data, err := os.ReadFile(a.path)
		if err != nil {
			return nil, fmt.Errorf("mail: attachment: %w", err)
		}
		p.Data = data
	}
	if p.Filename == "" {
		p.Filename = filepath.Base(filepath.FromSlash(a.path))
	}
	p.ContentType = guessType(p.Filename, p.ContentType, p.Data)
	return p, nil
}

// equivalent reports whether a and b attach the same file (the source
// framework's Attachment::isEquivalent for hasAttachment).
func (a Attachment) equivalent(b Attachment) bool {
	if a.storage != b.storage || a.path != b.path || a.disk != b.disk {
		return false
	}
	if (a.raw != nil) != (b.raw != nil) || (a.raw != nil && string(a.raw) != string(b.raw)) {
		return false
	}
	return (b.name == "" || a.name == b.name) && (b.mime == "" || a.mime == b.mime)
}
