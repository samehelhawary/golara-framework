package s3

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	s3api "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/filesystem/disktest"
)

// capture is an HTTP client that records requests and answers them
// without a network: requests are serialized but never sent.
type capture struct {
	mu   sync.Mutex
	reqs []*http.Request
}

func (c *capture) Do(r *http.Request) (*http.Response, error) {
	c.mu.Lock()
	c.reqs = append(c.reqs, r)
	c.mu.Unlock()
	return nil, errors.New("captured")
}

func (c *capture) urls() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.reqs))
	for i, r := range c.reqs {
		out[i] = r.URL.String()
	}
	return out
}

func offline(t *testing.T, cfg map[string]any, opts ...Option) (*Disk, *capture) {
	t.Helper()
	c := &capture{}
	if _, ok := cfg["key"]; !ok {
		if _, ok := cfg["credentials"]; !ok {
			cfg["key"], cfg["secret"] = "key", "secret"
		}
	}
	d, err := New(context.Background(), cfg, append([]Option{WithHTTPClient(c), WithClientOptions(func(o *s3api.Options) {
		o.RetryMaxAttempts = 1
	})}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return d, c
}

func TestNewConfigErrors(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		cfg  map[string]any
		opts []Option
		want string
	}{
		{map[string]any{}, nil, "no bucket"},
		{map[string]any{"bucket": "b", "root": "../x"}, nil, "path traversal"},
		{map[string]any{"bucket": "b", "visibility": "secret"}, nil, "unknown visibility"},
		{map[string]any{"bucket": "b", "directory_visibility": "secret"}, nil, "unknown visibility"},
		{map[string]any{"bucket": "b", "request_checksum_calculation": "never"}, nil, "request_checksum_calculation"},
		{map[string]any{"bucket": "b"}, []Option{WithPartSize(1024)}, "part size"},
		// Source: FilesystemManagerTest::testS3RejectsUnknownCredentialProviders
		{map[string]any{"bucket": "b", "credentials": "unknown"}, nil, "invalid credential provider [unknown]"},
	} {
		if _, err := New(ctx, tc.cfg, tc.opts...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("New(%v) = %v, want %q", tc.cfg, err, tc.want)
		}
	}
	if _, err := New(ctx, nil); err == nil {
		t.Error("New(nil) succeeded")
	}
}

// Source: FilesystemManagerTest::testS3DisksRouteAccessPointsAndR2ToTheirOwnEndpoints
func TestRoutesAccessPointsAndR2ToTheirOwnEndpoints(t *testing.T) {
	t.Setenv("AWS_ENDPOINT_URL", "https://ambient.example.com")
	t.Setenv("AWS_ENDPOINT_URL_S3", "https://ambient.example.com")
	ctx := context.Background()
	aws1, c1 := offline(t, map[string]any{
		"region":      "us-east-2",
		"endpoint":    "https://s3-accesspoint.us-east-2.amazonaws.com",
		"bucket":      "arn:aws:s3:us-east-2:123456789012:accesspoint/environment-bucket",
		"credentials": false,
	})
	r2, c2 := offline(t, map[string]any{
		"region":   "auto",
		"endpoint": "https://account.r2.cloudflarestorage.com",
		"bucket":   "archive",
		"key":      "r2-key",
		"secret":   "r2-secret",
	})
	for _, d := range []*Disk{aws1, r2} {
		_, _ = d.Get(ctx, "hello.txt")
		_ = d.Put(ctx, "hello.txt", strings.NewReader("x"))
		_ = d.Delete(ctx, "hello.txt")
	}
	for _, u := range c1.urls() {
		if !strings.HasPrefix(u, "https://environment-bucket-123456789012.s3-accesspoint.us-east-2.amazonaws.com/hello.txt") {
			t.Errorf("access point request = %s", u)
		}
	}
	for _, u := range c2.urls() {
		if !strings.HasPrefix(u, "https://archive.account.r2.cloudflarestorage.com/hello.txt") {
			t.Errorf("R2 request = %s", u)
		}
	}
	if len(c1.urls()) != 3 || len(c2.urls()) != 3 {
		t.Fatalf("requests = %d, %d", len(c1.urls()), len(c2.urls()))
	}
}

// Source: FilesystemManagerTest::testEcsS3DiskUsesExplicitEndpointAndIgnoresStaticCredentials
func TestEcsUsesExplicitEndpointAndIgnoresStaticCredentials(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "ambient-r2-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "ambient-r2-secret")
	t.Setenv("AWS_ENDPOINT_URL", "https://r2.example.com")
	t.Setenv("AWS_ENDPOINT_URL_S3", "https://r2.example.com")
	t.Setenv("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "")
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", "http://192.0.2.1/credentials")
	_, err := New(context.Background(), map[string]any{
		"driver":      "s3",
		"credentials": "ecs",
		"region":      "us-east-2",
		"bucket":      "arn:aws:s3:us-east-2:123456789012:accesspoint/environment-bucket",
		"key":         "disk-r2-key",
		"secret":      "disk-r2-secret",
		"endpoint":    "https://s3-accesspoint.us-east-2.amazonaws.com",
	})
	// An invalid container host fails before HTTP, rather than falling
	// back to the static or ambient keys.
	if err == nil || !strings.Contains(err.Error(), "unsupported host") {
		t.Fatalf("New = %v, want an unsupported host error", err)
	}
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", "")
	if _, err := New(context.Background(), map[string]any{"bucket": "b", "credentials": "ecs"}); err == nil {
		t.Fatal("ecs without a container URI succeeded")
	}
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", "://bad")
	if _, err := New(context.Background(), map[string]any{"bucket": "b", "credentials": "ecs"}); err == nil {
		t.Fatal("ecs with an invalid container URI succeeded")
	}
	for _, ok := range []string{"https://creds.example.com/x", "http://localhost:8080/x", "http://127.0.0.1/x", "http://169.254.170.23/v1/credentials"} {
		t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", ok)
		if _, err := New(context.Background(), map[string]any{"bucket": "b", "credentials": "ecs"}); err != nil {
			t.Errorf("ecs with %s: %v", ok, err)
		}
	}
}

// Source: FilesystemManagerTest::testS3CredentialProviderOptionsAndMemoization
func TestCredentialProviderOptionsAndMemoization(t *testing.T) {
	t.Setenv("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "/credentials")
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", "")
	var mu sync.Mutex
	requests := 0
	client := doFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		requests++
		mu.Unlock()
		if r.URL.String() != "http://169.254.170.2/credentials" {
			return nil, fmt.Errorf("unexpected credentials URL %s", r.URL)
		}
		body := fmt.Sprintf(`{"AccessKeyId":"container-key","SecretAccessKey":"container-secret","Token":"container-token","Expiration":%q}`,
			time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	o := &options{httpClient: client}
	p, err := credentialsFrom(map[string]any{
		"credentials": map[string]any{"provider": "ecs", "timeout": 7},
		"endpoint":    "https://custom-s3.example.com",
	}, o)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		c, err := p.Retrieve(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if c.AccessKeyID != "container-key" || c.SessionToken != "container-token" {
			t.Fatalf("credentials = %+v", c)
		}
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want 1 (memoized)", requests)
	}
	// The timeout builds its own HTTP client when none is given.
	if c := httpClientFor(&options{}, 7*time.Second); c == nil {
		t.Fatal("no client for a timeout")
	}
	if c := httpClientFor(&options{}, 0); c != nil {
		t.Fatal("a client without a timeout")
	}
	t.Setenv("AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE", t.TempDir()+"/token")
	if _, err := providerFor("ecs", nil, &options{}); err != nil {
		t.Fatal(err)
	}
}

type doFunc func(*http.Request) (*http.Response, error)

func (f doFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

// Source: FilesystemManagerTest::testS3InstanceCredentialProvider,
// testS3PreservesExistingCredentialConfigurations
func TestCredentialConfigurations(t *testing.T) {
	o := &options{}
	if p, err := credentialsFrom(map[string]any{"credentials": "instance"}, o); err != nil || p == nil {
		t.Fatalf("instance = %v, %v", p, err)
	}
	p, err := credentialsFrom(map[string]any{"credentials": false}, o)
	if _, ok := p.(aws.AnonymousCredentials); !ok || err != nil {
		t.Fatalf("false = %T, %v", p, err)
	}
	p, _ = credentialsFrom(map[string]any{"credentials": map[string]any{"key": "key", "secret": "secret"}}, o)
	if c, _ := p.Retrieve(context.Background()); c.AccessKeyID != "key" || c.SecretAccessKey != "secret" {
		t.Fatalf("map credentials = %+v", c)
	}
	custom := aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) { return aws.Credentials{AccessKeyID: "fn"}, nil })
	p, _ = credentialsFrom(map[string]any{"credentials": custom}, o)
	if c, _ := p.Retrieve(context.Background()); c.AccessKeyID != "fn" {
		t.Fatalf("provider credentials = %+v", c)
	}
	if p, _ := credentialsFrom(map[string]any{}, o); p != nil {
		t.Fatalf("no credentials = %T, want the default chain", p)
	}
	p, _ = credentialsFrom(map[string]any{"key": "key", "secret": "secret", "token": "token"}, o)
	if c, _ := p.Retrieve(context.Background()); c.SessionToken != "token" {
		t.Fatalf("token = %+v", c)
	}
}

// Source: FilesystemAdapterTest::testProvidesTemporaryUrlsForS3Adapter,
// testProvidesTemporaryUploadUrlsForS3Adapter,
// testUsesRightSeperatorForS3Adapter,
// testUsesRightSeperatorForS3AdapterWithoutDoublePrefixing
func TestRegisterAndAdapter(t *testing.T) {
	m := filesystem.NewManager(filesystem.Config{})
	Register(m, WithHTTPClient(&capture{}))
	a, err := m.Build(map[string]any{"driver": "s3", "region": "us-west-1", "bucket": "laravel", "key": "k", "secret": "s"})
	if err != nil {
		t.Fatal(err)
	}
	if !a.ProvidesTemporaryURLs() || !a.ProvidesTemporaryUploadURLs() {
		t.Fatal("the S3 disk does not provide temporary URLs")
	}
	a, err = m.Build(map[string]any{"driver": "s3", "region": "us-west-1", "bucket": "laravel", "root": "something", "directory_separator": `\`})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := a.Path("different"); p != "something/different" {
		t.Fatalf("Path = %q", p)
	}
	a, err = m.Build(map[string]any{"driver": "s3", "region": "us-west-1", "bucket": "laravel", "root": "my-root", "prefix": "someprefix", "directory_separator": `\`})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := a.Path("different"); p != "my-root/someprefix/different" {
		t.Fatalf("Path = %q", p)
	}
	if u, _ := a.URL("a b.txt"); u != "https://laravel.s3.us-west-1.amazonaws.com/my-root/someprefix/a%20b.txt" {
		t.Fatalf("URL = %q", u)
	}
	if _, err := m.Build(map[string]any{"driver": "s3"}); err == nil {
		t.Fatal("a disk without a bucket was built")
	}
}

func TestURLs(t *testing.T) {
	for _, tc := range []struct {
		cfg  map[string]any
		want string
	}{
		{map[string]any{"bucket": "b", "region": "us-east-1"}, "https://b.s3.amazonaws.com/root/dir/file%231.txt"},
		{map[string]any{"bucket": "b", "region": "eu-west-1"}, "https://b.s3.eu-west-1.amazonaws.com/root/dir/file%231.txt"},
		{map[string]any{"bucket": "b", "region": "auto", "endpoint": "http://localhost:9000", "use_path_style_endpoint": true}, "http://localhost:9000/b/root/dir/file%231.txt"},
		{map[string]any{"bucket": "b", "region": "auto", "endpoint": "https://acc.r2.cloudflarestorage.com"}, "https://b.acc.r2.cloudflarestorage.com/root/dir/file%231.txt"},
		{map[string]any{"bucket": "b", "region": "auto", "url": "https://cdn.example.com/"}, "https://cdn.example.com/root/dir/file#1.txt"},
	} {
		tc.cfg["root"] = "root"
		d, _ := offline(t, tc.cfg)
		if u, err := d.URL("dir/file#1.txt"); err != nil || u != tc.want {
			t.Errorf("URL(%v) = %q, %v; want %q", tc.cfg, u, err, tc.want)
		}
	}
	d, _ := offline(t, map[string]any{"bucket": "b", "region": "auto", "endpoint": "://bad"})
	if _, err := d.URL("x"); err == nil {
		t.Error("URL with a bad endpoint succeeded")
	}
	if _, err := d.URL("../x"); err == nil {
		t.Error("URL above the root succeeded")
	}
}

// Source: FilesystemAdapterTest (temporaryUrl and temporaryUploadUrl of
// the AwsS3V3Adapter, with the temporary_url replacement)
func TestTemporaryURLs(t *testing.T) {
	ctx := context.Background()
	d, c := offline(t, map[string]any{
		"bucket": "b", "region": "us-east-1", "root": "r",
		"endpoint": "http://localhost:9000", "use_path_style_endpoint": true,
		"temporary_url": "https://files.example.com",
	})
	exp := time.Now().Add(5 * time.Minute)
	u, err := d.TemporaryURL(ctx, "a.txt", exp,
		filesystem.WithURLParam("ResponseContentType", "text/plain"),
		filesystem.WithURLParam("ResponseContentDisposition", "attachment"),
		filesystem.WithURLParam("ResponseCacheControl", "no-cache"),
		filesystem.WithURLParam("ResponseContentEncoding", "gzip"),
		filesystem.WithURLParam("ResponseContentLanguage", "en"),
		filesystem.WithURLParam("ResponseExpires", "1700000000"),
		filesystem.WithURLParam("VersionId", "v1"),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"https://files.example.com/b/r/a.txt?", "X-Amz-Expires=", "response-content-type=text%2Fplain", "versionId=v1", "X-Amz-Signature="} {
		if !strings.Contains(u, want) {
			t.Errorf("TemporaryURL = %s, missing %s", u, want)
		}
	}
	up, err := d.TemporaryUploadURL(ctx, "up.txt", exp,
		filesystem.WithURLParam("ContentType", "text/plain"),
		filesystem.WithURLParam("ACL", "private"),
		filesystem.WithURLParam("CacheControl", "no-cache"),
		filesystem.WithURLParam("ContentDisposition", "inline"),
		filesystem.WithURLParam("ContentEncoding", "gzip"),
		filesystem.WithURLParam("ContentLanguage", "en"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(up.URL, "https://files.example.com/b/r/up.txt?") || up.Headers["Content-Type"] != "text/plain" || up.Headers["Host"] == "" {
		t.Fatalf("TemporaryUploadURL = %+v", up)
	}
	for _, bad := range []filesystem.URLOption{filesystem.WithURLParam("Nope", 1), filesystem.WithURLParam("ResponseExpires", 1.5)} {
		if _, err := d.TemporaryURL(ctx, "a.txt", exp, bad); err == nil {
			t.Error("an invalid temporary URL option was accepted")
		}
	}
	if _, err := d.TemporaryUploadURL(ctx, "a.txt", exp, filesystem.WithURLParam("Nope", 1)); err == nil {
		t.Error("an invalid upload URL option was accepted")
	}
	if _, err := d.TemporaryURL(ctx, "a.txt", time.Now().Add(-time.Second)); err == nil {
		t.Error("a past expiry was accepted")
	}
	if _, err := d.TemporaryUploadURL(ctx, "a.txt", time.Now().Add(-time.Second)); err == nil {
		t.Error("a past upload expiry was accepted")
	}
	if _, err := d.TemporaryURL(ctx, "../a.txt", exp); err == nil {
		t.Error("a path above the root was accepted")
	}
	if _, err := d.TemporaryUploadURL(ctx, "../a.txt", exp); err == nil {
		t.Error("an upload path above the root was accepted")
	}
	d.cfg["temporary_url"] = "://bad"
	if _, err := d.TemporaryURL(ctx, "a.txt", exp); err == nil {
		t.Error("a bad temporary_url was accepted")
	}
	if _, err := d.TemporaryUploadURL(ctx, "a.txt", exp); err == nil {
		t.Error("a bad temporary_url was accepted for uploads")
	}
	if n := len(c.urls()); n != 0 {
		t.Fatalf("presigning sent %d requests", n)
	}
}

func TestOfflineErrors(t *testing.T) {
	ctx := context.Background()
	d, _ := offline(t, map[string]any{"bucket": "b", "region": "us-east-1"})
	if _, err := d.Get(ctx, "a"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Get = %v", err)
	}
	if _, err := d.Exists(ctx, "a"); err == nil {
		t.Error("Exists succeeded without a network")
	}
	if _, err := d.Stat(ctx, "a"); err == nil {
		t.Error("Stat succeeded without a network")
	}
	if err := d.Copy(ctx, "a", "b"); err == nil {
		t.Error("Copy succeeded without a network")
	}
	if err := d.Move(ctx, "a", "b"); err == nil {
		t.Error("Move succeeded without a network")
	}
	if err := d.MakeDirectory(ctx, "a"); err == nil {
		t.Error("MakeDirectory succeeded without a network")
	}
	if err := d.DeleteDirectory(ctx, "a"); err == nil {
		t.Error("DeleteDirectory succeeded without a network")
	}
	if err := d.SetVisibility(ctx, "a", filesystem.Public); err == nil {
		t.Error("SetVisibility succeeded without a network")
	}
	if _, err := d.Visibility(ctx, "a"); err == nil {
		t.Error("Visibility succeeded without a network")
	}
	if _, err := d.Checksum(ctx, "a", "md5"); err == nil {
		t.Error("Checksum succeeded without a network")
	}
	for _, err := range d.List(ctx, "a", false) {
		if err == nil {
			t.Error("List yielded without a network")
		}
	}
	big := bytes.Repeat([]byte("x"), minPartSize+1)
	d2, _ := offline(t, map[string]any{"bucket": "b", "region": "us-east-1"}, WithPartSize(minPartSize))
	if err := d2.Put(ctx, "big", bytes.NewReader(big)); err == nil {
		t.Error("a multipart Put succeeded without a network")
	}
	// Paths above the root fail before any request.
	for name, err := range map[string]error{
		"Put":        d.Put(ctx, "../x", strings.NewReader("")),
		"Delete":     d.Delete(ctx, "../x"),
		"Copy from":  d.Copy(ctx, "../x", "y"),
		"Copy to":    d.Copy(ctx, "x", "../y"),
		"MakeDir":    d.MakeDirectory(ctx, "../x"),
		"DeleteDir":  d.DeleteDirectory(ctx, "../x"),
		"SetVis":     d.SetVisibility(ctx, "../x", filesystem.Public),
		"SetVis bad": d.SetVisibility(ctx, "x", "secret"),
		"Put vis":    d.Put(ctx, "x", strings.NewReader(""), filesystem.WithVisibility("secret")),
		"Put opts":   d.Put(ctx, "x", strings.NewReader(""), filesystem.WithOption("Expires", 1.5)),
		"Put read":   d.Put(ctx, "x", errReader{}),
	} {
		if err == nil {
			t.Errorf("%s succeeded", name)
		}
	}
	for name, f := range map[string]func() error{
		"Get":      func() error { _, err := d.Get(ctx, "../x"); return err },
		"Exists":   func() error { _, err := d.Exists(ctx, "../x"); return err },
		"Stat":     func() error { _, err := d.Stat(ctx, "../x"); return err },
		"Vis":      func() error { _, err := d.Visibility(ctx, "../x"); return err },
		"Checksum": func() error { _, err := d.Checksum(ctx, "../x", "md5"); return err },
		"List": func() error {
			for _, err := range d.List(ctx, "../x", true) {
				return err
			}
			return nil
		},
	} {
		if f() == nil {
			t.Errorf("%s above the root succeeded", name)
		}
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

func TestWriteParams(t *testing.T) {
	var w writeParams
	err := w.apply(map[string]any{
		"CacheControl": "max-age=60", "ContentDisposition": "inline", "ContentEncoding": "gzip",
		"ContentLanguage": "en", "ContentType": "text/csv", "ACL": "bucket-owner-full-control",
		"ServerSideEncryption": "AES256", "SSEKMSKeyId": "kms", "StorageClass": "STANDARD_IA",
		"Tagging": "a=b", "WebsiteRedirectLocation": "/x", "Expires": "2030-01-02T03:04:05Z",
		"Metadata": map[string]any{"n": 1}, "Unknown": "ignored",
	})
	if err != nil {
		t.Fatal(err)
	}
	var in s3api.PutObjectInput
	w.putObject(&in)
	if aws.ToString(in.CacheControl) != "max-age=60" || aws.ToString(in.ContentType) != "text/csv" || in.ACL != "bucket-owner-full-control" ||
		in.ServerSideEncryption != "AES256" || in.StorageClass != "STANDARD_IA" || in.Metadata["n"] != "1" || in.Expires.Year() != 2030 {
		t.Fatalf("PutObjectInput = %+v", in)
	}
	var mp s3api.CreateMultipartUploadInput
	w.createMultipart(&mp)
	if aws.ToString(mp.Tagging) != "a=b" || aws.ToString(mp.WebsiteRedirectLocation) != "/x" || aws.ToString(mp.SSEKMSKeyId) != "kms" {
		t.Fatalf("CreateMultipartUploadInput = %+v", mp)
	}
	w = writeParams{}
	_ = w.apply(map[string]any{"Metadata": map[string]string{"a": "b"}})
	if w.metadata["a"] != "b" {
		t.Fatal("string metadata lost")
	}
	for _, v := range []any{time.Unix(5, 0), 5, int64(5), "5"} {
		if tm, err := timeOf(v); err != nil || tm.Unix() != 5 {
			t.Errorf("timeOf(%v) = %v, %v", v, tm, err)
		}
	}
	if _, err := timeOf("soon"); err == nil {
		t.Error("timeOf(soon) succeeded")
	}
}

func TestHelpers(t *testing.T) {
	if v := visibilityOfGrants([]types.Grant{{Grantee: &types.Grantee{URI: aws.String(allUsers)}, Permission: types.PermissionRead}}); v != filesystem.Public {
		t.Errorf("public grants = %s", v)
	}
	if v := visibilityOfGrants([]types.Grant{{Grantee: &types.Grantee{ID: aws.String("owner")}, Permission: types.PermissionFullControl}}); v != filesystem.Private {
		t.Errorf("owner grants = %s", v)
	}
	if escapeKey("a b/c+d") != "a%20b/c+d" {
		t.Errorf("escapeKey = %s", escapeKey("a b/c+d"))
	}
	for _, v := range []any{true, "true", 1} {
		if !boolOf(v) {
			t.Errorf("boolOf(%v) = false", v)
		}
	}
	if boolOf(nil) || str(nil) != "" || str(3) != "3" {
		t.Error("str/boolOf of nil or a number")
	}
	if !notFound(&types.NoSuchKey{}) || !notFound(&types.NotFound{}) || notFound(errors.New("x")) {
		t.Error("notFound")
	}
}

// ----- integration (GOLARA_S3_ENDPOINT, an S3-compatible server) -----

func integration(t *testing.T) func(t *testing.T, opts ...Option) *Disk {
	t.Helper()
	ep := os.Getenv("GOLARA_S3_ENDPOINT")
	if ep == "" {
		t.Skip("GOLARA_S3_ENDPOINT is not set (docker compose up -d s3)")
	}
	key, secret := os.Getenv("GOLARA_S3_KEY"), os.Getenv("GOLARA_S3_SECRET")
	if key == "" {
		key, secret = "golara", "golara-secret"
	}
	bucket := "golara-test"
	base := map[string]any{
		"key": key, "secret": secret, "region": "us-east-1", "bucket": bucket,
		"endpoint": ep, "use_path_style_endpoint": true,
		// public is the source's default; servers without ACLs may need
		// private (GOLARA_S3_VISIBILITY) and GOLARA_S3_NO_ACL.
		"visibility": os.Getenv("GOLARA_S3_VISIBILITY"),
	}
	if base["visibility"] == "" {
		base["visibility"] = "public"
	}
	d, err := New(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.client.CreateBucket(context.Background(), &s3api.CreateBucketInput{Bucket: &bucket})
	var owned *types.BucketAlreadyOwnedByYou
	var exists *types.BucketAlreadyExists
	if err != nil && !errors.As(err, &owned) && !errors.As(err, &exists) && !strings.Contains(err.Error(), "BucketAlready") {
		t.Fatal(err)
	}
	return func(t *testing.T, opts ...Option) *Disk {
		cfg := map[string]any{}
		for k, v := range base {
			cfg[k] = v
		}
		cfg["root"] = "t/" + rand.Text()
		d, err := New(context.Background(), cfg, opts...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = d.DeleteDirectory(context.Background(), "") })
		return d
	}
}

func TestContract(t *testing.T) {
	newDisk := integration(t)
	disktest.Run(t, func(t *testing.T) filesystem.Disk { return newDisk(t) }, disktest.Options{
		NoEmptyDirectories: false,
		NoVisibility:       os.Getenv("GOLARA_S3_NO_ACL") != "",
	})
}

func TestIntegration(t *testing.T) {
	newDisk := integration(t)
	ctx := context.Background()

	t.Run("Multipart", func(t *testing.T) {
		d := newDisk(t, WithPartSize(minPartSize))
		big := make([]byte, 2*minPartSize+123)
		_, _ = rand.Read(big)
		if err := d.Put(ctx, "big.bin", bytes.NewReader(big), filesystem.WithMimeType("application/x-test"), filesystem.WithMetadata(map[string]string{"k": "v"})); err != nil {
			t.Fatal(err)
		}
		got, err := d.Get(ctx, "big.bin")
		if err != nil || !bytes.Equal(got, big) {
			t.Fatalf("Get = %d bytes, %v", len(got), err)
		}
		fi, err := d.Stat(ctx, "big.bin")
		if err != nil || fi.Size != int64(len(big)) || fi.MimeType != "application/x-test" {
			t.Fatalf("Stat = %+v, %v", fi, err)
		}
		// A multipart ETag is not an MD5: the checksum is computed.
		sum, err := d.Checksum(ctx, "big.bin", "md5")
		want, _ := filesystem.HashReader(bytes.NewReader(big), "md5")
		if err != nil || sum != want {
			t.Fatalf("Checksum = %s, %v; want %s", sum, err, want)
		}
		// A failing part aborts the upload.
		if err := d.Put(ctx, "broken.bin", io.MultiReader(bytes.NewReader(big[:minPartSize]), errReader{})); err == nil {
			t.Fatal("a failing multipart upload succeeded")
		}
		if ok, _ := d.Exists(ctx, "broken.bin"); ok {
			t.Fatal("an aborted upload left an object")
		}
	})

	t.Run("MetadataAndChecksum", func(t *testing.T) {
		d := newDisk(t)
		if err := d.Put(ctx, "page.html", strings.NewReader("<html><body>hi</body></html>"), filesystem.WithOption("CacheControl", "max-age=60")); err != nil {
			t.Fatal(err)
		}
		fi, err := d.Stat(ctx, "page.html")
		if err != nil || !strings.HasPrefix(fi.MimeType, "text/html") || fi.LastModified.IsZero() {
			t.Fatalf("Stat = %+v, %v", fi, err)
		}
		// Source: FilesystemAdapterTest::testGetChecksum (its crc32 is PHP's
		// bzip2 CRC; crc32b here is PHP's hash("crc32b"), 656f3024).
		if err := d.Put(ctx, "path.txt", strings.NewReader("contents of file")); err != nil {
			t.Fatal(err)
		}
		for algo, want := range map[string]string{"md5": "730bed78bccf58c2cfe44c29b71e5e6b", "etag": "730bed78bccf58c2cfe44c29b71e5e6b", "crc32b": "656f3024"} {
			if got, err := d.Checksum(ctx, "path.txt", algo); err != nil || got != want {
				t.Errorf("Checksum(%s) = %s, %v", algo, got, err)
			}
		}
		if _, err := d.Checksum(ctx, "missing.txt", "md5"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Checksum(missing) = %v", err)
		}
		if _, err := d.Visibility(ctx, "missing.txt"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Visibility(missing) = %v", err)
		}
		if err := d.Copy(ctx, "missing.txt", "x.txt"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Copy(missing) = %v", err)
		}
	})

	t.Run("TemporaryURLs", func(t *testing.T) {
		d := newDisk(t)
		if err := d.Put(ctx, "dl.txt", strings.NewReader("download me")); err != nil {
			t.Fatal(err)
		}
		u, err := d.TemporaryURL(ctx, "dl.txt", time.Now().Add(time.Minute), filesystem.WithURLParam("ResponseContentType", "text/x-golara"))
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.Get(u) //nolint:noctx // a test
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 200 || string(body) != "download me" || res.Header.Get("Content-Type") != "text/x-golara" {
			t.Fatalf("GET temporary URL = %d %q %s", res.StatusCode, body, res.Header.Get("Content-Type"))
		}
		up, err := d.TemporaryUploadURL(ctx, "up.txt", time.Now().Add(time.Minute), filesystem.WithURLParam("ContentType", "text/plain"))
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPut, up.URL, strings.NewReader("uploaded"))
		for k, v := range up.Headers {
			if k != "Host" {
				req.Header.Set(k, v)
			}
		}
		res, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("PUT temporary upload URL = %d", res.StatusCode)
		}
		if b, err := d.Get(ctx, "up.txt"); err != nil || string(b) != "uploaded" {
			t.Fatalf("uploaded = %q, %v", b, err)
		}
	})

	t.Run("Adapter", func(t *testing.T) {
		m := filesystem.NewManager(filesystem.Config{})
		Register(m)
		d := newDisk(t)
		a, err := m.Build(map[string]any{
			"driver": "s3", "key": d.cfg["key"], "secret": d.cfg["secret"], "region": "us-east-1", "bucket": d.bucket,
			"endpoint": d.cfg["endpoint"], "use_path_style_endpoint": true, "root": d.root, "visibility": d.cfg["visibility"],
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := a.PutString(ctx, "dir/a.json", `{"a":1}`); err != nil {
			t.Fatal(err)
		}
		var v map[string]int
		if err := a.JSON(ctx, "dir/a.json", &v); err != nil || v["a"] != 1 {
			t.Fatalf("JSON = %v, %v", v, err)
		}
		files, err := a.AllFiles(ctx, "")
		if err != nil || len(files) != 1 || files[0] != "dir/a.json" {
			t.Fatalf("AllFiles = %v, %v", files, err)
		}
		if vis, err := a.Visibility(ctx, "dir/a.json"); err != nil || string(vis) != d.cfg["visibility"] {
			t.Fatalf("Visibility = %s, %v", vis, err)
		}
	})
}
