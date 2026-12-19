package filesystem

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/support"
)

// Config is the filesystems configuration: the source framework's
// config/filesystems.php.
type Config struct {
	// Default is filesystems.default: "local" when unset.
	Default string
	// Cloud is filesystems.cloud: "s3" when unset.
	Cloud string
	// Disks are filesystems.disks, keyed by name; each has a "driver"
	// and the driver's keys.
	Disks map[string]map[string]any
	// StoragePath is the application's storage directory, where fake
	// disks live (framework/testing/disks/<disk>).
	StoragePath string
}

// ConfigFromRepository reads the filesystems section.
func ConfigFromRepository(r *config.Repository, storagePath string) Config {
	c := Config{Default: "local", Cloud: "s3", Disks: map[string]map[string]any{}, StoragePath: storagePath}
	if v, err := r.String("filesystems.default"); err == nil && v != "" {
		c.Default = v
	}
	if v, err := r.String("filesystems.cloud"); err == nil && v != "" {
		c.Cloud = v
	}
	if raw, ok := r.Get("filesystems.disks").(map[string]any); ok {
		for name, v := range raw {
			if m, ok := v.(map[string]any); ok {
				c.Disks[name] = m
			}
		}
	}
	return c
}

// DriverFactory builds the disk of a driver from a disk configuration.
// It may return an *Adapter, which is used as is; any other Disk is
// wrapped with NewAdapter (read-only and prefix keys applied).
type DriverFactory func(m *Manager, name string, cfg map[string]any) (Disk, error)

// Manager resolves the configured disks: the source framework's
// FilesystemManager. Disks are built on first use and kept.
type Manager struct {
	cfg Config

	mu        sync.Mutex
	disks     map[string]*Adapter
	factories map[string]DriverFactory
	urls      atomic.Pointer[func(ctx context.Context) SignedURLs]
}

// NewManager returns a manager over cfg.
func NewManager(cfg Config) *Manager {
	if cfg.Default == "" {
		cfg.Default = "local"
	}
	if cfg.Cloud == "" {
		cfg.Cloud = "s3"
	}
	if cfg.Disks == nil {
		cfg.Disks = map[string]map[string]any{}
	}
	return &Manager{cfg: cfg, disks: map[string]*Adapter{}, factories: map[string]DriverFactory{}}
}

// DefaultDisk returns the default disk name.
func (m *Manager) DefaultDisk() string { return m.cfg.Default }

// DiskConfig returns the configuration of a named disk (nil when it has
// none).
func (m *Manager) DiskConfig(name string) map[string]any { return maps.Clone(m.cfg.Disks[name]) }

// ServeSignedURLsUsing gives served local disks the URL generator of
// their signed temporary URLs; the application sets it at boot.
func (m *Manager) ServeSignedURLsUsing(fn func(ctx context.Context) SignedURLs) {
	m.urls.Store(&fn)
}

// signedURLs is the generator ServeSignedURLs reads; nil until set.
func (m *Manager) signedURLs(ctx context.Context) SignedURLs {
	if fn := m.urls.Load(); fn != nil && *fn != nil {
		return (*fn)(ctx)
	}
	return nil
}

// Disk returns a disk by name, or the default disk.
func (m *Manager) Disk(name ...string) (*Adapter, error) {
	n := m.cfg.Default
	if len(name) > 0 && name[0] != "" {
		n = name[0]
	}
	m.mu.Lock()
	if d, ok := m.disks[n]; ok {
		m.mu.Unlock()
		return d, nil
	}
	m.mu.Unlock()
	d, err := m.resolve(n, nil)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.disks[n]; ok {
		return cur, nil // built concurrently: keep the first
	}
	m.disks[n] = d
	return d, nil
}

// MustDisk is Disk that panics on error.
func (m *Manager) MustDisk(name ...string) *Adapter {
	d, err := m.Disk(name...)
	if err != nil {
		panic(err)
	}
	return d
}

// Cloud returns the cloud disk (filesystems.cloud).
func (m *Manager) Cloud() (*Adapter, error) { return m.Disk(m.cfg.Cloud) }

// Build builds an unnamed ("ondemand") disk from a configuration; it is
// not kept.
func (m *Manager) Build(cfg map[string]any) (*Adapter, error) { return m.resolve("ondemand", cfg) }

// BuildPath builds an on-demand local disk on root.
func (m *Manager) BuildPath(root string) (*Adapter, error) {
	return m.Build(map[string]any{"driver": "local", "root": root})
}

// Set replaces a disk.
func (m *Manager) Set(name string, d Disk) (*Adapter, error) {
	a, ok := d.(*Adapter)
	if !ok {
		var err error
		if a, err = NewAdapter(name, d, nil); err != nil {
			return nil, err
		}
	}
	m.mu.Lock()
	m.disks[name] = a
	m.mu.Unlock()
	return a, nil
}

// Forget drops built disks, so the next Disk call builds them again.
func (m *Manager) Forget(names ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range names {
		delete(m.disks, n)
	}
}

// Purge drops a built disk (the default disk when name is empty).
func (m *Manager) Purge(name ...string) {
	n := m.cfg.Default
	if len(name) > 0 && name[0] != "" {
		n = name[0]
	}
	m.Forget(n)
}

// Extend registers a driver. Contrib modules register theirs ("s3",
// "ftp", "sftp") this way.
func (m *Manager) Extend(driver string, f DriverFactory) {
	m.mu.Lock()
	m.factories[driver] = f
	m.mu.Unlock()
}

func (m *Manager) resolve(name string, cfg map[string]any) (*Adapter, error) {
	if cfg == nil {
		cfg = m.cfg.Disks[name]
	}
	driver := strOf(cfg["driver"])
	if driver == "" {
		return nil, fmt.Errorf("filesystem: disk [%s] does not have a configured driver", name)
	}
	m.mu.Lock()
	f, custom := m.factories[driver]
	m.mu.Unlock()
	if custom {
		d, err := f(m, name, cfg)
		if err != nil {
			return nil, err
		}
		if a, ok := d.(*Adapter); ok {
			return a, nil
		}
		return NewAdapter(name, d, cfg)
	}
	switch driver {
	case "local":
		return m.createLocal(name, cfg)
	case "memory":
		mem := NewMemory()
		if v := strOf(cfg["visibility"]); v != "" {
			vis, err := ParseVisibility(v)
			if err != nil {
				return nil, err
			}
			mem.visibility = vis
		}
		return NewAdapter(name, mem, cfg)
	case "scoped":
		return m.createScoped(cfg)
	case "read-through":
		return m.createReadThrough(name, cfg)
	}
	if pkg, ok := driverModules[driver]; ok {
		return nil, fmt.Errorf("filesystem: driver [%s] is not registered: "+
			"go get github.com/samehelhawary/golara-framework/contrib/%s and call %s.Register(app.Storage()) in a service provider's Boot",
			driver, pkg, path.Base(pkg))
	}
	return nil, fmt.Errorf("filesystem: driver [%s] is not supported", driver)
}

func (m *Manager) createLocal(name string, cfg map[string]any) (*Adapter, error) {
	opts := LocalOptions{
		Root:             strOf(cfg["root"]),
		SkipLinks:        strOf(cfg["links"]) == "skip",
		LazyRootCreation: boolOf(cfg["lazy_root_creation"]),
		Permissions:      permissionsOf(cfg["permissions"]),
	}
	if v := strOf(cfg["visibility"]); v != "" {
		vis, err := ParseVisibility(v)
		if err != nil {
			return nil, err
		}
		opts.Visibility = vis
	}
	if v := strOf(cfg["directory_visibility"]); v != "" {
		vis, err := ParseVisibility(v)
		if err != nil {
			return nil, err
		}
		opts.DirectoryVisibility = vis
	}
	l, err := NewLocal(opts)
	if err != nil {
		return nil, fmt.Errorf("filesystem: disk [%s]: %w", name, err)
	}
	a, err := NewAdapter(name, l, cfg)
	if err != nil {
		return nil, err
	}
	return a.ServeSignedURLs(boolOf(cfg["serve"]), m.signedURLs), nil
}

// permissionsOf reads the "permissions" key: file/dir maps of
// public/private modes, as numbers or octal strings.
func permissionsOf(v any) Permissions {
	p := DefaultPermissions()
	raw, ok := v.(map[string]any)
	if !ok {
		return p
	}
	set := func(kind string, pub, priv *fs.FileMode) {
		m, ok := raw[kind].(map[string]any)
		if !ok {
			return
		}
		if mode, ok := modeOf(m["public"]); ok {
			*pub = mode
		}
		if mode, ok := modeOf(m["private"]); ok {
			*priv = mode
		}
	}
	set("file", &p.FilePublic, &p.FilePrivate)
	set("dir", &p.DirPublic, &p.DirPrivate)
	return p
}

func modeOf(v any) (fs.FileMode, bool) {
	switch x := v.(type) {
	case int:
		return fs.FileMode(x) & fs.ModePerm, true //nolint:gosec // masked to permission bits
	case int64:
		return fs.FileMode(x) & fs.ModePerm, true //nolint:gosec // masked to permission bits
	case float64:
		return fs.FileMode(int64(x)) & fs.ModePerm, true //nolint:gosec // masked to permission bits
	case fs.FileMode:
		return x & fs.ModePerm, true
	case string:
		n, err := strconv.ParseUint(strings.TrimPrefix(x, "0o"), 8, 32)
		if err == nil {
			return fs.FileMode(n) & fs.ModePerm, true //nolint:gosec // masked to permission bits
		}
	}
	return 0, false
}

// createScoped is the source's createScopedDriver: the parent disk's
// configuration with the prefix appended.
func (m *Manager) createScoped(cfg map[string]any) (*Adapter, error) {
	if cfg["disk"] == nil || cfg["disk"] == "" {
		return nil, fmt.Errorf(`filesystem: scoped disk is missing "disk" configuration option`)
	}
	if strOf(cfg["prefix"]) == "" {
		return nil, fmt.Errorf(`filesystem: scoped disk is missing "prefix" configuration option`)
	}
	var parent map[string]any
	switch x := cfg["disk"].(type) {
	case map[string]any:
		parent = maps.Clone(x)
	default:
		parent = maps.Clone(m.cfg.Disks[strOf(x)])
	}
	if parent == nil {
		parent = map[string]any{}
	}
	if pp := strOf(parent["prefix"]); pp == "" {
		parent["prefix"] = cfg["prefix"]
	} else {
		sep := strOf(parent["directory_separator"])
		if sep == "" {
			sep = string(os.PathSeparator)
		}
		parent["prefix"] = strings.TrimRight(pp, sep) + sep + strings.TrimLeft(strOf(cfg["prefix"]), sep)
	}
	for _, k := range []string{"visibility", "throw"} {
		if v, ok := cfg[k]; ok {
			parent[k] = v
		}
	}
	return m.Build(parent)
}

// createReadThrough is the source's createReadThroughDriver.
func (m *Manager) createReadThrough(name string, cfg map[string]any) (*Adapter, error) {
	switch {
	case isEmpty(cfg["primary"]):
		return nil, fmt.Errorf(`filesystem: read-through disk is missing "primary" configuration option`)
	case isEmpty(cfg["fallback"]):
		return nil, fmt.Errorf(`filesystem: read-through disk is missing "fallback" configuration option`)
	}
	pn, pIsName := cfg["primary"].(string)
	fn, fIsName := cfg["fallback"].(string)
	if pIsName && fIsName && pn == fn {
		return nil, fmt.Errorf(`filesystem: read-through disk requires distinct "primary" and "fallback" disks`)
	}
	if pIsName && pn == name || fIsName && fn == name {
		return nil, fmt.Errorf("filesystem: read-through disk [%s] cannot reference itself", name)
	}
	primary, err := m.diskOrBuild(cfg["primary"])
	if err != nil {
		return nil, err
	}
	fallback, err := m.diskOrBuild(cfg["fallback"])
	if err != nil {
		return nil, err
	}
	rt := NewReadThrough(primary, fallback, ReadThroughOptions{
		ThrowOnPromotionFailure: boolOf(cfg["throw_on_promotion_failure"]),
		NoCopy:                  cfg["copy"] != nil && !boolOf(cfg["copy"]),
	})
	a, err := NewAdapter(name, rt, cfg)
	if err != nil {
		return nil, err
	}
	// The source merges the primary's configuration under the disk's.
	merged := maps.Clone(primary.Config())
	maps.Copy(merged, cfg)
	a.cfg = merged
	return a, nil
}

func isEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case map[string]any:
		return len(x) == 0
	}
	return false
}

func (m *Manager) diskOrBuild(v any) (*Adapter, error) {
	if cfg, ok := v.(map[string]any); ok {
		return m.Build(cfg)
	}
	return m.Disk(strOf(v))
}

// Served returns the local disks with "serve" on, sorted by name, with
// the URI of their routes. Two disks at the same URI are an error, as in
// the source.
func (m *Manager) Served() ([]ServedDisk, error) {
	var out []ServedDisk
	byURI := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(m.cfg.Disks)) {
		cfg := m.cfg.Disks[name]
		if strOf(cfg["driver"]) != "local" || !boolOf(cfg["serve"]) {
			continue
		}
		uri := "/storage"
		if u := strOf(cfg["url"]); u != "" {
			parsed, err := url.Parse(u)
			if err != nil {
				return nil, fmt.Errorf("filesystem: disk [%s]: %w", name, err)
			}
			uri = strings.TrimRight(parsed.Path, "/")
		}
		if other, ok := byURI[uri]; ok {
			return nil, fmt.Errorf("filesystem: the [%s] disk conflicts with the [%s] disk at [%s]. Each served disk must have a unique URL", name, other, uri)
		}
		byURI[uri] = name
		out = append(out, ServedDisk{Name: name, URI: uri, Config: cfg})
	}
	return out, nil
}

// FakeRoot is where Fake keeps a disk: storage/framework/testing/disks/
// <disk>, or a directory under the OS temporary directory without a
// storage path.
func (m *Manager) FakeRoot(disk string) string {
	base := m.cfg.StoragePath
	if base == "" {
		base = filepath.Join(os.TempDir(), "golara")
	}
	return filepath.Join(base, "framework", "testing", "disks", disk)
}

// Fake replaces a disk (the default one when name is empty) with an
// empty local disk under FakeRoot: the source framework's Storage::fake.
// cfg adds to its configuration. Its temporary URLs are plain URLs with
// an "expiration" query parameter. Fake disks of one manager share a
// directory per name: not for parallel tests that fake the same disk.
func (m *Manager) Fake(name string, cfg ...map[string]any) (*Adapter, error) {
	return m.fake(name, "", true, cfg)
}

// PersistentFake is Fake without emptying the directory first: the
// source framework's Storage::persistentFake.
func (m *Manager) PersistentFake(name string, cfg ...map[string]any) (*Adapter, error) {
	return m.fake(name, "", false, cfg)
}

// fake builds the fake disk at root, or at FakeRoot(name) when root is
// empty.
func (m *Manager) fake(name, root string, clean bool, extra []map[string]any) (*Adapter, error) {
	if name == "" {
		name = m.cfg.Default
	}
	if root == "" {
		root = m.FakeRoot(name)
	}
	if clean {
		if err := os.RemoveAll(root); err != nil {
			return nil, err
		}
	}
	cfg := map[string]any{"throw": m.cfg.Disks[name]["throw"]}
	for _, e := range extra {
		maps.Copy(cfg, e)
	}
	cfg["driver"] = "local"
	cfg["root"] = root
	a, err := m.createLocal(name, cfg)
	if err != nil {
		return nil, err
	}
	a.ServeSignedURLs(false, nil)
	a.BuildTemporaryURLsUsing(func(ctx context.Context, path string, expires time.Time, _ URLOptions) (string, error) {
		target := path + "?expiration=" + strconv.FormatInt(expires.Unix(), 10)
		if u := m.signedURLs(ctx); u != nil {
			return u.To(target), nil
		}
		return target, nil
	})
	return m.Set(name, a)
}

// Fake replaces a disk of m (the default manager when m is nil, the
// default disk when name is empty) with an empty local disk until the
// test ends, then puts the disk back and removes the fake's directory.
// It is Manager.Fake for tests: an error fails the test. Each call gets
// its own temporary directory, so tests with their own managers can fake
// the same disk in parallel; the disk of one manager is still replaced
// for every test that uses that manager.
func Fake(t support.TB, m *Manager, name string, cfg ...map[string]any) *Adapter {
	t.Helper()
	if m == nil {
		m = Default()
	}
	if name == "" {
		name = m.cfg.Default
	}
	m.mu.Lock()
	prev, had := m.disks[name]
	m.mu.Unlock()
	// Not t.TempDir: its cleanup fails the test when a file of the disk
	// is still open.
	root, err := os.MkdirTemp("", "golara-disk-*")
	if err != nil {
		t.Errorf("filesystem: fake disk [%s]: %v", name, err)
		return nil
	}
	a, err := m.fake(name, root, false, cfg)
	if err != nil {
		_ = os.RemoveAll(root)
		t.Errorf("filesystem: fake disk [%s]: %v", name, err)
		return nil
	}
	t.Cleanup(func() {
		m.mu.Lock()
		if had {
			m.disks[name] = prev
		} else {
			delete(m.disks, name)
		}
		m.mu.Unlock()
		_ = os.RemoveAll(root)
	})
	return a
}

// ----- package default -----

var def atomic.Pointer[Manager]

func init() { def.Store(NewManager(Config{})) }

// SetDefault makes m the manager of the package functions; the application sets
// it at boot. It is process-wide: not for parallel tests.
// It returns the previous default, so a test can put it back.
func SetDefault(m *Manager) *Manager {
	if m == nil {
		m = NewManager(Config{})
	}
	return def.Swap(m)
}

// Default returns the manager of the package functions.
func Default() *Manager { return def.Load() }

// Drive returns a disk of the default manager by name, or the default
// disk: the source framework's Storage::disk.
func Drive(name ...string) (*Adapter, error) { return Default().Disk(name...) }

// driverModules are the drivers that live in modules of their own, under
// contrib, and must be registered.
var driverModules = map[string]string{"s3": "aws/s3", "ftp": "ftp", "sftp": "sftp"}
