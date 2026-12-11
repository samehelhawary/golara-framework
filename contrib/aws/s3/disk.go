package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"maps"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	s3api "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"github.com/samehelhawary/golara-framework/filesystem"
)

// allUsers is the grantee of a public-read object, as Flysystem's
// AwsS3V3 visibility converter checks it.
const allUsers = "http://acs.amazonaws.com/groups/global/AllUsers"

// Disk is an S3 disk: Flysystem's AwsS3V3Adapter over aws-sdk-go-v2, with
// the source framework's AwsS3V3Adapter URL helpers. Directories are key
// prefixes; MakeDirectory writes a "dir/" marker object.
type Disk struct {
	client     *s3api.Client
	presign    *s3api.PresignClient
	cfg        map[string]any
	bucket     string
	root       string // normalized, no slashes at the ends
	visibility filesystem.Visibility
	dirVis     filesystem.Visibility
	retainVis  bool
	defaults   map[string]any // the "options" key: default write options
	partSize   int64
}

var (
	_ filesystem.Disk                       = (*Disk)(nil)
	_ filesystem.URLProvider                = (*Disk)(nil)
	_ filesystem.TemporaryURLProvider       = (*Disk)(nil)
	_ filesystem.TemporaryUploadURLProvider = (*Disk)(nil)
	_ filesystem.Checksummer                = (*Disk)(nil)
	_ filesystem.VisibilityProvider         = (*Disk)(nil)
)

// New builds an S3 disk from the source framework's configuration keys:
// bucket (required), region, key, secret, token, credentials, endpoint,
// use_path_style_endpoint, url, temporary_url, root, visibility (public by
// default, as the source), directory_visibility, retain_visibility (true),
// options (default write options such as CacheControl) and
// request_checksum_calculation.
func New(ctx context.Context, cfg map[string]any, opts ...Option) (*Disk, error) {
	o := &options{partSize: DefaultPartSize}
	for _, f := range opts {
		f(o)
	}
	if o.partSize < minPartSize {
		return nil, fmt.Errorf("s3: the part size must be at least %d bytes", minPartSize)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	bucket := str(cfg["bucket"])
	if bucket == "" {
		return nil, errors.New("s3: the disk configuration has no bucket")
	}
	root, err := filesystem.NormalizePath(str(cfg["root"]))
	if err != nil {
		return nil, err
	}
	vis := filesystem.Public
	if v := str(cfg["visibility"]); v != "" {
		if vis, err = filesystem.ParseVisibility(v); err != nil {
			return nil, err
		}
	}
	dirVis := vis
	if v := str(cfg["directory_visibility"]); v != "" {
		if dirVis, err = filesystem.ParseVisibility(v); err != nil {
			return nil, err
		}
	}
	retain := true
	if v, ok := cfg["retain_visibility"]; ok {
		retain = boolOf(v)
	}
	client, err := newClient(ctx, cfg, o)
	if err != nil {
		return nil, err
	}
	defaults, _ := cfg["options"].(map[string]any)
	return &Disk{
		client:     client,
		presign:    s3api.NewPresignClient(client),
		cfg:        cfg,
		bucket:     bucket,
		root:       root,
		visibility: vis,
		dirVis:     dirVis,
		retainVis:  retain,
		defaults:   defaults,
		partSize:   o.partSize,
	}, nil
}

// Register adds the "s3" driver to m, as the source's createS3Driver.
// The disk's directory separator is always "/".
func Register(m *filesystem.Manager, opts ...Option) {
	m.Extend("s3", func(_ *filesystem.Manager, name string, cfg map[string]any) (filesystem.Disk, error) {
		d, err := New(context.Background(), cfg, opts...)
		if err != nil {
			return nil, err
		}
		c := maps.Clone(cfg)
		c["directory_separator"] = "/"
		return filesystem.NewAdapter(name, d, c)
	})
}

// Client returns the underlying S3 client (the source's getClient).
func (d *Disk) Client() *s3api.Client { return d.client }

// Bucket returns the bucket name.
func (d *Disk) Bucket() string { return d.bucket }

// key is the object key of a disk path: normalized and under the root.
func (d *Disk) key(path string) (string, error) {
	p, err := filesystem.NormalizePath(path)
	if err != nil {
		return "", err
	}
	return d.join(p), nil
}

func (d *Disk) join(p string) string {
	switch {
	case d.root == "":
		return p
	case p == "":
		return d.root
	}
	return d.root + "/" + p
}

// rel is the disk path of an object key.
func (d *Disk) rel(key string) string {
	key = strings.TrimSuffix(key, "/")
	if d.root == "" {
		return key
	}
	return strings.TrimPrefix(strings.TrimPrefix(key, d.root), "/")
}

// dirPrefix is the key prefix of a directory ("" for the bucket root).
func (d *Disk) dirPrefix(path string) (string, error) {
	k, err := d.key(path)
	if err != nil || k == "" {
		return "", err
	}
	return k + "/", nil
}

func acl(v filesystem.Visibility) types.ObjectCannedACL {
	if v == filesystem.Public {
		return types.ObjectCannedACLPublicRead
	}
	return types.ObjectCannedACLPrivate
}

// notFound reports whether err is S3's missing key or object.
func notFound(err error) bool {
	var nsk *types.NoSuchKey
	var nf *types.NotFound
	if errors.As(err, &nsk) || errors.As(err, &nf) {
		return true
	}
	var ae smithy.APIError
	if errors.As(err, &ae) {
		switch ae.ErrorCode() {
		case "NoSuchKey", "NotFound", "404":
			return true
		}
	}
	return false
}

func wrap(op, path string, err error) error {
	if notFound(err) {
		return fmt.Errorf("s3: %s %s: %w", op, path, fs.ErrNotExist)
	}
	return fmt.Errorf("s3: %s %s: %w", op, path, err)
}

// Get returns a file's content.
func (d *Disk) Get(ctx context.Context, path string) ([]byte, error) {
	rc, err := d.ReadStream(ctx, path)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// ReadStream opens a file for reading.
func (d *Disk) ReadStream(ctx context.Context, path string) (io.ReadCloser, error) {
	k, err := d.key(path)
	if err != nil {
		return nil, err
	}
	out, err := d.client.GetObject(ctx, &s3api.GetObjectInput{Bucket: &d.bucket, Key: &k})
	if err != nil {
		return nil, wrap("reading", path, err)
	}
	return out.Body, nil
}

// Exists reports whether a file or a directory (a key prefix) exists.
func (d *Disk) Exists(ctx context.Context, path string) (bool, error) {
	k, err := d.key(path)
	if err != nil {
		return false, err
	}
	if k == d.root {
		return true, nil
	}
	ok, err := d.fileExists(ctx, k)
	if err != nil || ok {
		return ok, err
	}
	return d.dirExists(ctx, k+"/")
}

func (d *Disk) fileExists(ctx context.Context, k string) (bool, error) {
	_, err := d.client.HeadObject(ctx, &s3api.HeadObjectInput{Bucket: &d.bucket, Key: &k})
	if err == nil {
		return true, nil
	}
	if notFound(err) {
		return false, nil
	}
	return false, fmt.Errorf("s3: checking %s: %w", k, err)
}

func (d *Disk) dirExists(ctx context.Context, prefix string) (bool, error) {
	out, err := d.client.ListObjectsV2(ctx, &s3api.ListObjectsV2Input{Bucket: &d.bucket, Prefix: &prefix, MaxKeys: aws.Int32(1)})
	if err != nil {
		return false, fmt.Errorf("s3: checking %s: %w", prefix, err)
	}
	return len(out.Contents) > 0 || len(out.CommonPrefixes) > 0, nil
}

// Stat describes a file, or a directory when a key prefix exists. The
// visibility is left empty: Visibility reads it with its own request.
func (d *Disk) Stat(ctx context.Context, path string) (filesystem.FileInfo, error) {
	k, err := d.key(path)
	if err != nil {
		return filesystem.FileInfo{}, err
	}
	if k == d.root {
		return filesystem.FileInfo{IsDir: true}, nil
	}
	out, err := d.client.HeadObject(ctx, &s3api.HeadObjectInput{Bucket: &d.bucket, Key: &k})
	if err == nil {
		fi := filesystem.FileInfo{Path: d.rel(k), Size: aws.ToInt64(out.ContentLength), MimeType: aws.ToString(out.ContentType)}
		if out.LastModified != nil {
			fi.LastModified = *out.LastModified
		}
		return fi, nil
	}
	if !notFound(err) {
		return filesystem.FileInfo{}, wrap("reading the metadata of", path, err)
	}
	ok, err := d.dirExists(ctx, k+"/")
	if err != nil {
		return filesystem.FileInfo{}, err
	}
	if !ok {
		return filesystem.FileInfo{}, fmt.Errorf("s3: reading the metadata of %s: %w", path, fs.ErrNotExist)
	}
	return filesystem.FileInfo{Path: d.rel(k), IsDir: true}, nil
}

// Delete removes files; a missing file is not an error.
func (d *Disk) Delete(ctx context.Context, paths ...string) error {
	for _, p := range paths {
		k, err := d.key(p)
		if err != nil {
			return err
		}
		if _, err := d.client.DeleteObject(ctx, &s3api.DeleteObjectInput{Bucket: &d.bucket, Key: &k}); err != nil && !notFound(err) {
			return wrap("deleting", p, err)
		}
	}
	return nil
}

// Copy copies a file. With retain_visibility (the default) the copy gets
// the source's visibility, else the disk's.
func (d *Disk) Copy(ctx context.Context, from, to string) error {
	fk, err := d.key(from)
	if err != nil {
		return err
	}
	tk, err := d.key(to)
	if err != nil {
		return err
	}
	vis := d.visibility
	if d.retainVis {
		if vis, err = d.visibilityOf(ctx, fk); err != nil {
			return wrap("copying", from, err)
		}
	}
	_, err = d.client.CopyObject(ctx, &s3api.CopyObjectInput{
		Bucket:     &d.bucket,
		Key:        &tk,
		CopySource: aws.String(d.bucket + "/" + escapeKey(fk)),
		ACL:        acl(vis),
	})
	if err != nil {
		return wrap("copying", from, err)
	}
	return nil
}

// Move copies a file, then deletes the source.
func (d *Disk) Move(ctx context.Context, from, to string) error {
	if err := d.Copy(ctx, from, to); err != nil {
		return err
	}
	return d.Delete(ctx, from)
}

// List yields the files and directories under dir. Directories are the
// key prefixes of the objects (and "dir/" markers), each once.
func (d *Disk) List(ctx context.Context, dir string, recursive bool) iter.Seq2[filesystem.FileInfo, error] {
	return func(yield func(filesystem.FileInfo, error) bool) {
		prefix, err := d.dirPrefix(dir)
		if err != nil {
			yield(filesystem.FileInfo{}, err)
			return
		}
		in := &s3api.ListObjectsV2Input{Bucket: &d.bucket, Prefix: &prefix}
		if !recursive {
			in.Delimiter = aws.String("/")
		}
		seen := map[string]bool{}
		dirOnce := func(key string) bool {
			p := d.rel(key)
			if p == "" || seen[p] {
				return true
			}
			seen[p] = true
			return yield(filesystem.FileInfo{Path: p, IsDir: true}, nil)
		}
		pages := s3api.NewListObjectsV2Paginator(d.client, in)
		for pages.HasMorePages() {
			out, err := pages.NextPage(ctx)
			if err != nil {
				yield(filesystem.FileInfo{}, fmt.Errorf("s3: listing %s: %w", dir, err))
				return
			}
			for _, cp := range out.CommonPrefixes {
				if !dirOnce(aws.ToString(cp.Prefix)) {
					return
				}
			}
			for _, obj := range out.Contents {
				k := aws.ToString(obj.Key)
				if k == prefix {
					continue // the directory's own marker
				}
				if recursive {
					// The implicit directories between dir and the key.
					segs := strings.Split(strings.TrimSuffix(strings.TrimPrefix(k, prefix), "/"), "/")
					for i := 1; i < len(segs); i++ {
						if !dirOnce(prefix + strings.Join(segs[:i], "/")) {
							return
						}
					}
				}
				if strings.HasSuffix(k, "/") {
					if !dirOnce(k) {
						return
					}
					continue
				}
				fi := filesystem.FileInfo{Path: d.rel(k), Size: aws.ToInt64(obj.Size)}
				if obj.LastModified != nil {
					fi.LastModified = *obj.LastModified
				}
				if !yield(fi, nil) {
					return
				}
			}
		}
	}
}

// MakeDirectory writes a "dir/" marker object, as Flysystem does.
func (d *Disk) MakeDirectory(ctx context.Context, path string) error {
	prefix, err := d.dirPrefix(path)
	if err != nil || prefix == "" {
		return err
	}
	_, err = d.client.PutObject(ctx, &s3api.PutObjectInput{
		Bucket: &d.bucket, Key: &prefix, Body: bytes.NewReader(nil), ACL: acl(d.dirVis),
	})
	if err != nil {
		return wrap("creating the directory", path, err)
	}
	return nil
}

// DeleteDirectory removes every object under the directory, in batches
// of a thousand (DeleteObjects).
func (d *Disk) DeleteDirectory(ctx context.Context, path string) error {
	prefix, err := d.dirPrefix(path)
	if err != nil {
		return err
	}
	if prefix == "" && d.root != "" {
		prefix = d.root + "/"
	}
	pages := s3api.NewListObjectsV2Paginator(d.client, &s3api.ListObjectsV2Input{Bucket: &d.bucket, Prefix: &prefix})
	for pages.HasMorePages() {
		out, err := pages.NextPage(ctx)
		if err != nil {
			return fmt.Errorf("s3: deleting the directory %s: %w", path, err)
		}
		if len(out.Contents) == 0 {
			continue
		}
		ids := make([]types.ObjectIdentifier, 0, len(out.Contents))
		for _, obj := range out.Contents {
			ids = append(ids, types.ObjectIdentifier{Key: obj.Key})
		}
		res, err := d.client.DeleteObjects(ctx, &s3api.DeleteObjectsInput{
			Bucket: &d.bucket, Delete: &types.Delete{Objects: ids, Quiet: aws.Bool(true)},
		})
		if err != nil {
			return fmt.Errorf("s3: deleting the directory %s: %w", path, err)
		}
		if len(res.Errors) > 0 {
			e := res.Errors[0]
			return fmt.Errorf("s3: deleting %s: %s", aws.ToString(e.Key), aws.ToString(e.Message))
		}
	}
	return nil
}

// SetVisibility changes a file's ACL (public-read or private).
func (d *Disk) SetVisibility(ctx context.Context, path string, v filesystem.Visibility) error {
	vis, err := filesystem.ParseVisibility(string(v))
	if err != nil {
		return err
	}
	k, err := d.key(path)
	if err != nil {
		return err
	}
	if _, err := d.client.PutObjectAcl(ctx, &s3api.PutObjectAclInput{Bucket: &d.bucket, Key: &k, ACL: acl(vis)}); err != nil {
		return wrap("setting the visibility of", path, err)
	}
	return nil
}

// Visibility reads a file's ACL: public when all users may read it.
func (d *Disk) Visibility(ctx context.Context, path string) (filesystem.Visibility, error) {
	k, err := d.key(path)
	if err != nil {
		return "", err
	}
	v, err := d.visibilityOf(ctx, k)
	if err != nil {
		return "", wrap("reading the visibility of", path, err)
	}
	return v, nil
}

func (d *Disk) visibilityOf(ctx context.Context, k string) (filesystem.Visibility, error) {
	out, err := d.client.GetObjectAcl(ctx, &s3api.GetObjectAclInput{Bucket: &d.bucket, Key: &k})
	if err != nil {
		return "", err
	}
	return visibilityOfGrants(out.Grants), nil
}

func visibilityOfGrants(grants []types.Grant) filesystem.Visibility {
	for _, g := range grants {
		if g.Grantee != nil && aws.ToString(g.Grantee.URI) == allUsers && g.Permission == types.PermissionRead {
			return filesystem.Public
		}
	}
	return filesystem.Private
}

// Checksum returns the ETag for "md5" (or "etag"), as Flysystem's S3
// adapter does, when it is one; a multipart ETag ("…-N") or another
// algorithm is computed from the content.
func (d *Disk) Checksum(ctx context.Context, path, algo string) (string, error) {
	if algo == "md5" || algo == "etag" {
		k, err := d.key(path)
		if err != nil {
			return "", err
		}
		out, err := d.client.HeadObject(ctx, &s3api.HeadObjectInput{Bucket: &d.bucket, Key: &k})
		if err != nil {
			return "", wrap("reading the checksum of", path, err)
		}
		etag := strings.Trim(aws.ToString(out.ETag), `"`)
		if algo == "etag" || !strings.Contains(etag, "-") {
			return etag, nil
		}
	}
	rc, err := d.ReadStream(ctx, path)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	return filesystem.HashReader(rc, algo)
}

// escapeKey URL-escapes each segment of a key (CopySource, URLs).
func escapeKey(k string) string {
	parts := strings.Split(k, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// expiresIn is the presign duration until t.
func expiresIn(t time.Time) (time.Duration, error) {
	d := time.Until(t)
	if d <= 0 {
		return 0, errors.New("s3: the expiration time is in the past")
	}
	return d, nil
}
