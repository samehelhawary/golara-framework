package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	s3api "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/samehelhawary/golara-framework/filesystem"
)

// Put writes r to path. A stream that fits in one part is a single
// PutObject; a longer one is a multipart upload of part-size pieces, one
// part in memory at a time, aborted on failure. The content type is the
// WithMimeType option, else detected from the path and the first bytes.
func (d *Disk) Put(ctx context.Context, path string, r io.Reader, opts ...filesystem.PutOption) error {
	k, err := d.key(path)
	if err != nil {
		return err
	}
	o := filesystem.ApplyPutOptions(opts)
	vis := d.visibility
	if o.Visibility != "" {
		if vis, err = filesystem.ParseVisibility(string(o.Visibility)); err != nil {
			return err
		}
	}
	first, err := readPart(r, d.partSize)
	if err != nil {
		return fmt.Errorf("s3: writing %s: %w", path, err)
	}
	ct := o.MimeType
	if ct == "" {
		ct = filesystem.DetectMimeType(k, first[:min(len(first), 512)])
	}
	extra := maps.Clone(d.defaults)
	if extra == nil {
		extra = map[string]any{}
	}
	maps.Copy(extra, o.Extra)
	w := writeParams{acl: acl(vis), contentType: ct, metadata: o.Metadata}
	if err := w.apply(extra); err != nil {
		return err
	}
	if int64(len(first)) < d.partSize {
		in := &s3api.PutObjectInput{Bucket: &d.bucket, Key: &k, Body: bytes.NewReader(first)}
		w.putObject(in)
		if _, err := d.client.PutObject(ctx, in); err != nil {
			return wrap("writing", path, err)
		}
		return nil
	}
	return d.multipart(ctx, path, k, first, r, w)
}

func (d *Disk) multipart(ctx context.Context, path, k string, first []byte, r io.Reader, w writeParams) error {
	in := &s3api.CreateMultipartUploadInput{Bucket: &d.bucket, Key: &k}
	w.createMultipart(in)
	up, err := d.client.CreateMultipartUpload(ctx, in)
	if err != nil {
		return wrap("writing", path, err)
	}
	abort := func(cause error) error {
		// Abort with a fresh context: ctx may be the reason for failing.
		actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_, aerr := d.client.AbortMultipartUpload(actx, &s3api.AbortMultipartUploadInput{Bucket: &d.bucket, Key: &k, UploadId: up.UploadId})
		return errors.Join(fmt.Errorf("s3: writing %s: %w", path, cause), aerr)
	}
	var parts []types.CompletedPart
	part := first
	for n := int32(1); len(part) > 0; n++ {
		out, err := d.client.UploadPart(ctx, &s3api.UploadPartInput{
			Bucket: &d.bucket, Key: &k, UploadId: up.UploadId, PartNumber: aws.Int32(n), Body: bytes.NewReader(part),
		})
		if err != nil {
			return abort(err)
		}
		parts = append(parts, types.CompletedPart{
			ETag: out.ETag, PartNumber: aws.Int32(n),
			ChecksumCRC32: out.ChecksumCRC32, ChecksumCRC32C: out.ChecksumCRC32C,
			ChecksumCRC64NVME: out.ChecksumCRC64NVME, ChecksumSHA1: out.ChecksumSHA1, ChecksumSHA256: out.ChecksumSHA256,
		})
		if int64(len(part)) < d.partSize {
			break
		}
		if part, err = readPart(r, d.partSize); err != nil {
			return abort(err)
		}
	}
	_, err = d.client.CompleteMultipartUpload(ctx, &s3api.CompleteMultipartUploadInput{
		Bucket: &d.bucket, Key: &k, UploadId: up.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: parts},
	})
	if err != nil {
		return abort(err)
	}
	return nil
}

// readPart reads up to n bytes; fewer means the stream ended.
func readPart(r io.Reader, n int64) ([]byte, error) {
	var buf bytes.Buffer
	_, err := io.Copy(&buf, io.LimitReader(r, n))
	return buf.Bytes(), err
}

// writeParams are the PutObject/CreateMultipartUpload parameters of a
// write: Flysystem's AwsS3V3Adapter AVAILABLE_OPTIONS that apply.
type writeParams struct {
	acl                types.ObjectCannedACL
	contentType        string
	metadata           map[string]string
	cacheControl       *string
	contentDisposition *string
	contentEncoding    *string
	contentLanguage    *string
	expires            *time.Time
	sse                types.ServerSideEncryption
	sseKMSKeyID        *string
	storageClass       types.StorageClass
	tagging            *string
	websiteRedirect    *string
}

// apply reads the driver options ("options" in the disk configuration,
// then WithOption): CacheControl, ContentDisposition, ContentEncoding,
// ContentLanguage, ContentType, Expires, ACL, ServerSideEncryption,
// SSEKMSKeyId, StorageClass, Tagging, WebsiteRedirectLocation and
// Metadata. Others are ignored, as Flysystem filters them.
func (w *writeParams) apply(extra map[string]any) error {
	for k, v := range extra {
		s := str(v)
		switch k {
		case "CacheControl":
			w.cacheControl = aws.String(s)
		case "ContentDisposition":
			w.contentDisposition = aws.String(s)
		case "ContentEncoding":
			w.contentEncoding = aws.String(s)
		case "ContentLanguage":
			w.contentLanguage = aws.String(s)
		case "ContentType":
			w.contentType = s
		case "ACL":
			w.acl = types.ObjectCannedACL(s)
		case "ServerSideEncryption":
			w.sse = types.ServerSideEncryption(s)
		case "SSEKMSKeyId":
			w.sseKMSKeyID = aws.String(s)
		case "StorageClass":
			w.storageClass = types.StorageClass(s)
		case "Tagging":
			w.tagging = aws.String(s)
		case "WebsiteRedirectLocation":
			w.websiteRedirect = aws.String(s)
		case "Expires":
			t, err := timeOf(v)
			if err != nil {
				return err
			}
			w.expires = &t
		case "Metadata":
			md, ok := v.(map[string]string)
			if !ok {
				if m, ok2 := v.(map[string]any); ok2 {
					md = map[string]string{}
					for mk, mv := range m {
						md[mk] = str(mv)
					}
				}
			}
			if w.metadata == nil {
				w.metadata = map[string]string{}
			}
			maps.Copy(w.metadata, md)
		}
	}
	return nil
}

func timeOf(v any) (time.Time, error) {
	switch x := v.(type) {
	case time.Time:
		return x, nil
	case int:
		return time.Unix(int64(x), 0), nil
	case int64:
		return time.Unix(x, 0), nil
	case string:
		if n, err := strconv.ParseInt(x, 10, 64); err == nil {
			return time.Unix(n, 0), nil
		}
		return time.Parse(time.RFC3339, x)
	}
	return time.Time{}, fmt.Errorf("s3: invalid Expires option %v", v)
}

func (w *writeParams) putObject(in *s3api.PutObjectInput) {
	in.ACL = w.acl
	if w.contentType != "" {
		in.ContentType = aws.String(w.contentType)
	}
	in.Metadata = w.metadata
	in.CacheControl, in.ContentDisposition, in.ContentEncoding, in.ContentLanguage = w.cacheControl, w.contentDisposition, w.contentEncoding, w.contentLanguage
	in.Expires = w.expires
	in.ServerSideEncryption, in.SSEKMSKeyId, in.StorageClass = w.sse, w.sseKMSKeyID, w.storageClass
	in.Tagging, in.WebsiteRedirectLocation = w.tagging, w.websiteRedirect
}

func (w *writeParams) createMultipart(in *s3api.CreateMultipartUploadInput) {
	in.ACL = w.acl
	if w.contentType != "" {
		in.ContentType = aws.String(w.contentType)
	}
	in.Metadata = w.metadata
	in.CacheControl, in.ContentDisposition, in.ContentEncoding, in.ContentLanguage = w.cacheControl, w.contentDisposition, w.contentEncoding, w.contentLanguage
	in.Expires = w.expires
	in.ServerSideEncryption, in.SSEKMSKeyId, in.StorageClass = w.sse, w.sseKMSKeyID, w.storageClass
	in.Tagging, in.WebsiteRedirectLocation = w.tagging, w.websiteRedirect
}
