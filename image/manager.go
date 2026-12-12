package image

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/http/client"
	"github.com/samehelhawary/golara-framework/support/manager"
)

// DefaultDriver is the driver used when the configuration names none. The
// source framework defaults to gd; Golara's pure-Go driver takes its place.
const DefaultDriver = "pure"

// ErrNoDisks is returned by the storage helpers when no DiskResolver is
// configured.
var ErrNoDisks = errors.New("image: no storage disks configured")

// Disk is the storage an image is read from and stored to. The filesystem
// package's disks are adapted to it when the app wires the image manager.
type Disk interface {
	Get(ctx context.Context, path string) ([]byte, error)
	Write(ctx context.Context, path string, data []byte, public bool) error
}

// DiskResolver resolves a disk name ("" for the default disk).
type DiskResolver func(ctx context.Context, name string) (Disk, error)

// Upload is an uploaded file; *http.UploadedFile implements it.
type Upload interface {
	Open() (multipart.File, error)
}

// Options configures a Manager.
type Options struct {
	// Default is the default driver name (images.default); "" means
	// DefaultDriver.
	Default string
	// MaxPixels bounds the images the pure driver decodes; 0 means
	// DefaultMaxPixels, a negative value disables the check.
	MaxPixels int64
	// Disks resolves storage disks for FromStorage and Store.
	Disks DiskResolver
	// HTTP is the client factory FromURL uses; nil means client.Default().
	HTTP *client.Factory
}

// Manager resolves image drivers and creates images (ImageManager).
type Manager struct {
	opts    Options
	drivers *manager.Manager[Driver]

	mu       sync.Mutex
	handlers map[string][]Handler
}

// NewManager returns a manager with the pure driver registered.
func NewManager(opts Options) *Manager {
	m := &Manager{opts: opts, handlers: map[string][]Handler{}}
	m.drivers = manager.New[Driver](func() string {
		if opts.Default != "" {
			return opts.Default
		}
		return DefaultDriver
	})
	m.Extend(DefaultDriver, func() (Driver, error) { return NewPure(PureOptions{MaxPixels: opts.MaxPixels}), nil })
	return m
}

// Extend registers a driver factory under name, replacing any earlier one.
func (m *Manager) Extend(name string, factory func() (Driver, error)) {
	m.drivers.Extend(name, func(string, map[string]any) (Driver, error) {
		d, err := factory()
		if err != nil {
			return nil, err
		}
		m.mu.Lock()
		for _, h := range m.handlers[name] {
			d.TransformUsing(h)
		}
		m.mu.Unlock()
		return d, nil
	})
	m.drivers.Forget(name)
}

// Driver returns the named driver, or the default one. Drivers are cached.
func (m *Manager) Driver(name ...string) (Driver, error) {
	d, err := m.drivers.Driver(name...)
	if errors.Is(err, manager.ErrDriverNotSupported) {
		n := m.DefaultDriverName()
		if len(name) > 0 && name[0] != "" {
			n = name[0]
		}
		return nil, fmt.Errorf("image: driver [%s] is not supported: %w", n, err)
	}
	return d, err
}

// DefaultDriverName returns the default driver name.
func (m *Manager) DefaultDriverName() string { return m.drivers.DefaultName() }

// SetDefaultDriver changes the default driver.
func (m *Manager) SetDefaultDriver(name string) { m.drivers.SetDefault(name) }

// TransformUsing registers a custom transformation handler for driver: it
// applies to the driver if it is already resolved and to every instance
// built later (ImageManager::transformUsing).
func (m *Manager) TransformUsing(driver string, h Handler) *Manager {
	m.mu.Lock()
	m.handlers[driver] = append(m.handlers[driver], h)
	m.mu.Unlock()
	if d, ok := m.drivers.Drivers()[driver]; ok {
		d.TransformUsing(h)
	}
	return m
}

// SetDisks sets the storage disk resolver.
func (m *Manager) SetDisks(r DiskResolver) { m.mu.Lock(); m.opts.Disks = r; m.mu.Unlock() }

func (m *Manager) disk(ctx context.Context, name string) (Disk, error) {
	m.mu.Lock()
	r := m.opts.Disks
	m.mu.Unlock()
	if r == nil {
		return nil, ErrNoDisks
	}
	return r(ctx, name)
}

// FromBytes creates an image from encoded bytes.
func (m *Manager) FromBytes(b []byte) *Image {
	return newImage(m, &source{data: b, ok: true}, nil)
}

// FromReader creates an image read lazily, at most once, from r
// (fromStream).
func (m *Manager) FromReader(r io.Reader) *Image {
	return newImage(m, &source{load: func(context.Context) ([]byte, error) {
		b, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		if len(b) == 0 {
			return nil, fmt.Errorf("%w: invalid stream image data", ErrInvalidData)
		}
		return b, nil
	}}, nil)
}

// FromBase64 creates an image from base64-encoded bytes, decoded lazily.
func (m *Manager) FromBase64(s string) *Image {
	return newImage(m, &source{load: func(context.Context) ([]byte, error) {
		b, err := base64.StdEncoding.Strict().DecodeString(s)
		if err != nil || len(b) == 0 {
			return nil, fmt.Errorf("%w: invalid base64 image data", ErrInvalidData)
		}
		return b, nil
	}}, nil)
}

// FromPath creates an image read lazily from a local file.
func (m *Manager) FromPath(path string) *Image {
	return newImage(m, &source{load: func(context.Context) ([]byte, error) { return os.ReadFile(path) }}, nil)
}

// FromStorage creates an image read lazily from a storage disk; disk
// defaults to the default disk.
func (m *Manager) FromStorage(path string, disk ...string) *Image {
	name := first(disk)
	return newImage(m, &source{load: func(ctx context.Context) ([]byte, error) {
		d, err := m.disk(ctx, name)
		if err != nil {
			return nil, err
		}
		return d.Get(ctx, path)
	}}, nil)
}

// FromUpload creates an image from an uploaded file, read lazily.
func (m *Manager) FromUpload(u Upload) *Image {
	return newImage(m, &source{load: func(context.Context) ([]byte, error) {
		f, err := u.Open()
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		return io.ReadAll(f)
	}}, u)
}

// FromURL creates an image fetched lazily, at most once, from url; an
// unsuccessful response is an error.
func (m *Manager) FromURL(url string) *Image {
	return newImage(m, &source{load: func(ctx context.Context) ([]byte, error) {
		f := m.opts.HTTP
		if f == nil {
			f = client.Default()
		}
		res, err := f.New().Get(ctx, url)
		if err != nil {
			return nil, err
		}
		if err := res.Throw(); err != nil {
			return nil, err
		}
		return bytes.Clone(res.Bytes()), nil
	}}, nil)
}

func first(s []string) string {
	if len(s) > 0 {
		return strings.TrimSpace(s[0])
	}
	return ""
}

// source holds an image's original bytes, loaded at most once: a failed
// load is retried by the next caller, as the source's ??= does.
type source struct {
	mu   sync.Mutex
	load func(ctx context.Context) ([]byte, error)
	data []byte
	ok   bool
}

func (s *source) get(ctx context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ok {
		return s.data, nil
	}
	b, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	s.data, s.ok, s.load = b, true, nil
	return b, nil
}

var defaultManager atomic.Pointer[Manager]

// Default returns the package-level manager the package functions use. The
// app replaces it at boot with SetDefault; it is not meant to be swapped
// in parallel tests.
func Default() *Manager {
	if m := defaultManager.Load(); m != nil {
		return m
	}
	defaultManager.CompareAndSwap(nil, NewManager(Options{}))
	return defaultManager.Load()
}

// SetDefault replaces the package-level manager.
// It returns the previous default, so a test can put it back.
func SetDefault(m *Manager) *Manager { return defaultManager.Swap(m) }

// FromBytes creates an image on the default manager.
func FromBytes(b []byte) *Image { return Default().FromBytes(b) }

// Read creates an image read lazily from r on the default manager.
func Read(r io.Reader) *Image { return Default().FromReader(r) }

// FromBase64 creates an image on the default manager.
func FromBase64(s string) *Image { return Default().FromBase64(s) }

// FromPath creates an image on the default manager.
func FromPath(path string) *Image { return Default().FromPath(path) }

// FromStorage creates an image on the default manager.
func FromStorage(path string, disk ...string) *Image { return Default().FromStorage(path, disk...) }

// FromUpload creates an image on the default manager.
func FromUpload(u Upload) *Image { return Default().FromUpload(u) }

// FromURL creates an image on the default manager.
func FromURL(url string) *Image { return Default().FromURL(url) }
