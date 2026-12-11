// Package dynamodb holds the source framework's DynamoDB drivers: the
// cache store (DynamoDbStore and DynamoDbLock), which also backs the
// dynamodb session driver, the failed-job provider
// (DynamoDbFailedJobProvider) and the batch repository
// (DynamoBatchRepository). Items keep the source's attribute names and
// value formats, so a PHP application and a Golara one can share a
// table.
package dynamodb

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/smithy-go"

	"github.com/samehelhawary/golara-framework/contrib/aws/internal/awsconf"
)

// API is the part of the DynamoDB client the drivers use; a
// *dynamodb.Client implements it.
type API interface {
	GetItem(ctx context.Context, in *ddb.GetItemInput, opts ...func(*ddb.Options)) (*ddb.GetItemOutput, error)
	PutItem(ctx context.Context, in *ddb.PutItemInput, opts ...func(*ddb.Options)) (*ddb.PutItemOutput, error)
	UpdateItem(ctx context.Context, in *ddb.UpdateItemInput, opts ...func(*ddb.Options)) (*ddb.UpdateItemOutput, error)
	DeleteItem(ctx context.Context, in *ddb.DeleteItemInput, opts ...func(*ddb.Options)) (*ddb.DeleteItemOutput, error)
	BatchGetItem(ctx context.Context, in *ddb.BatchGetItemInput, opts ...func(*ddb.Options)) (*ddb.BatchGetItemOutput, error)
	BatchWriteItem(ctx context.Context, in *ddb.BatchWriteItemInput, opts ...func(*ddb.Options)) (*ddb.BatchWriteItemOutput, error)
	Query(ctx context.Context, in *ddb.QueryInput, opts ...func(*ddb.Options)) (*ddb.QueryOutput, error)
}

// Option tunes the client NewClient builds.
type Option func(*options)

type options struct {
	httpClient aws.HTTPClient
	client     []func(*ddb.Options)
}

// WithHTTPClient sets the client's HTTP client.
func WithHTTPClient(c aws.HTTPClient) Option { return func(o *options) { o.httpClient = c } }

// WithClientOptions changes the client options after the configuration is
// applied.
func WithClientOptions(fn func(*ddb.Options)) Option {
	return func(o *options) { o.client = append(o.client, fn) }
}

// NewClient builds a DynamoDB client from the source framework's store
// configuration: key, secret, token, region and endpoint (the source's
// CacheManager::newDynamodbClient).
func NewClient(ctx context.Context, cfg map[string]any, opts ...Option) (*ddb.Client, error) {
	var o options
	for _, fn := range opts {
		fn(&o)
	}
	ac, endpoint, err := awsconf.Load(ctx, cfg, o.httpClient)
	if err != nil {
		return nil, err
	}
	return ddb.NewFromConfig(ac, func(do *ddb.Options) {
		if endpoint != "" {
			do.BaseEndpoint = aws.String(endpoint)
		}
		for _, fn := range o.client {
			fn(do)
		}
	}), nil
}

// conditionFailed reports whether err is a failed condition check, the
// source's str_contains($e->getMessage(), 'ConditionalCheckFailed').
func conditionFailed(err error) bool {
	var cf *types.ConditionalCheckFailedException
	if errors.As(err, &cf) {
		return true
	}
	var api smithy.APIError
	return errors.As(err, &api) && api.ErrorCode() == "ConditionalCheckFailedException"
}

// validationFailed reports whether err is a ValidationException, which
// DynamoDB returns when an update adds to a value that is not a number.
func validationFailed(err error) bool {
	var api smithy.APIError
	return errors.As(err, &api) && api.ErrorCode() == "ValidationException"
}

func s(v string) *types.AttributeValueMemberS { return &types.AttributeValueMemberS{Value: v} }
func n(v string) *types.AttributeValueMemberN { return &types.AttributeValueMemberN{Value: v} }
