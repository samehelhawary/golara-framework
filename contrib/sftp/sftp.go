// Package sftp is the SFTP disk of the filesystem package: Flysystem's
// SftpAdapter and SftpConnectionProvider on github.com/pkg/sftp and
// golang.org/x/crypto/ssh.
//
//	sftp.Register(app.Storage())
//
// with a disk configured as in the source framework:
//
//	"sftp": {"driver": "sftp", "host": "example.com", "username": "u",
//	         "password": "…", "root": "/var/www/storage",
//	         "permissions": {"file": {"public": 0644, "private": 0600}}}
//
// The disk keeps one SSH connection, opened on first use, shared by
// concurrent calls (an SFTP client multiplexes them) and reopened when it
// is lost.
package sftp

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // Flysystem's ssh-rsa host fingerprint format
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"maps"
	"net"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	pkgsftp "github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/samehelhawary/golara-framework/filesystem"
)

// Config is an SFTP disk's connection configuration: the keys of
// Flysystem's SftpConnectionProvider::fromArray.
type Config struct {
	Host     string
	Port     int // 22 when zero
	Username string
	Password string
	// PrivateKey is a key file path or the key itself (PEM).
	PrivateKey string
	Passphrase string
	// UseAgent authenticates with the SSH agent of SSH_AUTH_SOCK.
	UseAgent bool
	// HostFingerprint pins the server key: Flysystem's colon-separated
	// hex (md5 for ssh-rsa keys, sha512 otherwise) or OpenSSH's
	// "SHA256:…". Empty accepts any key, as Flysystem does.
	HostFingerprint string
	Timeout         time.Duration // 10s when zero
	MaxTries        int           // 4 when zero: connection attempts
	Root            string
	Permissions     filesystem.Permissions
	Visibility      filesystem.Visibility // public when empty
	DirVisibility   filesystem.Visibility // Visibility when empty
}

// ConfigFrom reads the source framework's disk configuration: host, port,
// username, password, privateKey, passphrase, useAgent, hostFingerprint,
// timeout (seconds), maxTries, root, permissions, visibility and
// directory_visibility.
func ConfigFrom(cfg map[string]any) (Config, error) {
	c := Config{
		Host:            str(cfg["host"]),
		Username:        str(cfg["username"]),
		Password:        str(cfg["password"]),
		PrivateKey:      str(cfg["privateKey"]),
		Passphrase:      str(cfg["passphrase"]),
		UseAgent:        boolOf(cfg["useAgent"]),
		HostFingerprint: str(cfg["hostFingerprint"]),
		Root:            str(cfg["root"]),
		Permissions:     filesystem.PermissionsFromConfig(cfg["permissions"]),
	}
	var err error
	if c.Port, err = intOf(cfg["port"]); err != nil {
		return c, fmt.Errorf("sftp: invalid port: %w", err)
	}
	if c.MaxTries, err = intOf(cfg["maxTries"]); err != nil {
		return c, fmt.Errorf("sftp: invalid maxTries: %w", err)
	}
	t, err := intOf(cfg["timeout"])
	if err != nil {
		return c, fmt.Errorf("sftp: invalid timeout: %w", err)
	}
	c.Timeout = time.Duration(t) * time.Second
	if v := str(cfg["visibility"]); v != "" {
		if c.Visibility, err = filesystem.ParseVisibility(v); err != nil {
			return c, err
		}
	}
	if v := str(cfg["directory_visibility"]); v != "" {
		if c.DirVisibility, err = filesystem.ParseVisibility(v); err != nil {
			return c, err
		}
	}
	return c, nil
}

// Disk is an SFTP disk.
type Disk struct {
	cfg    Config
	root   string
	auth   []ssh.AuthMethod
	hostCB ssh.HostKeyCallback

	mu     sync.Mutex
	conn   *ssh.Client
	client *pkgsftp.Client
}

var (
	_ filesystem.Disk               = (*Disk)(nil)
	_ filesystem.VisibilityProvider = (*Disk)(nil)
)

// New builds an SFTP disk; it connects on first use.
func New(cfg Config) (*Disk, error) {
	if cfg.Host == "" {
		return nil, errors.New("sftp: the disk configuration has no host")
	}
	if cfg.Port == 0 {
		cfg.Port = 22
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.MaxTries <= 0 {
		cfg.MaxTries = 4
	}
	if cfg.Permissions == (filesystem.Permissions{}) {
		cfg.Permissions = filesystem.DefaultPermissions()
	}
	if cfg.Visibility == "" {
		cfg.Visibility = filesystem.Public
	}
	if cfg.DirVisibility == "" {
		cfg.DirVisibility = cfg.Visibility
	}
	auth, err := authMethods(cfg)
	if err != nil {
		return nil, err
	}
	root := strings.TrimRight(path.Clean("/"+cfg.Root), "/")
	if !strings.HasPrefix(cfg.Root, "/") {
		// A relative root is relative to the login directory.
		root = strings.TrimPrefix(root, "/")
		if root == "." {
			root = ""
		}
	}
	return &Disk{cfg: cfg, root: root, auth: auth, hostCB: hostKeyCallback(cfg.HostFingerprint)}, nil
}

// Register adds the "sftp" driver to m, as the source's createSftpDriver.
func Register(m *filesystem.Manager) {
	m.Extend("sftp", func(_ *filesystem.Manager, name string, raw map[string]any) (filesystem.Disk, error) {
		cfg, err := ConfigFrom(raw)
		if err != nil {
			return nil, err
		}
		d, err := New(cfg)
		if err != nil {
			return nil, err
		}
		c := maps.Clone(raw)
		c["directory_separator"] = "/"
		return filesystem.NewAdapter(name, d, c)
	})
}

func authMethods(cfg Config) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if cfg.PrivateKey != "" {
		key := []byte(cfg.PrivateKey)
		if !strings.Contains(cfg.PrivateKey, "PRIVATE KEY") {
			b, err := os.ReadFile(cfg.PrivateKey)
			if err != nil {
				return nil, fmt.Errorf("sftp: reading the private key: %w", err)
			}
			key = b
		}
		var signer ssh.Signer
		var err error
		if cfg.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(key, []byte(cfg.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(key)
		}
		if err != nil {
			return nil, fmt.Errorf("sftp: unable to load the private key: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if cfg.UseAgent {
		m, err := agentAuth()
		if err != nil {
			return nil, err
		}
		methods = append(methods, m)
	}
	if cfg.Password != "" {
		pw := cfg.Password
		methods = append(methods, ssh.Password(pw), ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
			answers := make([]string, len(qs))
			for i := range answers {
				answers[i] = pw
			}
			return answers, nil
		}))
	}
	return methods, nil
}

// hostKeyCallback checks the pinned fingerprint, or accepts any key
// without one (Flysystem's behavior).
func hostKeyCallback(want string) ssh.HostKeyCallback {
	if want == "" {
		return ssh.InsecureIgnoreHostKey() //nolint:gosec // no hostFingerprint configured, as Flysystem
	}
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if strings.HasPrefix(want, "SHA256:") {
			if ssh.FingerprintSHA256(key) == want {
				return nil
			}
		} else if strings.EqualFold(Fingerprint(key), want) {
			return nil
		}
		return errors.New("sftp: unable to establish the authenticity of the host: the fingerprint does not match")
	}
}

// Fingerprint is Flysystem's host key fingerprint: colon-separated hex
// of the md5 (ssh-rsa) or sha512 (other keys) of the key.
func Fingerprint(key ssh.PublicKey) string {
	var sum []byte
	if key.Type() == ssh.KeyAlgoRSA {
		s := md5.Sum(key.Marshal()) //nolint:gosec // the fingerprint format
		sum = s[:]
	} else {
		s := sha512.Sum512(key.Marshal())
		sum = s[:]
	}
	h := hex.EncodeToString(sum)
	parts := make([]string, 0, len(h)/2)
	for i := 0; i < len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return strings.Join(parts, ":")
}

// fingerprintOfAuthorizedKey is Fingerprint for an "ssh-ed25519 AAAA…"
// line, for tests and tools.
func fingerprintOfAuthorizedKey(line string) (string, error) {
	f := strings.Fields(line)
	if len(f) < 2 {
		return "", errors.New("sftp: invalid public key line")
	}
	b, err := base64.StdEncoding.DecodeString(f[1])
	if err != nil {
		return "", err
	}
	k, err := ssh.ParsePublicKey(b)
	if err != nil {
		return "", err
	}
	return Fingerprint(k), nil
}

// sftpClient returns the shared client, connecting (with MaxTries
// attempts) when there is none.
func (d *Disk) sftpClient(ctx context.Context) (*pkgsftp.Client, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.client != nil {
		return d.client, nil
	}
	var err error
	for try := 0; try < d.cfg.MaxTries; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(try) * 250 * time.Millisecond):
			}
		}
		if err = d.connect(ctx); err == nil {
			return d.client, nil
		}
		if strings.Contains(err.Error(), "authenticity") || strings.Contains(err.Error(), "unable to authenticate") {
			break // retrying does not help
		}
	}
	return nil, err
}

func (d *Disk) connect(ctx context.Context) error {
	addr := net.JoinHostPort(d.cfg.Host, strconv.Itoa(d.cfg.Port))
	dialer := net.Dialer{Timeout: d.cfg.Timeout}
	nc, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("sftp: unable to connect to %s: %w", addr, err)
	}
	_ = nc.SetDeadline(time.Now().Add(d.cfg.Timeout))
	sc, chans, reqs, err := ssh.NewClientConn(nc, addr, &ssh.ClientConfig{
		User: d.cfg.Username, Auth: d.auth, HostKeyCallback: d.hostCB, Timeout: d.cfg.Timeout,
	})
	if err != nil {
		_ = nc.Close()
		return fmt.Errorf("sftp: unable to connect to %s: %w", addr, err)
	}
	_ = nc.SetDeadline(time.Time{})
	conn := ssh.NewClient(sc, chans, reqs)
	// Concurrent writes and reads pipeline the packets of a transfer,
	// which a latency-bound link needs.
	client, err := pkgsftp.NewClient(conn, pkgsftp.UseConcurrentWrites(true), pkgsftp.UseConcurrentReads(true))
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("sftp: starting the SFTP subsystem: %w", err)
	}
	d.conn, d.client = conn, client
	return nil
}

// reset drops a lost connection so the next call reconnects.
func (d *Disk) reset(c *pkgsftp.Client) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.client == c && c != nil {
		_ = d.client.Close()
		_ = d.conn.Close()
		d.client, d.conn = nil, nil
	}
}

// Close closes the connection; the next call reconnects.
func (d *Disk) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.client == nil {
		return nil
	}
	err := errors.Join(d.client.Close(), d.conn.Close())
	d.client, d.conn = nil, nil
	return err
}

func lost(err error) bool {
	return errors.Is(err, pkgsftp.ErrSSHFxConnectionLost) || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed)
}

// do runs fn with the client, once more on a new connection when the
// connection was lost.
func (d *Disk) do(ctx context.Context, fn func(c *pkgsftp.Client) error) error {
	c, err := d.sftpClient(ctx)
	if err != nil {
		return err
	}
	err = fn(c)
	if err != nil && lost(err) {
		d.reset(c)
		if c, err = d.sftpClient(ctx); err != nil {
			return err
		}
		err = fn(c)
	}
	return err
}

// full is the remote path of a disk path.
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

func wrap(op, p string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("sftp: %s %s: %w", op, p, fs.ErrNotExist)
	}
	return fmt.Errorf("sftp: %s %s: %w", op, p, err)
}

// Get returns a file's content.
func (d *Disk) Get(ctx context.Context, p string) ([]byte, error) {
	rc, err := d.ReadStream(ctx, p)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	// WriteTo reads with concurrent requests; io.ReadAll would not.
	var buf bytes.Buffer
	if _, err := rc.(*pkgsftp.File).WriteTo(&buf); err != nil {
		return nil, wrap("reading", p, err)
	}
	return buf.Bytes(), nil
}

// ReadStream opens a file for reading.
func (d *Disk) ReadStream(ctx context.Context, p string) (io.ReadCloser, error) {
	_, full, err := d.full(p)
	if err != nil {
		return nil, err
	}
	var f *pkgsftp.File
	err = d.do(ctx, func(c *pkgsftp.Client) error {
		fi, err := c.Stat(full)
		if err != nil {
			return err
		}
		if fi.IsDir() {
			return filesystem.ErrIsDirectory
		}
		f, err = c.Open(full)
		return err
	})
	if err != nil {
		return nil, wrap("reading", p, err)
	}
	return f, nil
}

// Put writes r to path, creating the parent directories, then sets the
// file's mode from its visibility.
func (d *Disk) Put(ctx context.Context, p string, r io.Reader, opts ...filesystem.PutOption) error {
	_, full, err := d.full(p)
	if err != nil {
		return err
	}
	o := filesystem.ApplyPutOptions(opts)
	vis := d.cfg.Visibility
	if o.Visibility != "" {
		if vis, err = filesystem.ParseVisibility(string(o.Visibility)); err != nil {
			return err
		}
	}
	c, err := d.sftpClient(ctx)
	if err != nil {
		return err
	}
	if err := d.mkdirs(c, path.Dir(full)); err != nil {
		if !lost(err) {
			return wrap("writing", p, err)
		}
		d.reset(c)
		if c, err = d.sftpClient(ctx); err != nil {
			return err
		}
		if err := d.mkdirs(c, path.Dir(full)); err != nil {
			return wrap("writing", p, err)
		}
	}
	f, err := c.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		if lost(err) {
			d.reset(c)
		}
		return wrap("writing", p, err)
	}
	_, err = f.ReadFrom(r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = c.Chmod(full, d.cfg.Permissions.Mode(vis, false))
	}
	if err != nil {
		if lost(err) {
			d.reset(c)
		}
		return wrap("writing", p, err)
	}
	return nil
}

// mkdirs creates the remote directory full and its parents (the root
// included, as Flysystem's ensureParentDirectoryExists) with the
// directory visibility's mode.
func (d *Disk) mkdirs(c *pkgsftp.Client, full string) error {
	if full == "." || full == "/" || full == "" {
		return nil
	}
	if fi, err := c.Stat(full); err == nil {
		if fi.IsDir() {
			return nil
		}
		return fmt.Errorf("%s: %w", full, errNotDir)
	}
	if err := d.mkdirs(c, path.Dir(full)); err != nil {
		return err
	}
	if err := c.Mkdir(full); err != nil {
		if fi, serr := c.Stat(full); serr == nil && fi.IsDir() {
			return nil // made concurrently
		}
		return err
	}
	return c.Chmod(full, d.cfg.Permissions.Mode(d.cfg.DirVisibility, true))
}

var errNotDir = errors.New("not a directory")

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

// Stat describes a file or directory, with its visibility from its mode.
func (d *Disk) Stat(ctx context.Context, p string) (filesystem.FileInfo, error) {
	np, full, err := d.full(p)
	if err != nil {
		return filesystem.FileInfo{}, err
	}
	var fi os.FileInfo
	err = d.do(ctx, func(c *pkgsftp.Client) error {
		var err error
		fi, err = c.Stat(full)
		return err
	})
	if err != nil {
		return filesystem.FileInfo{}, wrap("reading the metadata of", p, err)
	}
	return d.info(np, fi), nil
}

func (d *Disk) info(np string, fi os.FileInfo) filesystem.FileInfo {
	out := filesystem.FileInfo{Path: np, IsDir: fi.IsDir(), LastModified: fi.ModTime(), Visibility: d.cfg.Permissions.Visibility(fi.Mode(), fi.IsDir())}
	if !fi.IsDir() {
		out.Size = fi.Size()
	}
	return out
}

// Visibility reads a file's visibility from its mode.
func (d *Disk) Visibility(ctx context.Context, p string) (filesystem.Visibility, error) {
	fi, err := d.Stat(ctx, p)
	return fi.Visibility, err
}

// Delete removes files; a missing file is not an error.
func (d *Disk) Delete(ctx context.Context, paths ...string) error {
	for _, p := range paths {
		_, full, err := d.full(p)
		if err != nil {
			return err
		}
		err = d.do(ctx, func(c *pkgsftp.Client) error { return c.Remove(full) })
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return wrap("deleting", p, err)
		}
	}
	return nil
}

// Copy copies a file through the client (SFTP has no server-side copy),
// keeping its visibility, as Flysystem does.
func (d *Disk) Copy(ctx context.Context, from, to string) error {
	fi, err := d.Stat(ctx, from)
	if err != nil {
		return err
	}
	if fi.IsDir {
		return wrap("copying", from, filesystem.ErrIsDirectory)
	}
	rc, err := d.ReadStream(ctx, from)
	if err != nil {
		return err
	}
	defer rc.Close()
	return d.Put(ctx, to, rc, filesystem.WithVisibility(fi.Visibility))
}

// Move renames a file, creating the destination's directories and
// replacing an existing destination.
func (d *Disk) Move(ctx context.Context, from, to string) error {
	_, ffull, err := d.full(from)
	if err != nil {
		return err
	}
	_, tfull, err := d.full(to)
	if err != nil {
		return err
	}
	err = d.do(ctx, func(c *pkgsftp.Client) error {
		if _, err := c.Stat(ffull); err != nil {
			return err
		}
		if err := d.mkdirs(c, path.Dir(tfull)); err != nil {
			return err
		}
		if _, ok := c.HasExtension("posix-rename@openssh.com"); ok {
			return c.PosixRename(ffull, tfull)
		}
		if err := c.Remove(tfull); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return c.Rename(ffull, tfull)
	})
	if err != nil {
		return wrap("moving", from, err)
	}
	return nil
}

// List yields the entries of dir, walking it when recursive.
func (d *Disk) List(ctx context.Context, dir string, recursive bool) iter.Seq2[filesystem.FileInfo, error] {
	return func(yield func(filesystem.FileInfo, error) bool) {
		np, _, err := d.full(dir)
		if err != nil {
			yield(filesystem.FileInfo{}, err)
			return
		}
		c, err := d.sftpClient(ctx)
		if err != nil {
			yield(filesystem.FileInfo{}, err)
			return
		}
		d.walk(ctx, c, np, recursive, yield)
	}
}

func (d *Disk) walk(ctx context.Context, c *pkgsftp.Client, np string, recursive bool, yield func(filesystem.FileInfo, error) bool) bool {
	entries, err := c.ReadDir(d.join(np))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return true
		}
		if lost(err) {
			d.reset(c)
		}
		return yield(filesystem.FileInfo{}, wrap("listing", np, err))
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return yield(filesystem.FileInfo{}, err)
		}
		child := path.Join(np, e.Name())
		if !yield(d.info(child, e), nil) {
			return false
		}
		if recursive && e.IsDir() && !d.walk(ctx, c, child, true, yield) {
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
	if err := d.do(ctx, func(c *pkgsftp.Client) error { return d.mkdirs(c, full) }); err != nil {
		return wrap("creating the directory", p, err)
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
	err = d.do(ctx, func(c *pkgsftp.Client) error {
		if np != "" {
			return c.RemoveAll(full)
		}
		entries, err := c.ReadDir(full)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := c.RemoveAll(path.Join(full, e.Name())); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return wrap("deleting the directory", p, err)
	}
	return nil
}

// SetVisibility changes a file's (or directory's) mode.
func (d *Disk) SetVisibility(ctx context.Context, p string, v filesystem.Visibility) error {
	vis, err := filesystem.ParseVisibility(string(v))
	if err != nil {
		return err
	}
	_, full, err := d.full(p)
	if err != nil {
		return err
	}
	err = d.do(ctx, func(c *pkgsftp.Client) error {
		fi, err := c.Stat(full)
		if err != nil {
			return err
		}
		return c.Chmod(full, d.cfg.Permissions.Mode(vis, fi.IsDir()))
	})
	if err != nil {
		return wrap("setting the visibility of", p, err)
	}
	return nil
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
