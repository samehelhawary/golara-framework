package s3

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/credentials/ec2rolecreds"
	"github.com/aws/aws-sdk-go-v2/credentials/endpointcreds"
	s3api "github.com/aws/aws-sdk-go-v2/service/s3"
)

// Option tunes a disk beyond its configuration.
type Option func(*options)

type options struct {
	httpClient s3api.HTTPClient
	client     []func(*s3api.Options)
	partSize   int64
}

// WithHTTPClient sets the HTTP client of the S3 client (and of the
// container credential provider).
func WithHTTPClient(c s3api.HTTPClient) Option {
	return func(o *options) { o.httpClient = c }
}

// WithClientOptions changes the S3 client options after the configuration
// is applied.
func WithClientOptions(fn func(*s3api.Options)) Option {
	return func(o *options) { o.client = append(o.client, fn) }
}

// WithPartSize sets the multipart upload part size (and the size above
// which Put uploads in parts). S3 requires at least 5 MiB; the default is
// 16 MiB, Flysystem's mup_threshold.
func WithPartSize(n int64) Option {
	return func(o *options) { o.partSize = n }
}

// DefaultPartSize is the default multipart part size and threshold.
const DefaultPartSize = 16 << 20

// minPartSize is S3's smallest part (every part but the last).
const minPartSize = 5 << 20

// newClient builds the S3 client from the source framework's disk
// configuration: key, secret, token, credentials, region, endpoint,
// use_path_style_endpoint, and the Go addition
// request_checksum_calculation ("when_supported" or "when_required", for
// providers such as R2 that reject the SDK's default checksums).
func newClient(ctx context.Context, cfg map[string]any, o *options) (*s3api.Client, error) {
	creds, err := credentialsFrom(cfg, o)
	if err != nil {
		return nil, err
	}
	var loads []func(*awsconfig.LoadOptions) error
	if region := str(cfg["region"]); region != "" {
		loads = append(loads, awsconfig.WithRegion(region))
	}
	if creds != nil {
		loads = append(loads, awsconfig.WithCredentialsProvider(creds))
	}
	if o.httpClient != nil {
		loads = append(loads, awsconfig.WithHTTPClient(o.httpClient))
	}
	ac, err := awsconfig.LoadDefaultConfig(ctx, loads...)
	if err != nil {
		return nil, fmt.Errorf("s3: loading the AWS configuration: %w", err)
	}
	var calc aws.RequestChecksumCalculation
	switch v := str(cfg["request_checksum_calculation"]); v {
	case "":
	case "when_supported":
		calc = aws.RequestChecksumCalculationWhenSupported
	case "when_required":
		calc = aws.RequestChecksumCalculationWhenRequired
	default:
		return nil, fmt.Errorf("s3: invalid request_checksum_calculation [%s]", v)
	}
	return s3api.NewFromConfig(ac, func(so *s3api.Options) {
		// An explicit endpoint wins over AWS_ENDPOINT_URL(_S3), as the
		// source's testS3DisksRouteAccessPointsAndR2ToTheirOwnEndpoints
		// expects.
		if ep := str(cfg["endpoint"]); ep != "" {
			so.BaseEndpoint = aws.String(ep)
		}
		so.UsePathStyle = boolOf(cfg["use_path_style_endpoint"])
		// S3-compatible servers often send no response checksum; the
		// SDK would log that on every read.
		so.DisableLogOutputChecksumValidationSkipped = true
		if calc != 0 {
			so.RequestChecksumCalculation = calc
		}
		for _, fn := range o.client {
			fn(so)
		}
	}), nil
}

// credentialsFrom is the source's formatS3Config: credentials false is
// anonymous; credentials "ecs" or "instance" (or a map with "provider")
// is the container or instance provider, memoized; else key and secret
// (and token) are static credentials; else nil, the SDK's default chain.
func credentialsFrom(cfg map[string]any, o *options) (aws.CredentialsProvider, error) {
	raw, set := cfg["credentials"]
	if set {
		if b, ok := raw.(bool); ok && !b {
			return aws.AnonymousCredentials{}, nil
		}
		var provider string
		popts := map[string]any{}
		switch x := raw.(type) {
		case string:
			provider = x
		case map[string]any:
			provider = str(x["provider"])
			for k, v := range x {
				if k != "provider" {
					popts[k] = v
				}
			}
			if provider == "" {
				if key, secret := str(x["key"]), str(x["secret"]); key != "" && secret != "" {
					return credentials.NewStaticCredentialsProvider(key, secret, str(x["token"])), nil
				}
			}
		case aws.CredentialsProvider:
			return x, nil
		}
		if provider != "" {
			p, err := providerFor(provider, popts, o)
			if err != nil {
				return nil, err
			}
			return aws.NewCredentialsCache(p), nil
		}
	}
	if key, secret := str(cfg["key"]), str(cfg["secret"]); key != "" && secret != "" {
		return credentials.NewStaticCredentialsProvider(key, secret, str(cfg["token"])), nil
	}
	return nil, nil
}

func providerFor(name string, popts map[string]any, o *options) (aws.CredentialsProvider, error) {
	timeout := time.Duration(0)
	if t, err := strconv.ParseFloat(str(popts["timeout"]), 64); err == nil && t > 0 {
		timeout = time.Duration(t * float64(time.Second))
	}
	switch name {
	case "ecs":
		endpoint, err := containerEndpoint()
		if err != nil {
			return nil, err
		}
		return endpointcreds.New(endpoint, func(eo *endpointcreds.Options) {
			eo.AuthorizationToken = os.Getenv("AWS_CONTAINER_AUTHORIZATION_TOKEN")
			if f := os.Getenv("AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE"); f != "" {
				eo.AuthorizationTokenProvider = endpointcreds.TokenProviderFunc(func() (string, error) {
					b, err := os.ReadFile(f)
					return strings.TrimSpace(string(b)), err
				})
			}
			if c := httpClientFor(o, timeout); c != nil {
				eo.HTTPClient = c
			}
		}), nil
	case "instance":
		return ec2rolecreds.New(), nil
	}
	return nil, fmt.Errorf("s3: invalid credential provider [%s]", name)
}

func httpClientFor(o *options, timeout time.Duration) endpointcreds.HTTPClient {
	if o.httpClient != nil {
		return o.httpClient
	}
	if timeout > 0 {
		return &http.Client{Timeout: timeout}
	}
	return nil
}

// containerEndpoint is the ECS/EKS credentials URL from the environment,
// with the SDKs' host rule: a full URI over plain HTTP must name a
// loopback or the container metadata address.
func containerEndpoint() (string, error) {
	if rel := os.Getenv("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI"); rel != "" {
		return "http://169.254.170.2" + rel, nil
	}
	full := os.Getenv("AWS_CONTAINER_CREDENTIALS_FULL_URI")
	if full == "" {
		return "", errors.New("s3: the ecs credential provider needs AWS_CONTAINER_CREDENTIALS_RELATIVE_URI or AWS_CONTAINER_CREDENTIALS_FULL_URI")
	}
	u, err := url.Parse(full)
	if err != nil {
		return "", fmt.Errorf("s3: invalid AWS_CONTAINER_CREDENTIALS_FULL_URI: %w", err)
	}
	if u.Scheme == "https" {
		return full, nil
	}
	host := u.Hostname()
	if host == "localhost" || host == "169.254.170.2" || host == "169.254.170.23" || host == "fd00:ec2::23" {
		return full, nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return full, nil
	}
	return "", fmt.Errorf("s3: unsupported host %q in AWS_CONTAINER_CREDENTIALS_FULL_URI", host)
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
