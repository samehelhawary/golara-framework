// Package s3 is the S3 disk of the filesystem package: Flysystem's
// AwsS3V3 adapter and the source framework's AwsS3V3Adapter (URLs,
// presigned temporary and upload URLs) on aws-sdk-go-v2. It works with
// AWS S3 and compatible stores (MinIO, R2, …) through the endpoint and
// use_path_style_endpoint configuration.
//
//	s3.Register(app.Storage())
//
// with a disk configured as in the source framework:
//
//	"s3": {"driver": "s3", "key": …, "secret": …, "region": "us-east-1",
//	       "bucket": "my-bucket", "url": …, "endpoint": …,
//	       "use_path_style_endpoint": false}
package s3
