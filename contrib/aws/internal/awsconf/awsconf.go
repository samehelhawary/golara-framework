// Package awsconf builds an aws.Config from the source framework's
// connection settings shared by the DynamoDB and SQS drivers: key,
// secret, token, region and endpoint, with credentials false for
// anonymous access.
package awsconf

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
)

// Load returns the AWS configuration for cfg and its endpoint ("" for
// the service's own). Key and secret (and token) are static
// credentials, as the source's withCredentials; without them the SDK's
// default chain is used. A region is required by the SDK; "us-east-1"
// is used when none is configured, as the source's configuration files
// default AWS_DEFAULT_REGION.
func Load(ctx context.Context, cfg map[string]any, client aws.HTTPClient) (aws.Config, string, error) {
	var loads []func(*awsconfig.LoadOptions) error
	region := Str(cfg["region"])
	if region == "" {
		region = "us-east-1"
	}
	loads = append(loads, awsconfig.WithRegion(region))
	if b, ok := cfg["credentials"].(bool); ok && !b {
		loads = append(loads, awsconfig.WithCredentialsProvider(aws.AnonymousCredentials{}))
	} else if key, secret := Str(cfg["key"]), Str(cfg["secret"]); key != "" && secret != "" {
		loads = append(loads, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(key, secret, Str(cfg["token"]))))
	}
	if client != nil {
		loads = append(loads, awsconfig.WithHTTPClient(client))
	}
	ac, err := awsconfig.LoadDefaultConfig(ctx, loads...)
	if err != nil {
		return aws.Config{}, "", fmt.Errorf("aws: loading the configuration: %w", err)
	}
	return ac, Str(cfg["endpoint"]), nil
}

// Str is a configuration value as a string ("" for nil).
func Str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	return fmt.Sprint(v)
}

// Int is a configuration value as an int (0 when it is not a number).
func Int(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		var n int
		if _, err := fmt.Sscan(x, &n); err == nil {
			return n
		}
	}
	return 0
}

// Bool is a configuration value as a bool.
func Bool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "true" || x == "1"
	case int:
		return x != 0
	}
	return false
}
