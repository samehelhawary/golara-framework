package dynamodb

import (
	"context"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// TableAPI is the part of the DynamoDB client the table helpers use.
type TableAPI interface {
	CreateTable(ctx context.Context, in *ddb.CreateTableInput, opts ...func(*ddb.Options)) (*ddb.CreateTableOutput, error)
	UpdateTimeToLive(ctx context.Context, in *ddb.UpdateTimeToLiveInput, opts ...func(*ddb.Options)) (*ddb.UpdateTimeToLiveOutput, error)
}

func secondsOf(n int) time.Duration { return time.Duration(n) * time.Second }

func attr(name string) types.AttributeDefinition {
	return types.AttributeDefinition{AttributeName: aws.String(name), AttributeType: types.ScalarAttributeTypeS}
}

func keyOf(name string, t types.KeyType) types.KeySchemaElement {
	return types.KeySchemaElement{AttributeName: aws.String(name), KeyType: t}
}

// ttl enables DynamoDB's TTL on attribute.
func ttl(ctx context.Context, c TableAPI, table, attribute string) error {
	_, err := c.UpdateTimeToLive(ctx, &ddb.UpdateTimeToLiveInput{
		TableName: aws.String(table),
		TimeToLiveSpecification: &types.TimeToLiveSpecification{
			AttributeName: aws.String(attribute), Enabled: aws.Bool(true),
		},
	})
	return err
}

// CreateCacheTable creates a cache table keyed by keyAttribute ("key"),
// with TTL on expirationAttribute ("expires_at"), as the source's
// documentation describes.
func CreateCacheTable(ctx context.Context, c TableAPI, table, keyAttribute, expirationAttribute string) error {
	if keyAttribute == "" {
		keyAttribute = "key"
	}
	if expirationAttribute == "" {
		expirationAttribute = "expires_at"
	}
	if _, err := c.CreateTable(ctx, &ddb.CreateTableInput{
		TableName:            aws.String(table),
		AttributeDefinitions: []types.AttributeDefinition{attr(keyAttribute)},
		KeySchema:            []types.KeySchemaElement{keyOf(keyAttribute, types.KeyTypeHash)},
		BillingMode:          types.BillingModePayPerRequest,
	}); err != nil {
		return err
	}
	return ttl(ctx, c, table, expirationAttribute)
}

// CreateFailedJobsTable creates a failed-jobs table keyed by application
// and uuid, with TTL on expires_at.
func CreateFailedJobsTable(ctx context.Context, c TableAPI, table string) error {
	if _, err := c.CreateTable(ctx, &ddb.CreateTableInput{
		TableName:            aws.String(table),
		AttributeDefinitions: []types.AttributeDefinition{attr("application"), attr("uuid")},
		KeySchema:            []types.KeySchemaElement{keyOf("application", types.KeyTypeHash), keyOf("uuid", types.KeyTypeRange)},
		BillingMode:          types.BillingModePayPerRequest,
	}); err != nil {
		return err
	}
	return ttl(ctx, c, table, "expires_at")
}

// CreateBatchesTable creates the batches table keyed by application and
// id, with TTL on the repository's TTL attribute when it has a TTL: the
// source's createAwsDynamoTable.
func (r *BatchRepository) CreateBatchesTable(ctx context.Context, c TableAPI) error {
	if _, err := c.CreateTable(ctx, &ddb.CreateTableInput{
		TableName:            aws.String(r.o.Table),
		AttributeDefinitions: []types.AttributeDefinition{attr("application"), attr("id")},
		KeySchema:            []types.KeySchemaElement{keyOf("application", types.KeyTypeHash), keyOf("id", types.KeyTypeRange)},
		BillingMode:          types.BillingModePayPerRequest,
	}); err != nil {
		return err
	}
	if r.o.TTL <= 0 {
		return nil
	}
	return ttl(ctx, c, r.o.Table, r.o.TTLAttribute)
}
