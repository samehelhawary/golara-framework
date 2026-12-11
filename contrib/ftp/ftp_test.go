package ftp

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jlaffaye/ftp"

	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/filesystem/disktest"
)

// Source: FilesystemAdapterTest::testCreateFtpDriver
func TestCreateFtpDriver(t *testing.T) {
	m := filesystem.NewManager(filesystem.Config{})
	Register(m)
	a, err := m.Build(map[string]any{
		"driver":           "ftp",
		"host":             "ftp.example.com",
		"username":         "admin",
		"permPublic":       0o700,
		"unsupportedParam": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.Driver().(*Disk); !ok {
		t.Fatalf("driver = %T", a.Driver())
	}
	cfg := a.Config()
	if cfg["permPublic"] != 0o700 || cfg["host"] != "ftp.example.com" || cfg["username"] != "admin" || cfg["root"] != "" {
		t.Fatalf("config = %v", cfg)
	}
	if _, err := m.Build(map[string]any{"driver": "ftp"}); err == nil {
		t.Fatal("a disk without a host was built")
	}
	if _, err := m.Build(map[string]any{"driver": "ftp", "host": "h", "passive": false}); err == nil {
		t.Fatal("an active-mode disk was built")
	}
}

func TestConfigFrom(t *testing.T) {
	c, err := ConfigFrom(map[string]any{
		"host": "h", "port": "2121", "username": "u", "password": "p", "root": "/pub", "ssl": true,
		"timeout": 30, "max_connections": 2, "passive": true, "ignorePassiveAddress": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Host != "h" || c.Port != 2121 || c.Username != "u" || c.Password != "p" || c.Root != "/pub" || !c.SSL ||
		c.Timeout != 30*time.Second || c.MaxConnections != 2 || !c.TrustPassiveAddress {
		t.Fatalf("ConfigFrom = %+v", c)
	}
	for _, bad := range []map[string]any{{"port": "x"}, {"timeout": []int{}}, {"max_connections": "x"}, {"passive": "false"}} {
		if _, err := ConfigFrom(bad); err == nil {
			t.Errorf("ConfigFrom(%v) succeeded", bad)
		}
	}
	if _, err := New(Config{}); err == nil {
		t.Fatal("New without a host succeeded")
	}
}

func TestPaths(t *testing.T) {
	for root, want := range map[string]string{"": ".", "/": ".", "pub": "pub", "/srv/pub/": "/srv/pub"} {
		d, _ := New(Config{Host: "h", Root: root})
		if _, full, _ := d.full(""); full != want {
			t.Errorf("root %q: full = %q, want %q", root, full, want)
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

func TestHelpers(t *testing.T) {
	if !lost(io.EOF) || !lost(&textproto.Error{Code: ftp.StatusNotAvailable}) || lost(nil) || lost(errors.New("x")) {
		t.Error("lost")
	}
	if !lost(&net.OpError{Op: "read", Err: errors.New("reset")}) {
		t.Error("lost(net error)")
	}
	if !missing(&textproto.Error{Code: 550}) || missing(errors.New("x")) || code(errors.New("x")) != 0 {
		t.Error("missing/code")
	}
	if str(nil) != "" || str(1) != "1" || !boolOf("1") || !boolOf(1) || boolOf(nil) {
		t.Error("str/boolOf")
	}
	if n, _ := intOf(int64(2)); n != 2 {
		t.Error("intOf")
	}
	if n, _ := intOf(""); n != 0 {
		t.Error("intOf empty")
	}
	d, _ := New(Config{Host: "h"})
	if err := d.SetVisibility(context.Background(), "a", filesystem.Public); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("SetVisibility = %v", err)
	}
	if err := d.SetVisibility(context.Background(), "a", "x"); err == nil || errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("SetVisibility(x) = %v", err)
	}
}

func TestUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	d, _ := New(Config{Host: "127.0.0.1", Port: port, Timeout: time.Second, MaxConnections: 1, SSL: true})
	ctx := context.Background()
	if _, err := d.Get(ctx, "a"); err == nil {
		t.Fatal("Get succeeded without a server")
	}
	for name, err := range map[string]error{
		"Put":       d.Put(ctx, "a", strings.NewReader("")),
		"Delete":    d.Delete(ctx, "a"),
		"Copy":      d.Copy(ctx, "a", "b"),
		"Move":      d.Move(ctx, "a", "b"),
		"MakeDir":   d.MakeDirectory(ctx, "a"),
		"DeleteDir": d.DeleteDirectory(ctx, "a"),
	} {
		if err == nil {
			t.Errorf("%s succeeded without a server", name)
		}
	}
	if _, err := d.Stat(ctx, "a"); err == nil {
		t.Error("Stat succeeded without a server")
	}
	if _, err := d.Exists(ctx, "a"); err == nil {
		t.Error("Exists succeeded without a server")
	}
	for _, err := range d.List(ctx, "", false) {
		if err == nil {
			t.Error("List yielded without a server")
		}
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	d.sem <- struct{}{} // a full pool: acquire waits on the context
	if _, err := d.acquire(cctx, false); !errors.Is(err, context.Canceled) {
		t.Errorf("acquire = %v", err)
	}
	<-d.sem
	for name, err := range map[string]error{
		"Put":       d.Put(ctx, "../a", strings.NewReader("")),
		"Put vis":   d.Put(ctx, "a", strings.NewReader(""), filesystem.WithVisibility("x")),
		"Delete":    d.Delete(ctx, "../a"),
		"Move from": d.Move(ctx, "../a", "b"),
		"Move to":   d.Move(ctx, "a", "../b"),
		"MakeDir":   d.MakeDirectory(ctx, "../a"),
		"DeleteDir": d.DeleteDirectory(ctx, "../a"),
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
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
}

// ----- integration (GOLARA_FTP_HOST: the compose ftp service) -----

func server(t *testing.T) Config {
	t.Helper()
	host := os.Getenv("GOLARA_FTP_HOST")
	if host == "" {
		t.Skip("GOLARA_FTP_HOST is not set (docker compose up -d ftp)")
	}
	h, p, err := net.SplitHostPort(host)
	if err != nil {
		h, p = host, "21"
	}
	port, _ := strconv.Atoi(p)
	return Config{Host: h, Port: port, Username: "golara", Password: "golara-secret", Timeout: 10 * time.Second, MaxConnections: 2}
}

func newDisk(t *testing.T, cfg Config) *Disk {
	t.Helper()
	cfg.Root = "t/" + rand.Text()
	d, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_ = d.DeleteDirectory(ctx, "")
		_ = d.do(ctx, func(c *ftp.ServerConn) error { return c.RemoveDir(d.root) })
		_ = d.Close()
	})
	return d
}

func TestContract(t *testing.T) {
	cfg := server(t)
	disktest.Run(t, func(t *testing.T) filesystem.Disk { return newDisk(t, cfg) }, disktest.Options{NoVisibility: true})
}

func TestIntegration(t *testing.T) {
	cfg := server(t)
	ctx := context.Background()

	t.Run("Login", func(t *testing.T) {
		c := cfg
		c.Password = "wrong"
		d, _ := New(c)
		if _, err := d.Exists(ctx, "x"); err == nil || !strings.Contains(err.Error(), "log in") {
			t.Fatalf("a wrong password = %v", err)
		}
	})

	t.Run("Reconnect", func(t *testing.T) {
		d := newDisk(t, cfg)
		if err := d.Put(ctx, "r.txt", strings.NewReader("before")); err != nil {
			t.Fatal(err)
		}
		// Kill the pooled connections: the next calls redial.
		for range len(d.idle) {
			c := <-d.idle
			_ = c.Quit()
			d.idle <- c
		}
		if b, err := d.Get(ctx, "r.txt"); err != nil || string(b) != "before" {
			t.Fatalf("Get after lost connections = %q, %v", b, err)
		}
		for range len(d.idle) {
			c := <-d.idle
			_ = c.Quit()
			d.idle <- c
		}
		if err := d.Put(ctx, "deep/r2.txt", strings.NewReader("after")); err != nil {
			t.Fatalf("Put after lost connections: %v", err)
		}
		for range len(d.idle) {
			c := <-d.idle
			_ = c.Quit()
			d.idle <- c
		}
		n := 0
		for _, err := range d.List(ctx, "", true) {
			if err != nil {
				t.Fatal(err)
			}
			n++
		}
		if n != 3 {
			t.Fatalf("List after lost connections = %d entries", n)
		}
	})

	t.Run("Concurrent", func(t *testing.T) {
		d := newDisk(t, cfg)
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for i := range 8 {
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
		big := bytes.Repeat([]byte("0123456789"), 300_000)
		if err := d.Put(ctx, "big.bin", bytes.NewReader(big)); err != nil {
			t.Fatal(err)
		}
		fi, err := d.Stat(ctx, "big.bin")
		if err != nil || fi.Size != int64(len(big)) || fi.LastModified.IsZero() {
			t.Fatalf("Stat = %+v, %v", fi, err)
		}
		if err := d.Put(ctx, "dir/x.txt", strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Get(ctx, "dir"); !errors.Is(err, filesystem.ErrIsDirectory) {
			t.Fatalf("Get(dir) = %v", err)
		}
		if err := d.Put(ctx, "big.bin/inner.txt", strings.NewReader("x")); err == nil {
			t.Fatal("Put under a file succeeded")
		}
		if err := d.Move(ctx, "missing", "x"); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("Move(missing) = %v", err)
		}
		// The loop body may use the disk: List holds no connection.
		one, _ := New(Config{Host: cfg.Host, Port: cfg.Port, Username: cfg.Username, Password: cfg.Password, Root: d.root, MaxConnections: 1})
		defer one.Close()
		for fi, err := range one.List(ctx, "", false) {
			if err != nil {
				t.Fatal(err)
			}
			if _, err := one.Exists(ctx, fi.Path); err != nil {
				t.Fatal(err)
			}
		}
		m := filesystem.NewManager(filesystem.Config{})
		Register(m)
		a, err := m.Build(map[string]any{
			"driver": "ftp", "host": cfg.Host, "port": cfg.Port, "username": cfg.Username,
			"password": cfg.Password, "root": d.root,
		})
		if err != nil {
			t.Fatal(err)
		}
		files, err := a.AllFiles(ctx, "")
		if err != nil || len(files) != 2 {
			t.Fatalf("AllFiles = %v, %v", files, err)
		}
		if sum, err := a.Checksum(ctx, "dir/x.txt"); err != nil || sum != "9dd4e461268c8034f5c8564e155c67a6" {
			t.Fatalf("Checksum = %s, %v", sum, err)
		}
	})
}
