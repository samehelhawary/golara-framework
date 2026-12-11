package sftp

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	pkgsftp "github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/filesystem/disktest"
)

// Source: FilesystemManager::createSftpDriver and Flysystem's
// SftpConnectionProvider::fromArray (the configuration keys).
func TestConfigFrom(t *testing.T) {
	c, err := ConfigFrom(map[string]any{
		"host": "example.com", "port": "2222", "username": "u", "password": "p",
		"privateKey": "/k", "passphrase": "pp", "useAgent": true, "hostFingerprint": "aa:bb",
		"timeout": 30, "maxTries": 2.0, "root": "/srv", "visibility": "private", "directory_visibility": "public",
		"permissions": map[string]any{"file": map[string]any{"public": 0o664, "private": "0640"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Host != "example.com" || c.Port != 2222 || c.Username != "u" || c.Password != "p" || c.PrivateKey != "/k" ||
		c.Passphrase != "pp" || !c.UseAgent || c.HostFingerprint != "aa:bb" || c.Timeout != 30*time.Second ||
		c.MaxTries != 2 || c.Root != "/srv" || c.Visibility != filesystem.Private || c.DirVisibility != filesystem.Public ||
		c.Permissions.FilePublic != 0o664 || c.Permissions.FilePrivate != 0o640 || c.Permissions.DirPublic != 0o755 {
		t.Fatalf("ConfigFrom = %+v", c)
	}
	for _, bad := range []map[string]any{
		{"port": "x"}, {"maxTries": []int{}}, {"timeout": "soon"}, {"visibility": "x"}, {"directory_visibility": "x"},
	} {
		if _, err := ConfigFrom(bad); err == nil {
			t.Errorf("ConfigFrom(%v) succeeded", bad)
		}
	}
}

func TestNewErrors(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Error("New without a host succeeded")
	}
	if _, err := New(Config{Host: "h", PrivateKey: "testdata/missing"}); err == nil {
		t.Error("New with a missing key file succeeded")
	}
	if _, err := New(Config{Host: "h", PrivateKey: "-----BEGIN OPENSSH PRIVATE KEY-----\nnope\n-----END OPENSSH PRIVATE KEY-----"}); err == nil {
		t.Error("New with an invalid key succeeded")
	}
	if _, err := New(Config{Host: "h", PrivateKey: "testdata/id_ed25519_enc", Passphrase: "wrong"}); err == nil {
		t.Error("New with a wrong passphrase succeeded")
	}
	t.Setenv("SSH_AUTH_SOCK", "")
	if _, err := New(Config{Host: "h", UseAgent: true}); err == nil {
		t.Error("New with useAgent and no agent succeeded")
	}
	t.Setenv("SSH_AUTH_SOCK", t.TempDir()+"/none.sock")
	if _, err := New(Config{Host: "h", UseAgent: true}); err == nil {
		t.Error("New with an unreachable agent succeeded")
	}
	// Key content (PEM) works as well as a path.
	pem, err := os.ReadFile("testdata/id_ed25519")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(Config{Host: "h", PrivateKey: string(pem)}); err != nil {
		t.Fatal(err)
	}
}

func TestRootsAndPaths(t *testing.T) {
	for root, want := range map[string]string{"": ".", "/": ".", "upload": "upload", "/srv/files/": "/srv/files", "a/../b": "b"} {
		d, err := New(Config{Host: "h", Root: root})
		if err != nil {
			t.Fatal(err)
		}
		_, full, _ := d.full("")
		if root == "/" {
			want = "."
		}
		if full != want {
			t.Errorf("root %q: full(\"\") = %q, want %q", root, full, want)
		}
	}
	d, _ := New(Config{Host: "h", Root: "/srv"})
	if _, full, _ := d.full("a/./b"); full != "/srv/a/b" {
		t.Errorf("full = %q", full)
	}
	if _, _, err := d.full("../x"); !errors.Is(err, filesystem.ErrPathTraversal) {
		t.Errorf("full(../x) = %v", err)
	}
}

func TestFingerprint(t *testing.T) {
	line, err := os.ReadFile("testdata/id_ed25519.pub")
	if err != nil {
		t.Fatal(err)
	}
	fp, err := fingerprintOfAuthorizedKey(string(line))
	if err != nil {
		t.Fatal(err)
	}
	// sha512 of a non-RSA key: 64 bytes, colon separated.
	if len(strings.Split(fp, ":")) != 64 {
		t.Fatalf("Fingerprint = %s", fp)
	}
	pub, _, _, _, _ := ssh.ParseAuthorizedKey(line)
	cb := hostKeyCallback(strings.ToUpper(fp))
	if err := cb("h", &net.TCPAddr{}, pub); err != nil {
		t.Errorf("matching fingerprint (case-insensitive): %v", err)
	}
	if err := hostKeyCallback(ssh.FingerprintSHA256(pub))("h", &net.TCPAddr{}, pub); err != nil {
		t.Errorf("matching SHA256 fingerprint: %v", err)
	}
	if err := hostKeyCallback("aa:bb")("h", &net.TCPAddr{}, pub); err == nil {
		t.Error("a wrong fingerprint was accepted")
	}
	if err := hostKeyCallback("SHA256:nope")("h", &net.TCPAddr{}, pub); err == nil {
		t.Error("a wrong SHA256 fingerprint was accepted")
	}
	for _, bad := range []string{"x", "ssh-ed25519 !!!", "ssh-ed25519 AAAA"} {
		if _, err := fingerprintOfAuthorizedKey(bad); err == nil {
			t.Errorf("fingerprintOfAuthorizedKey(%q) succeeded", bad)
		}
	}
}

func TestHelpers(t *testing.T) {
	if str(nil) != "" || str(1) != "1" || !boolOf("true") || !boolOf(1) || boolOf(nil) {
		t.Error("str/boolOf")
	}
	if n, err := intOf(int64(3)); n != 3 || err != nil {
		t.Error("intOf(int64)")
	}
	if n, err := intOf(""); n != 0 || err != nil {
		t.Error("intOf(\"\")")
	}
}

func TestUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	d, err := New(Config{Host: "127.0.0.1", Port: port, Username: "u", Password: "p", MaxTries: 2, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := d.Get(ctx, "a"); err == nil {
		t.Fatal("Get succeeded without a server")
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := d.Stat(cctx, "a"); err == nil {
		t.Fatal("Stat succeeded with a canceled context")
	}
	checks := map[string]error{
		"Put":       d.Put(ctx, "a", strings.NewReader("")),
		"Delete":    d.Delete(ctx, "a"),
		"Move":      d.Move(ctx, "a", "b"),
		"MakeDir":   d.MakeDirectory(ctx, "a"),
		"DeleteDir": d.DeleteDirectory(ctx, "a"),
		"SetVis":    d.SetVisibility(ctx, "a", filesystem.Public),
		"Close":     nil,
	}
	for name, err := range checks {
		if err == nil && name != "Close" {
			t.Errorf("%s succeeded without a server", name)
		}
	}
	for _, err := range d.List(ctx, "", false) {
		if err == nil {
			t.Error("List yielded without a server")
		}
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	// Invalid paths fail before connecting.
	for name, err := range map[string]error{
		"Put":       d.Put(ctx, "../a", strings.NewReader("")),
		"Put vis":   d.Put(ctx, "a", strings.NewReader(""), filesystem.WithVisibility("x")),
		"Delete":    d.Delete(ctx, "../a"),
		"Move from": d.Move(ctx, "../a", "b"),
		"Move to":   d.Move(ctx, "a", "../b"),
		"MakeDir":   d.MakeDirectory(ctx, "../a"),
		"DeleteDir": d.DeleteDirectory(ctx, "../a"),
		"SetVis":    d.SetVisibility(ctx, "../a", filesystem.Public),
		"SetVis x":  d.SetVisibility(ctx, "a", "x"),
	} {
		if err == nil {
			t.Errorf("%s with an invalid argument succeeded", name)
		}
	}
	if _, err := d.ReadStream(ctx, "../a"); err == nil {
		t.Error("ReadStream(../a) succeeded")
	}
	if _, err := d.Stat(ctx, "../a"); err == nil {
		t.Error("Stat(../a) succeeded")
	}
	for _, err := range d.List(ctx, "../a", false) {
		if err == nil {
			t.Error("List(../a) succeeded")
		}
	}
}

// ----- integration (GOLARA_SFTP_HOST: the compose sftp service) -----

func server(t *testing.T) Config {
	t.Helper()
	host := os.Getenv("GOLARA_SFTP_HOST")
	if host == "" {
		t.Skip("GOLARA_SFTP_HOST is not set (docker compose up -d sftp)")
	}
	h, p, err := net.SplitHostPort(host)
	if err != nil {
		h, p = host, "22"
	}
	port, _ := intOf(p)
	return Config{Host: h, Port: port, Username: "golara", Password: "golara-secret", Root: "upload"}
}

func newDisk(t *testing.T, cfg Config) *Disk {
	t.Helper()
	cfg.Root += "/" + rand.Text()
	d, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_ = d.DeleteDirectory(ctx, "")
		_ = d.do(ctx, func(c *pkgsftp.Client) error { return c.RemoveDirectory(d.root) })
		_ = d.Close()
	})
	return d
}

func TestContract(t *testing.T) {
	cfg := server(t)
	disktest.Run(t, func(t *testing.T) filesystem.Disk { return newDisk(t, cfg) }, disktest.Options{})
}

func TestIntegration(t *testing.T) {
	cfg := server(t)
	ctx := context.Background()

	t.Run("PrivateKeys", func(t *testing.T) {
		for _, kc := range []Config{
			{PrivateKey: "testdata/id_ed25519"},
			{PrivateKey: "testdata/id_ed25519_enc", Passphrase: "golara-pass"},
		} {
			c := cfg
			c.Password, c.PrivateKey, c.Passphrase = "", kc.PrivateKey, kc.Passphrase
			d := newDisk(t, c)
			if err := d.Put(ctx, "k.txt", strings.NewReader("key")); err != nil {
				t.Fatalf("%s: %v", kc.PrivateKey, err)
			}
		}
		c := cfg
		c.Password = "wrong"
		c.MaxTries = 3
		d, _ := New(c)
		start := time.Now()
		if _, err := d.Exists(ctx, "x"); err == nil {
			t.Fatal("a wrong password connected")
		}
		if time.Since(start) > 2*time.Second {
			t.Fatal("authentication failures were retried")
		}
	})

	t.Run("HostFingerprint", func(t *testing.T) {
		var key ssh.PublicKey
		conn, err := ssh.Dial("tcp", net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)), &ssh.ClientConfig{
			User: cfg.Username, Auth: []ssh.AuthMethod{ssh.Password(cfg.Password)},
			HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error { key = k; return nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.Close()
		for _, fp := range []string{Fingerprint(key), ssh.FingerprintSHA256(key)} {
			c := cfg
			c.HostFingerprint = fp
			if _, err := newDisk(t, c).Exists(ctx, "x"); err != nil {
				t.Fatalf("pinned %s: %v", fp, err)
			}
		}
		c := cfg
		c.HostFingerprint = "aa:bb"
		d, _ := New(c)
		if _, err := d.Exists(ctx, "x"); err == nil || !strings.Contains(err.Error(), "authenticity") {
			t.Fatalf("a wrong fingerprint = %v", err)
		}
	})

	t.Run("Reconnect", func(t *testing.T) {
		d := newDisk(t, cfg)
		if err := d.Put(ctx, "r.txt", strings.NewReader("before")); err != nil {
			t.Fatal(err)
		}
		// Drop the connection under the disk: the next call reconnects.
		d.mu.Lock()
		_ = d.conn.Close()
		d.mu.Unlock()
		if b, err := d.Get(ctx, "r.txt"); err != nil || string(b) != "before" {
			t.Fatalf("Get after a lost connection = %q, %v", b, err)
		}
		d.mu.Lock()
		_ = d.conn.Close()
		d.mu.Unlock()
		if err := d.Put(ctx, "deep/r2.txt", strings.NewReader("after")); err != nil {
			t.Fatalf("Put after a lost connection: %v", err)
		}
	})

	t.Run("Concurrent", func(t *testing.T) {
		d := newDisk(t, cfg)
		var wg sync.WaitGroup
		errs := make(chan error, 16)
		for i := range 16 {
			wg.Go(func() {
				p := "c/" + strconv.Itoa(i) + ".txt"
				if err := d.Put(ctx, p, strings.NewReader(p)); err != nil {
					errs <- err
					return
				}
				if b, err := d.Get(ctx, p); err != nil || string(b) != p {
					errs <- errors.Join(err, errors.New("wrong content "+string(b)))
				}
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
	})

	t.Run("Details", func(t *testing.T) {
		d := newDisk(t, cfg)
		if err := d.Put(ctx, "big.bin", bytes.NewReader(bytes.Repeat([]byte("x"), 3<<20)), filesystem.WithVisibility(filesystem.Private)); err != nil {
			t.Fatal(err)
		}
		fi, err := d.Stat(ctx, "big.bin")
		if err != nil || fi.Size != 3<<20 || fi.Visibility != filesystem.Private || fi.LastModified.IsZero() {
			t.Fatalf("Stat = %+v, %v", fi, err)
		}
		if err := d.Copy(ctx, "big.bin", "copy.bin"); err != nil {
			t.Fatal(err)
		}
		if v, err := d.Visibility(ctx, "copy.bin"); err != nil || v != filesystem.Private {
			t.Fatalf("copy visibility = %s, %v (Flysystem keeps it)", v, err)
		}
		if err := d.Put(ctx, "dir/x.txt", strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Get(ctx, "dir"); !errors.Is(err, filesystem.ErrIsDirectory) {
			t.Fatalf("Get(dir) = %v", err)
		}
		if err := d.Copy(ctx, "dir", "dir2"); !errors.Is(err, filesystem.ErrIsDirectory) {
			t.Fatalf("Copy(dir) = %v", err)
		}
		if err := d.Copy(ctx, "missing", "x"); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("Copy(missing) = %v", err)
		}
		if err := d.Put(ctx, "big.bin/inner.txt", strings.NewReader("x")); err == nil {
			t.Fatal("Put under a file succeeded")
		}
		if err := d.SetVisibility(ctx, "dir", filesystem.Private); err != nil {
			t.Fatal(err)
		}
		if fi, _ := d.Stat(ctx, "dir"); fi.Visibility != filesystem.Private {
			t.Fatalf("dir visibility = %s", fi.Visibility)
		}
		if err := d.SetVisibility(ctx, "missing", filesystem.Public); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("SetVisibility(missing) = %v", err)
		}
		if err := d.Move(ctx, "dir/x.txt", "copy.bin"); err != nil {
			t.Fatalf("Move over an existing file: %v", err)
		}
		if b, _ := d.Get(ctx, "copy.bin"); string(b) != "x" {
			t.Fatalf("moved content = %q", b)
		}
		n := 0
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		for _, err := range d.List(cctx, "", true) {
			n++
			cancel()
			if n > 1 && err == nil {
				t.Fatal("List continued after the context was canceled")
			}
			if err != nil {
				break
			}
		}
		m := filesystem.NewManager(filesystem.Config{})
		Register(m)
		a, err := m.Build(map[string]any{
			"driver": "sftp", "host": cfg.Host, "port": cfg.Port, "username": cfg.Username,
			"password": cfg.Password, "root": d.root, "directory_separator": `\`,
		})
		if err != nil {
			t.Fatal(err)
		}
		if p, _ := a.Path("x/y"); p != d.root+"/x/y" {
			t.Fatalf("Path = %q", p)
		}
		files, err := a.AllFiles(ctx, "")
		if err != nil || len(files) != 2 {
			t.Fatalf("AllFiles = %v, %v", files, err)
		}
		if _, err := m.Build(map[string]any{"driver": "sftp"}); err == nil {
			t.Fatal("a disk without a host was built")
		}
		if _, err := m.Build(map[string]any{"driver": "sftp", "host": "h", "port": "x"}); err == nil {
			t.Fatal("a disk with a bad port was built")
		}
	})
}
