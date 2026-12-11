package s3

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	s3api "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/samehelhawary/golara-framework/filesystem"
)

// URL returns a file's public URL: the "url" configuration joined to the
// key, else the object URL of the endpoint (path style when
// use_path_style_endpoint), else the bucket's virtual-hosted AWS URL,
// as the S3 client's getObjectUrl.
func (d *Disk) URL(path string) (string, error) {
	k, err := d.key(path)
	if err != nil {
		return "", err
	}
	if base := str(d.cfg["url"]); base != "" {
		return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(k, "/"), nil
	}
	ek := escapeKey(k)
	if ep := str(d.cfg["endpoint"]); ep != "" {
		u, err := url.Parse(ep)
		if err != nil {
			return "", fmt.Errorf("s3: invalid endpoint: %w", err)
		}
		if boolOf(d.cfg["use_path_style_endpoint"]) {
			return strings.TrimRight(u.String(), "/") + "/" + d.bucket + "/" + ek, nil
		}
		u.Host = d.bucket + "." + u.Host
		return strings.TrimRight(u.String(), "/") + "/" + ek, nil
	}
	region := d.client.Options().Region
	if region == "" || region == "us-east-1" {
		return "https://" + d.bucket + ".s3.amazonaws.com/" + ek, nil
	}
	return "https://" + d.bucket + ".s3." + region + ".amazonaws.com/" + ek, nil
}

// TemporaryURL presigns a GET of the file until expires. Options are
// GetObject parameters: ResponseContentType, ResponseContentDisposition,
// ResponseCacheControl, ResponseContentEncoding, ResponseContentLanguage,
// ResponseExpires and VersionId. The "temporary_url" configuration
// replaces the URL's scheme, host and port.
func (d *Disk) TemporaryURL(ctx context.Context, path string, expires time.Time, opts ...filesystem.URLOption) (string, error) {
	k, err := d.key(path)
	if err != nil {
		return "", err
	}
	ttl, err := expiresIn(expires)
	if err != nil {
		return "", err
	}
	in := &s3api.GetObjectInput{Bucket: &d.bucket, Key: &k}
	for name, v := range filesystem.ApplyURLOptions(opts).Params {
		s := aws.String(str(v))
		switch name {
		case "ResponseContentType":
			in.ResponseContentType = s
		case "ResponseContentDisposition":
			in.ResponseContentDisposition = s
		case "ResponseCacheControl":
			in.ResponseCacheControl = s
		case "ResponseContentEncoding":
			in.ResponseContentEncoding = s
		case "ResponseContentLanguage":
			in.ResponseContentLanguage = s
		case "ResponseExpires":
			t, err := timeOf(v)
			if err != nil {
				return "", err
			}
			in.ResponseExpires = &t
		case "VersionId":
			in.VersionId = s
		default:
			return "", fmt.Errorf("s3: unsupported temporary URL option %q", name)
		}
	}
	req, err := d.presign.PresignGetObject(ctx, in, s3api.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("s3: presigning %s: %w", path, err)
	}
	return d.replaceBase(req.URL)
}

// TemporaryUploadURL presigns a PUT of the file until expires and
// returns the headers the upload must send. Options are PutObject
// parameters: ContentType, ACL, CacheControl, ContentDisposition,
// ContentEncoding and ContentLanguage.
func (d *Disk) TemporaryUploadURL(ctx context.Context, path string, expires time.Time, opts ...filesystem.URLOption) (filesystem.UploadURL, error) {
	k, err := d.key(path)
	if err != nil {
		return filesystem.UploadURL{}, err
	}
	ttl, err := expiresIn(expires)
	if err != nil {
		return filesystem.UploadURL{}, err
	}
	in := &s3api.PutObjectInput{Bucket: &d.bucket, Key: &k}
	for name, v := range filesystem.ApplyURLOptions(opts).Params {
		s := aws.String(str(v))
		switch name {
		case "ContentType":
			in.ContentType = s
		case "ACL":
			in.ACL = types.ObjectCannedACL(str(v))
		case "CacheControl":
			in.CacheControl = s
		case "ContentDisposition":
			in.ContentDisposition = s
		case "ContentEncoding":
			in.ContentEncoding = s
		case "ContentLanguage":
			in.ContentLanguage = s
		default:
			return filesystem.UploadURL{}, fmt.Errorf("s3: unsupported temporary upload URL option %q", name)
		}
	}
	req, err := d.presign.PresignPutObject(ctx, in, s3api.WithPresignExpires(ttl))
	if err != nil {
		return filesystem.UploadURL{}, fmt.Errorf("s3: presigning %s: %w", path, err)
	}
	u, err := d.replaceBase(req.URL)
	if err != nil {
		return filesystem.UploadURL{}, err
	}
	headers := make(map[string]string, len(req.SignedHeader))
	for name, vs := range req.SignedHeader {
		if len(vs) > 0 {
			headers[name] = vs[0]
		}
	}
	return filesystem.UploadURL{URL: u, Headers: headers}, nil
}

// replaceBase is the source's replaceBaseUrl with the "temporary_url"
// configuration.
func (d *Disk) replaceBase(raw string) (string, error) {
	base := str(d.cfg["temporary_url"])
	if base == "" {
		return raw, nil
	}
	b, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("s3: invalid temporary_url: %w", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	u.Scheme, u.Host = b.Scheme, b.Host
	return u.String(), nil
}
