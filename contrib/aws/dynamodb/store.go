package dynamodb

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/samehelhawary/golara-framework/cache"
)

// ErrFlushUnsupported is returned by Flush: the source framework's
// "DynamoDb does not support flushing an entire table".
var ErrFlushUnsupported = errors.New("dynamodb: DynamoDb does not support flushing an entire table. Please create a new table")

// defaultLockTTL is how long a lock without a time to live is held:
// DynamoDbLock's 86400 seconds.
const defaultLockTTL = 86400 * time.Second

// forever is how far ahead a value without expiry expires. The source
// stores forever values five years (and more) ahead; DynamoDB items need
// an expires_at for the conditions on it to hold.
const forever = 5 * 365 * 24 * time.Hour

// Batch limits of DynamoDB.
const (
	batchGetLimit   = 100
	batchWriteLimit = 25
	batchRetries    = 8
)

// StoreOptions configures a Store; the zero values are the source's
// defaults.
type StoreOptions struct {
	// Table is the table name ("cache").
	Table string
	// KeyAttribute, ValueAttribute and ExpirationAttribute name the
	// attributes ("key", "value", "expires_at").
	KeyAttribute, ValueAttribute, ExpirationAttribute string
	// Prefix is put before every key.
	Prefix string
	// Now is the clock (time.Now).
	Now func() time.Time
}

// Store is the source framework's DynamoDbStore: values in a table keyed
// by a string attribute, with a numeric expiration attribute that
// DynamoDB's TTL can remove. Integers are stored as numbers (N) so they
// can be incremented, other UTF-8 values as strings (S) and binary values
// as B. It provides locks (DynamoDbLock) through conditional writes.
type Store struct {
	c                          API
	table, key, value, expires string
	prefix                     string
	now                        func() time.Time
}

var (
	_ cache.LockStore  = (*Store)(nil)
	_ cache.LockDriver = (*Store)(nil)
)

// NewStore returns a store on the client c.
func NewStore(c API, o StoreOptions) *Store {
	st := &Store{c: c, table: o.Table, key: o.KeyAttribute, value: o.ValueAttribute,
		expires: o.ExpirationAttribute, prefix: o.Prefix, now: o.Now}
	if st.table == "" {
		st.table = "cache"
	}
	if st.key == "" {
		st.key = "key"
	}
	if st.value == "" {
		st.value = "value"
	}
	if st.expires == "" {
		st.expires = "expires_at"
	}
	if st.now == nil {
		st.now = time.Now
	}
	return st
}

// Prefix returns the key prefix.
func (st *Store) Prefix() string { return st.prefix }

// Table returns the table name.
func (st *Store) Table() string { return st.table }

func (st *Store) itemKey(key string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{st.key: s(st.prefix + key)}
}

func (st *Store) unix() int64 { return st.now().Unix() }

// expiry is the source's toTimestamp: now plus ttl in whole seconds; a
// ttl of 0 or less is no expiry here (forever), as the Store contract
// says, where the source would expire the value at once.
func (st *Store) expiry(ttl time.Duration) string {
	if ttl <= 0 {
		ttl = forever
	}
	secs := int64(ttl / time.Second)
	if ttl%time.Second != 0 {
		secs++
	}
	return strconv.FormatInt(st.unix()+secs, 10)
}

// encode is the source's type and serialize: integers are numbers,
// everything else a string (or binary when it is not UTF-8, which a
// DynamoDB string cannot hold).
func encode(v []byte) types.AttributeValue {
	if isInteger(v) {
		return n(string(v))
	}
	if !utf8.Valid(v) {
		return &types.AttributeValueMemberB{Value: v}
	}
	return s(string(v))
}

// isInteger reports whether v is an integer DynamoDB keeps as written:
// no sign but a leading minus, no leading zeros, at most 38 digits.
func isInteger(v []byte) bool {
	d := v
	if len(d) > 0 && d[0] == '-' {
		d = d[1:]
	}
	if len(d) == 0 || len(d) > 38 || (len(d) > 1 && d[0] == '0') || (len(v) > 1 && v[0] == '-' && d[0] == '0') {
		return false
	}
	for _, c := range d {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// decode returns the value of an item's value attribute.
func decode(v types.AttributeValue) ([]byte, bool) {
	switch x := v.(type) {
	case *types.AttributeValueMemberS:
		return []byte(x.Value), true
	case *types.AttributeValueMemberN:
		return []byte(x.Value), true
	case *types.AttributeValueMemberB:
		return x.Value, true
	}
	return nil, false
}

// expired is the source's isExpired: the expiration attribute is now or
// earlier.
func (st *Store) expired(item map[string]types.AttributeValue, now int64) bool {
	e, ok := item[st.expires].(*types.AttributeValueMemberN)
	if !ok {
		return false
	}
	at, err := strconv.ParseFloat(e.Value, 64)
	return err == nil && float64(now) >= at
}

func (st *Store) valueOf(item map[string]types.AttributeValue, now int64) ([]byte, bool) {
	if item == nil || st.expired(item, now) {
		return nil, false
	}
	return decode(item[st.value])
}

// Get returns the value at key.
func (st *Store) Get(ctx context.Context, key string) ([]byte, bool, error) {
	out, err := st.c.GetItem(ctx, &ddb.GetItemInput{
		TableName: aws.String(st.table), Key: st.itemKey(key), ConsistentRead: aws.Bool(false),
	})
	if err != nil {
		return nil, false, err
	}
	v, ok := st.valueOf(out.Item, st.unix())
	return v, ok, nil
}

// Many returns the values at keys with BatchGetItem, 100 keys a request.
func (st *Store) Many(ctx context.Context, keys []string) (map[string][]byte, error) {
	res := make(map[string][]byte, len(keys))
	seen := make(map[string]bool, len(keys))
	var uniq []string
	for _, k := range keys {
		if !seen[k] {
			seen[k] = true
			uniq = append(uniq, k)
		}
	}
	now := st.unix()
	for start := 0; start < len(uniq); start += batchGetLimit {
		chunk := uniq[start:min(start+batchGetLimit, len(uniq))]
		ks := make([]map[string]types.AttributeValue, len(chunk))
		for i, k := range chunk {
			ks[i] = st.itemKey(k)
		}
		req := map[string]types.KeysAndAttributes{st.table: {Keys: ks, ConsistentRead: aws.Bool(false)}}
		for try := 0; len(req) > 0; try++ {
			if try > batchRetries {
				return nil, fmt.Errorf("dynamodb: %d keys left unprocessed", len(req[st.table].Keys))
			}
			if try > 0 {
				if err := backoff(ctx, try); err != nil {
					return nil, err
				}
			}
			out, err := st.c.BatchGetItem(ctx, &ddb.BatchGetItemInput{RequestItems: req})
			if err != nil {
				return nil, err
			}
			for _, item := range out.Responses[st.table] {
				k, ok := item[st.key].(*types.AttributeValueMemberS)
				if !ok {
					continue
				}
				if v, ok := st.valueOf(item, now); ok {
					res[strings.TrimPrefix(k.Value, st.prefix)] = v
				}
			}
			req = out.UnprocessedKeys
		}
	}
	return res, nil
}

// backoff waits before retrying unprocessed batch items.
func backoff(ctx context.Context, try int) error {
	t := time.NewTimer(time.Duration(try*try) * 20 * time.Millisecond)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (st *Store) item(key string, value []byte, expires string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		st.key: s(st.prefix + key), st.value: encode(value), st.expires: n(expires),
	}
}

// Put stores value at key.
func (st *Store) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	_, err := st.c.PutItem(ctx, &ddb.PutItemInput{TableName: aws.String(st.table), Item: st.item(key, value, st.expiry(ttl))})
	return err
}

// PutMany stores values with BatchWriteItem, 25 items a request.
func (st *Store) PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	if len(values) == 0 {
		return nil
	}
	exp := st.expiry(ttl)
	reqs := make([]types.WriteRequest, 0, len(values))
	for k, v := range values {
		reqs = append(reqs, types.WriteRequest{PutRequest: &types.PutRequest{Item: st.item(k, v, exp)}})
	}
	for start := 0; start < len(reqs); start += batchWriteLimit {
		req := map[string][]types.WriteRequest{st.table: reqs[start:min(start+batchWriteLimit, len(reqs))]}
		for try := 0; len(req) > 0; try++ {
			if try > batchRetries {
				return fmt.Errorf("dynamodb: %d writes left unprocessed", len(req[st.table]))
			}
			if try > 0 {
				if err := backoff(ctx, try); err != nil {
					return err
				}
			}
			out, err := st.c.BatchWriteItem(ctx, &ddb.BatchWriteItemInput{RequestItems: req})
			if err != nil {
				return err
			}
			req = out.UnprocessedItems
		}
	}
	return nil
}

// Add stores value only when key is missing or expired, with a
// conditional write.
func (st *Store) Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	_, err := st.c.PutItem(ctx, &ddb.PutItemInput{
		TableName:                aws.String(st.table),
		Item:                     st.item(key, value, st.expiry(ttl)),
		ConditionExpression:      aws.String("attribute_not_exists(#key) OR #expires_at <= :now"),
		ExpressionAttributeNames: map[string]string{"#key": st.key, "#expires_at": st.expires},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":now": n(strconv.FormatInt(st.unix(), 10)),
		},
	})
	if conditionFailed(err) {
		return false, nil
	}
	return err == nil, err
}

// Forget removes key and reports whether it held a live value.
func (st *Store) Forget(ctx context.Context, key string) (bool, error) {
	out, err := st.c.DeleteItem(ctx, &ddb.DeleteItemInput{
		TableName: aws.String(st.table), Key: st.itemKey(key), ReturnValues: types.ReturnValueAllOld,
	})
	if err != nil {
		return false, err
	}
	_, ok := st.valueOf(out.Attributes, st.unix())
	return ok, nil
}

// Increment adds by to the number at key with an UpdateItem. A missing
// or expired key starts at 0 and is stored without expiry (the source
// returns false); a value stored as a string ("i:4;" from the PHP codec,
// or a numeric string) is read and rewritten with a conditional write.
func (st *Store) Increment(ctx context.Context, key string, by int64) (int64, error) {
	for range batchRetries {
		v, done, err := st.update(ctx, key, by)
		if done || err != nil {
			return v, err
		}
		ok, err := st.Add(ctx, key, []byte(strconv.FormatInt(by, 10)), 0)
		if err != nil {
			return 0, err
		}
		if ok {
			return by, nil
		}
	}
	return 0, fmt.Errorf("dynamodb: incrementing [%s] kept conflicting", key)
}

// Decrement subtracts by from the number at key.
func (st *Store) Decrement(ctx context.Context, key string, by int64) (int64, error) {
	return st.Increment(ctx, key, -by)
}

// update is the source's increment; done is false when the key is
// missing or expired.
func (st *Store) update(ctx context.Context, key string, by int64) (int64, bool, error) {
	out, err := st.c.UpdateItem(ctx, &ddb.UpdateItemInput{
		TableName:                aws.String(st.table),
		Key:                      st.itemKey(key),
		ConditionExpression:      aws.String("attribute_exists(#key) AND #expires_at > :now"),
		UpdateExpression:         aws.String("SET #value = #value + :amount"),
		ExpressionAttributeNames: map[string]string{"#key": st.key, "#value": st.value, "#expires_at": st.expires},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":now":    n(strconv.FormatInt(st.unix(), 10)),
			":amount": n(strconv.FormatInt(by, 10)),
		},
		ReturnValues: types.ReturnValueUpdatedNew,
	})
	switch {
	case conditionFailed(err):
		return 0, false, nil
	case validationFailed(err):
		return st.rewrite(ctx, key, by)
	case err != nil:
		return 0, false, err
	}
	v, ok := out.Attributes[st.value].(*types.AttributeValueMemberN)
	if !ok {
		return 0, false, fmt.Errorf("dynamodb: increment of [%s] returned no number", key)
	}
	i, err := strconv.ParseInt(v.Value, 10, 64)
	if err != nil {
		return 0, false, cache.ErrNotInteger
	}
	return i, true, nil
}

// rewrite increments a value stored as a string: it reads it, parses an
// integer (or the PHP serialized "i:N;") and writes the sum back if the
// value did not change meanwhile.
func (st *Store) rewrite(ctx context.Context, key string, by int64) (int64, bool, error) {
	out, err := st.c.GetItem(ctx, &ddb.GetItemInput{TableName: aws.String(st.table), Key: st.itemKey(key), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return 0, false, err
	}
	old, ok := st.valueOf(out.Item, st.unix())
	if !ok {
		return 0, false, nil
	}
	raw := string(old)
	if strings.HasPrefix(raw, "i:") && strings.HasSuffix(raw, ";") {
		raw = raw[2 : len(raw)-1]
	}
	cur, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false, cache.ErrNotInteger
	}
	next := cur + by
	item := out.Item
	item[st.value] = n(strconv.FormatInt(next, 10))
	_, err = st.c.PutItem(ctx, &ddb.PutItemInput{
		TableName:                 aws.String(st.table),
		Item:                      item,
		ConditionExpression:       aws.String("#value = :old"),
		ExpressionAttributeNames:  map[string]string{"#value": st.value},
		ExpressionAttributeValues: map[string]types.AttributeValue{":old": encode(old)},
	})
	if conditionFailed(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return next, true, nil
}

// Forever stores value without expiry.
func (st *Store) Forever(ctx context.Context, key string, value []byte) error {
	return st.Put(ctx, key, value, 0)
}

// Touch sets a new expiry on a live key.
func (st *Store) Touch(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	_, err := st.c.UpdateItem(ctx, &ddb.UpdateItemInput{
		TableName:                aws.String(st.table),
		Key:                      st.itemKey(key),
		UpdateExpression:         aws.String("SET #expiry = :expiry"),
		ConditionExpression:      aws.String("attribute_exists(#key) AND #expiry > :now"),
		ExpressionAttributeNames: map[string]string{"#key": st.key, "#expiry": st.expires},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":expiry": n(st.expiry(ttl)),
			":now":    n(strconv.FormatInt(st.unix(), 10)),
		},
	})
	if conditionFailed(err) {
		return false, nil
	}
	return err == nil, err
}

// Flush is not supported, as in the source: it returns
// ErrFlushUnsupported.
func (st *Store) Flush(context.Context) error { return ErrFlushUnsupported }

// Lock returns a lock on name: DynamoDbLock.
func (st *Store) Lock(name string, ttl time.Duration, owner ...string) cache.Lock {
	o := ""
	if len(owner) > 0 {
		o = owner[0]
	}
	return cache.NewLock(st, name, ttl, o)
}

// RestoreLock returns the lock on name for owner.
func (st *Store) RestoreLock(name, owner string) cache.Lock { return st.Lock(name, 0, owner) }

// phpString is PHP's serialize of a string, how the source stores a lock
// owner.
func phpString(v string) []byte { return fmt.Appendf(nil, "s:%d:\"%s\";", len(v), v) }

// unPHPString reverses phpString; other values are returned as they are.
func unPHPString(v []byte) string {
	sv := string(v)
	if !strings.HasPrefix(sv, "s:") || !strings.HasSuffix(sv, "\";") {
		return sv
	}
	length, rest, ok := strings.Cut(sv[2:], ":\"")
	if !ok {
		return sv
	}
	if l, err := strconv.Atoi(length); err != nil || l != len(rest)-2 {
		return sv
	}
	return rest[:len(rest)-2]
}

// Acquire is DynamoDbLock::acquire: add the owner, for ttl or a day.
func (st *Store) Acquire(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		ttl = defaultLockTTL
	}
	return st.Add(ctx, name, phpString(owner), ttl)
}

// Release frees the lock if owner holds it, with a conditional delete
// (the source reads the owner first, then deletes).
func (st *Store) Release(ctx context.Context, name, owner string) (bool, error) {
	_, err := st.c.DeleteItem(ctx, &ddb.DeleteItemInput{
		TableName:                 aws.String(st.table),
		Key:                       st.itemKey(name),
		ConditionExpression:       aws.String("#value = :owner AND #expires_at > :now"),
		ExpressionAttributeNames:  map[string]string{"#value": st.value, "#expires_at": st.expires},
		ExpressionAttributeValues: map[string]types.AttributeValue{":owner": encode(phpString(owner)), ":now": n(strconv.FormatInt(st.unix(), 10))},
	})
	if conditionFailed(err) {
		return false, nil
	}
	return err == nil, err
}

// ForceRelease removes the lock.
func (st *Store) ForceRelease(ctx context.Context, name string) error {
	_, err := st.Forget(ctx, name)
	return err
}

// CurrentOwner returns the lock's owner.
func (st *Store) CurrentOwner(ctx context.Context, name string) (string, bool, error) {
	v, ok, err := st.Get(ctx, name)
	if err != nil || !ok {
		return "", false, err
	}
	return unPHPString(v), true, nil
}

// Refresh is DynamoDbStore::refreshIfOwned: a new expiry (ttl, or a day)
// when owner holds the lock and it has not expired.
func (st *Store) Refresh(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		ttl = defaultLockTTL
	}
	_, err := st.c.UpdateItem(ctx, &ddb.UpdateItemInput{
		TableName:                aws.String(st.table),
		Key:                      st.itemKey(name),
		ConditionExpression:      aws.String("attribute_exists(#key) AND #value = :owner AND #expires_at > :now"),
		UpdateExpression:         aws.String("SET #expires_at = :expires_at"),
		ExpressionAttributeNames: map[string]string{"#key": st.key, "#value": st.value, "#expires_at": st.expires},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":owner":      encode(phpString(owner)),
			":now":        n(strconv.FormatInt(st.unix(), 10)),
			":expires_at": n(st.expiry(ttl)),
		},
	})
	if conditionFailed(err) {
		return false, nil
	}
	return err == nil, err
}
