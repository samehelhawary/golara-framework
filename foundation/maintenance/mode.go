package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/samehelhawary/golara-framework/support/manager"
)

// ErrNotActive is returned by Data when maintenance mode is not active.
var ErrNotActive = errors.New("maintenance: not active")

// Mode stores the maintenance state, the equivalent of the source
// framework's MaintenanceMode contract.
type Mode interface {
	// Activate puts the application into maintenance mode.
	Activate(ctx context.Context, p Payload) error
	// Deactivate takes the application out of maintenance mode. It is not an
	// error when maintenance mode is not active.
	Deactivate(ctx context.Context) error
	// Active reports whether maintenance mode is active.
	Active(ctx context.Context) (bool, error)
	// Data returns the payload given to Activate.
	Data(ctx context.Context) (Payload, error)
}

// DefaultFile is the down file path relative to the storage directory.
const DefaultFile = "framework/down"

// File is the "file" driver. It keeps the payload in a JSON file.
type File struct {
	path string
}

// NewFile returns a file driver that uses path, normally
// storage/framework/down.
func NewFile(path string) *File { return &File{path: path} }

// Path returns the down file path.
func (f *File) Path() string { return f.path }

// Activate writes the payload atomically: to a temporary file in the same
// directory, which is then renamed over the down file. The JSON is indented
// with four spaces, as the source writes it.
func (f *File) Activate(_ context.Context, p Payload) error {
	data, err := json.MarshalIndent(p, "", "    ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(f.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("maintenance: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".down-*")
	if err != nil {
		return fmt.Errorf("maintenance: %w", err)
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("maintenance: write down file: %w", err)
	}
	if err := os.Rename(tmp.Name(), f.path); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("maintenance: %w", err)
	}
	return nil
}

// Deactivate removes the down file.
func (f *File) Deactivate(_ context.Context) error {
	if err := os.Remove(f.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("maintenance: %w", err)
	}
	return nil
}

// Active reports whether the down file exists.
func (f *File) Active(_ context.Context) (bool, error) {
	_, err := os.Stat(f.path)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	default:
		return false, fmt.Errorf("maintenance: %w", err)
	}
}

// Data reads the down file. It returns ErrNotActive when there is none.
func (f *File) Data(_ context.Context) (Payload, error) {
	data, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return Payload{}, ErrNotActive
	}
	if err != nil {
		return Payload{}, fmt.Errorf("maintenance: %w", err)
	}
	var p Payload
	if err := json.Unmarshal(data, &p); err != nil {
		return Payload{}, fmt.Errorf("maintenance: read down file: %w", err)
	}
	return p, nil
}

// Memory is the "array" driver. It keeps the payload in memory and is safe
// for concurrent use.
type Memory struct {
	mu      sync.RWMutex
	active  bool
	payload Payload
}

// NewMemory returns an inactive memory driver.
func NewMemory() *Memory { return &Memory{} }

// Activate stores the payload.
func (m *Memory) Activate(_ context.Context, p Payload) error {
	m.mu.Lock()
	m.active, m.payload = true, p
	m.mu.Unlock()
	return nil
}

// Deactivate clears the payload.
func (m *Memory) Deactivate(_ context.Context) error {
	m.mu.Lock()
	m.active, m.payload = false, Payload{}
	m.mu.Unlock()
	return nil
}

// Active reports whether Activate was called since the last Deactivate.
func (m *Memory) Active(_ context.Context) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.active, nil
}

// Data returns the stored payload; the zero Payload when inactive, as the
// source's array driver returns an empty array.
func (m *Memory) Data(_ context.Context) (Payload, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.payload, nil
}

// NewManager returns a manager with the "file" driver (writing to
// storagePath/framework/down) and the "array" driver. defaultDriver returns
// the configured driver, the source's app.maintenance.driver; when it is nil
// or returns "", the default is "file".
func NewManager(storagePath string, defaultDriver func() string) *manager.Manager[Mode] {
	m := manager.New[Mode](func() string {
		if defaultDriver != nil {
			if d := defaultDriver(); d != "" {
				return d
			}
		}
		return "file"
	})
	m.Extend("file", func(string, map[string]any) (Mode, error) {
		return NewFile(filepath.Join(storagePath, filepath.FromSlash(DefaultFile))), nil
	})
	m.Extend("array", func(string, map[string]any) (Mode, error) {
		return NewMemory(), nil
	})
	return m
}
