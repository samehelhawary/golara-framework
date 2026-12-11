// Package ftp is the FTP disk of the filesystem package: Flysystem's
// FtpAdapter on github.com/jlaffaye/ftp.
//
//	ftp.Register(app.Storage())
//
// with a disk configured as in the source framework:
//
//	"ftp": {"driver": "ftp", "host": "ftp.example.com", "username": "u",
//	        "password": "…", "root": "/public", "ssl": true}
//
// FTP connections are not safe for concurrent use, so the disk keeps a
// small pool (max_connections, 4 by default); a lost connection is
// replaced and the operation retried once. The protocol client has no
// SITE CHMOD and its listings carry no permissions, so the disk keeps no
// visibility: SetVisibility returns an error wrapping
// errors.ErrUnsupported, and writes ignore the visibility.
package ftp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"maps"
	"net"
	"net/textproto"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jlaffaye/ftp"

	"github.com/samehelhawary/golara-framework/filesystem"
)

// Config is an FTP disk's configuration: the keys of Flysystem's
// FtpConnectionOptions::fromArray that apply.
type Config struct {
	Host     string
	Port     int // 21 when zero
	Username string
	Password string
	Root     string
	// SSL uses explicit FTPS (AUTH TLS), as PHP's ftp_ssl_connect.
	SSL       bool
	TLSConfig *tls.Config // ServerName is the host when nil
	Timeout   time.Duration
	// TrustPassiveAddress uses the address of the server's PASV reply;
	// by default the control connection's host is used (the inverse of
	// Flysystem's ignorePassiveAddress).
	TrustPassiveAddress bool
	// MaxConnections bounds the connection pool (4 when zero).
	MaxConnections int
}

// ConfigFrom reads the source framework's disk configuration: host,
// port, username, password, root, ssl, timeout (seconds), passive (must
// not be false: only passive mode is supported), ignorePassiveAddress and
// the Go addition max_connections. Other keys (utf8, transferMode,
// permPublic…) are kept in the disk configuration and ignored.
func ConfigFrom(cfg map[string]any) (Config, error) {
	c := Config{
		Host: str(cfg["host"]), Username: str(cfg["username"]), Password: str(cfg["password"]),
		Root: str(cfg["root"]), SSL: boolOf(cfg["ssl"]),
	}
	var err error
	if c.Port, err = intOf(cfg["port"]); err != nil {
		return c, fmt.Errorf("ftp: invalid port: %w", err)
	}
	t, err := intOf(cfg["timeout"])
	if err != nil {
		return c, fmt.Errorf("ftp: invalid timeout: %w", err)
	}
	c.Timeout = time.Duration(t) * time.Second
	if c.MaxConnections, err = intOf(cfg["max_connections"]); err != nil {
		return c, fmt.Errorf("ftp: invalid max_connections: %w", err)
	}
	if v, ok := cfg["passive"]; ok && v != nil && !boolOf(v) {
		return c, errors.New("ftp: active mode (passive: false) is not supported")
	}
	if v, ok := cfg["ignorePassiveAddress"]; ok && v != nil {
		c.TrustPassiveAddress = !boolOf(v)
	}
	return c, nil
}

// Disk is an FTP disk.
type Disk struct {
	cfg  Config
	root string
	idle chan *ftp.ServerConn
	sem  chan struct{}
	dial func(ctx context.Context) (*ftp.ServerConn, error)
}

var _ filesystem.Disk = (*Disk)(nil)

// New builds an FTP disk; it connects on first use.
func New(cfg Config) (*Disk, error) {
	if cfg.Host == "" {
		return nil, errors.New("ftp: the disk configuration has no host")
	}
	if cfg.Port == 0 {
		cfg.Port = 21
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 90 * time.Second // Flysystem's default
	}
	if cfg.MaxConnections <= 0 {
		cfg.MaxConnections = 4
	}
	root := strings.TrimRight(path.Clean("/"+cfg.Root), "/")
	if !strings.HasPrefix(cfg.Root, "/") {
		root = strings.TrimPrefix(root, "/")
	}
	d := &Disk{cfg: cfg, root: root, idle: make(chan *ftp.ServerConn, cfg.MaxConnections), sem: make(chan struct{}, cfg.MaxConnections)}
	d.dial = d.connect
	return d, nil
}

// Register adds the "ftp" driver to m, as the source's createFtpDriver.
func Register(m *filesystem.Manager) {
	m.Extend("ftp", func(_ *filesystem.Manager, name string, raw map[string]any) (filesystem.Disk, error) {
		cfg, err := ConfigFrom(raw)
		if err != nil {
			return nil, err
		}
		d, err := New(cfg)
		if err != nil {
			return nil, err
		}
		c := maps.Clone(raw)
		if _, ok := c["root"]; !ok {
			c["root"] = "" // the source's $config['root'] ??= ''
		}
		c["directory_separator"] = "/"
		return filesystem.NewAdapter(name, d, c)
	})
}

func (d *Disk) connect(ctx context.Context) (*ftp.ServerConn, error) {
	addr := net.JoinHostPort(d.cfg.Host, strconv.Itoa(d.cfg.Port))
	opts := []ftp.DialOption{
		ftp.DialWithContext(ctx),
		ftp.DialWithTimeout(d.cfg.Timeout),
		ftp.DialWithTrustPasvIP(d.cfg.TrustPassiveAddress),
	}
	if d.cfg.SSL {
		tc := d.cfg.TLSConfig
		if tc == nil {
			tc = &tls.Config{ServerName: d.cfg.Host, MinVersion: tls.VersionTLS12}
		}
		opts = append(opts, ftp.DialWithExplicitTLS(tc))
	}
	c, err := ftp.Dial(addr, opts...)
	if err != nil {
		return nil, fmt.Errorf("ftp: unable to connect to %s: %w", addr, err)
	}
	if err := c.Login(d.cfg.Username, d.cfg.Password); err != nil {
		_ = c.Quit()
		return nil, fmt.Errorf("ftp: unable to log in to %s: %w", addr, err)
	}
	return c, nil
}

// acquire takes a pooled connection, or dials one (fresh skips the pool).
func (d *Disk) acquire(ctx context.Context, fresh bool) (*ftp.ServerConn, error) {
	select {
	case d.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if !fresh {
		select {
		case c := <-d.idle:
			return c, nil
		default:
		}
	}
	c, err := d.dial(ctx)
	if err != nil {
		<-d.sem
		return nil, err
	}
	return c, nil
}

// release returns a connection to the pool, or closes a broken one.
func (d *Disk) release(c *ftp.ServerConn, broken bool) {
	if broken {
		_ = c.Quit()
	} else {
		select {
		case d.idle <- c:
		default:
			_ = c.Quit()
		}
	}
	<-d.sem
}

// Close closes the idle connections.
func (d *Disk) Close() error {
	for {
		select {
		case c := <-d.idle:
			_ = c.Quit()
		default:
			return nil
		}
	}
}

// lost reports a dead control connection.
func lost(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return true
	}
	var te *textproto.Error
	return errors.As(err, &te) && te.Code == ftp.StatusNotAvailable
}

// do runs fn on a connection, once more on a new one when it was lost.
func (d *Disk) do(ctx context.Context, fn func(c *ftp.ServerConn) error) error {
	c, err := d.acquire(ctx, false)
	if err != nil {
		return err
	}
	err = fn(c)
	if lost(err) {
		d.release(c, true)
		if c, err = d.acquire(ctx, true); err != nil {
			return err
		}
		err = fn(c)
	}
	d.release(c, lost(err))
	return err
}

func code(err error) int {
	var te *textproto.Error
	if errors.As(err, &te) {
		return te.Code
	}
	return 0
}

// missing reports the server's "file unavailable" replies.
func missing(err error) bool {
	c := code(err)
	return c == ftp.StatusFileUnavailable || c == ftp.StatusFileActionIgnored
}

func (d *Disk) full(p string) (string, string, error) {
	np, err := filesystem.NormalizePath(p)
	if err != nil {
		return "", "", err
	}
	return np, d.join(np), nil
}

func (d *Disk) join(np string) string {
	switch {
	case np == "":
		if d.root == "" {
			return "."
		}
		return d.root
	case d.root == "":
		return np
	}
	return d.root + "/" + np
}

// entry finds full in its parent's listing; nil when absent.
func entry(c *ftp.ServerConn, full string) (*ftp.Entry, error) {
	entries, err := c.List(path.Dir(full))
	if err != nil {
		if missing(err) {
			return nil, nil
		}
		return nil, err
	}
	name := path.Base(full)
	for _, e := range entries {
		if e.Name == name {
			return e, nil
		}
	}
	return nil, nil
}

func notExist(op, p string) error {
	return fmt.Errorf("ftp: %s %s: %w", op, p, fs.ErrNotExist)
}

// Get returns a file's content.
func (d *Disk) Get(ctx context.Context, p string) ([]byte, error) {
	rc, err := d.ReadStream(ctx, p)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// stream is a download holding its connection until closed.
type stream struct {
	*ftp.Response
	once    sync.Once
	release func(error)
}

func (s *stream) Close() error {
	err := s.Response.Close()
	s.once.Do(func() { s.release(err) })
	return err
}

// ReadStream opens a file for reading. The stream holds one of the
// pool's connections until it is closed.
func (d *Disk) ReadStream(ctx context.Context, p string) (io.ReadCloser, error) {
	_, full, err := d.full(p)
	if err != nil {
		return nil, err
	}
	c, err := d.acquire(ctx, false)
	if err != nil {
		return nil, err
	}
	r, err := c.Retr(full)
	if lost(err) {
		d.release(c, true)
		if c, err = d.acquire(ctx, true); err != nil {
			return nil, err
		}
		r, err = c.Retr(full)
	}
	if err != nil {
		if !missing(err) {
			d.release(c, lost(err))
			return nil, fmt.Errorf("ftp: reading %s: %w", p, err)
		}
		e, lerr := entry(c, full)
		d.release(c, lost(lerr))
		if e != nil && e.Type == ftp.EntryTypeFolder {
			return nil, fmt.Errorf("ftp: reading %s: %w", p, filesystem.ErrIsDirectory)
		}
		return nil, notExist("reading", p)
	}
	return &stream{Response: r, release: func(err error) { d.release(c, err != nil) }}, nil
}

// Put writes r to path, creating the parent directories.
func (d *Disk) Put(ctx context.Context, p string, r io.Reader, opts ...filesystem.PutOption) error {
	_, full, err := d.full(p)
	if err != nil {
		return err
	}
	if o := filesystem.ApplyPutOptions(opts); o.Visibility != "" {
		if _, err := filesystem.ParseVisibility(string(o.Visibility)); err != nil {
			return err
		}
	}
	// A retry after a lost connection cannot replay a consumed stream, so
	// the connection is checked before the upload starts.
	err = d.do(ctx, func(c *ftp.ServerConn) error {
		if err := c.NoOp(); err != nil {
			return err
		}
		if err := mkdirs(c, path.Dir(full)); err != nil {
			return err
		}
		return c.Stor(full, r)
	})
	if err != nil {
		return fmt.Errorf("ftp: writing %s: %w", p, err)
	}
	return nil
}

// mkdirs creates the remote directory full and its parents; a directory
// that exists is not an error.
func mkdirs(c *ftp.ServerConn, full string) error {
	if full == "." || full == "/" || full == "" {
		return nil
	}
	e, err := entry(c, full)
	if err != nil {
		return err
	}
	if e != nil {
		if e.Type == ftp.EntryTypeFolder {
			return nil
		}
		return fmt.Errorf("%s: not a directory", full)
	}
	if err := mkdirs(c, path.Dir(full)); err != nil {
		return err
	}
	if err := c.MakeDir(full); err != nil {
		if e, _ := entry(c, full); e != nil && e.Type == ftp.EntryTypeFolder {
			return nil // made concurrently
		}
		return err
	}
	return nil
}

// Exists reports whether a file or a directory exists.
func (d *Disk) Exists(ctx context.Context, p string) (bool, error) {
	_, err := d.Stat(ctx, p)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// Stat describes a file or directory from its parent's listing.
func (d *Disk) Stat(ctx context.Context, p string) (filesystem.FileInfo, error) {
	np, full, err := d.full(p)
	if err != nil {
		return filesystem.FileInfo{}, err
	}
	if np == "" {
		return filesystem.FileInfo{IsDir: true}, nil
	}
	var e *ftp.Entry
	if err := d.do(ctx, func(c *ftp.ServerConn) error {
		var err error
		e, err = entry(c, full)
		return err
	}); err != nil {
		return filesystem.FileInfo{}, fmt.Errorf("ftp: reading the metadata of %s: %w", p, err)
	}
	if e == nil {
		return filesystem.FileInfo{}, notExist("reading the metadata of", p)
	}
	return info(np, e), nil
}

func info(np string, e *ftp.Entry) filesystem.FileInfo {
	fi := filesystem.FileInfo{Path: np, IsDir: e.Type == ftp.EntryTypeFolder, LastModified: e.Time}
	if !fi.IsDir {
		fi.Size = int64(e.Size) //nolint:gosec // file sizes fit
	}
	return fi
}

// Delete removes files; a missing file is not an error.
func (d *Disk) Delete(ctx context.Context, paths ...string) error {
	for _, p := range paths {
		_, full, err := d.full(p)
		if err != nil {
			return err
		}
		if err := d.do(ctx, func(c *ftp.ServerConn) error { return c.Delete(full) }); err != nil && !missing(err) {
			return fmt.Errorf("ftp: deleting %s: %w", p, err)
		}
	}
	return nil
}

// Copy downloads the file to a temporary file and uploads it again, as
// Flysystem does (FTP has no server-side copy).
func (d *Disk) Copy(ctx context.Context, from, to string) error {
	rc, err := d.ReadStream(ctx, from)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp("", "golara-ftp-*")
	if err != nil {
		_ = rc.Close()
		return err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	_, err = io.Copy(tmp, rc)
	if cerr := rc.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("ftp: copying %s: %w", from, err)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return d.Put(ctx, to, tmp)
}

// Move renames a file, creating the destination's directories.
func (d *Disk) Move(ctx context.Context, from, to string) error {
	_, ffull, err := d.full(from)
	if err != nil {
		return err
	}
	_, tfull, err := d.full(to)
	if err != nil {
		return err
	}
	err = d.do(ctx, func(c *ftp.ServerConn) error {
		e, err := entry(c, ffull)
		if err != nil {
			return err
		}
		if e == nil {
			return fs.ErrNotExist
		}
		if err := mkdirs(c, path.Dir(tfull)); err != nil {
			return err
		}
		return c.Rename(ffull, tfull)
	})
	if err != nil {
		return fmt.Errorf("ftp: moving %s: %w", from, err)
	}
	return nil
}

// List yields the entries of dir, walking it when recursive. Each level
// is listed on a pooled connection that is released before its entries
// are yielded, so the loop body may use the disk.
func (d *Disk) List(ctx context.Context, dir string, recursive bool) iter.Seq2[filesystem.FileInfo, error] {
	return func(yield func(filesystem.FileInfo, error) bool) {
		np, _, err := d.full(dir)
		if err != nil {
			yield(filesystem.FileInfo{}, err)
			return
		}
		d.walk(ctx, np, recursive, yield)
	}
}

func (d *Disk) walk(ctx context.Context, np string, recursive bool, yield func(filesystem.FileInfo, error) bool) bool {
	var entries []*ftp.Entry
	err := d.do(ctx, func(c *ftp.ServerConn) error {
		var err error
		entries, err = c.List(d.join(np))
		return err
	})
	if err != nil {
		if missing(err) {
			return true
		}
		return yield(filesystem.FileInfo{}, fmt.Errorf("ftp: listing %s: %w", np, err))
	}
	for _, e := range entries {
		if e.Name == "." || e.Name == ".." {
			continue
		}
		child := path.Join(np, e.Name)
		if !yield(info(child, e), nil) {
			return false
		}
		if recursive && e.Type == ftp.EntryTypeFolder && !d.walk(ctx, child, true, yield) {
			return false
		}
	}
	return true
}

// MakeDirectory creates a directory and its parents.
func (d *Disk) MakeDirectory(ctx context.Context, p string) error {
	_, full, err := d.full(p)
	if err != nil {
		return err
	}
	if err := d.do(ctx, func(c *ftp.ServerConn) error { return mkdirs(c, full) }); err != nil {
		return fmt.Errorf("ftp: creating the directory %s: %w", p, err)
	}
	return nil
}

// DeleteDirectory removes a directory and its content ("" empties the
// root but keeps it).
func (d *Disk) DeleteDirectory(ctx context.Context, p string) error {
	np, full, err := d.full(p)
	if err != nil {
		return err
	}
	err = d.do(ctx, func(c *ftp.ServerConn) error {
		if np != "" {
			return removeAll(c, full)
		}
		entries, err := c.List(full)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.Name == "." || e.Name == ".." {
				continue
			}
			child := path.Join(full, e.Name)
			if e.Type == ftp.EntryTypeFolder {
				err = removeAll(c, child)
			} else {
				err = c.Delete(child)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && !missing(err) {
		return fmt.Errorf("ftp: deleting the directory %s: %w", p, err)
	}
	return nil
}

// removeAll deletes a directory tree by full paths (the client's
// RemoveDirRecur changes the working directory).
func removeAll(c *ftp.ServerConn, full string) error {
	entries, err := c.List(full)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name == "." || e.Name == ".." {
			continue
		}
		child := path.Join(full, e.Name)
		if e.Type == ftp.EntryTypeFolder {
			err = removeAll(c, child)
		} else {
			err = c.Delete(child)
		}
		if err != nil {
			return err
		}
	}
	return c.RemoveDir(full)
}

// SetVisibility is not supported: see the package documentation.
func (d *Disk) SetVisibility(_ context.Context, p string, v filesystem.Visibility) error {
	if _, err := filesystem.ParseVisibility(string(v)); err != nil {
		return err
	}
	return fmt.Errorf("ftp: setting the visibility of %s: %w", p, errors.ErrUnsupported)
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	return fmt.Sprint(v)
}

func boolOf(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		b, _ := strconv.ParseBool(x)
		return b
	case int:
		return x != 0
	}
	return false
}

func intOf(v any) (int, error) {
	switch x := v.(type) {
	case nil:
		return 0, nil
	case int:
		return x, nil
	case int64:
		return int(x), nil
	case float64:
		return int(x), nil
	case string:
		if x == "" {
			return 0, nil
		}
		return strconv.Atoi(x)
	}
	return 0, fmt.Errorf("%v is not a number", v)
}
