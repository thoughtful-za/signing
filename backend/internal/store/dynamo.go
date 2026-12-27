package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type dynamoAPI interface {
	PutItem(ctx context.Context, params *dynamodb.PutItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	GetItem(ctx context.Context, params *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	DeleteItem(ctx context.Context, params *dynamodb.DeleteItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)
	Query(ctx context.Context, params *dynamodb.QueryInput, optFns ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
	Scan(ctx context.Context, params *dynamodb.ScanInput, optFns ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error)
}

// Dynamo is the single-table DynamoDB implementation of Store.
type Dynamo struct {
	client dynamoAPI
	table  string
	blobs  *Memory // document bytes live in S3; this fallback is unused in AWS mode
	s3get  func(ctx context.Context, key string) (Blob, error)
	s3put  func(ctx context.Context, b Blob) error
	s3del  func(ctx context.Context, key string) error
}

type item struct {
	PK     string `dynamodbav:"PK"`
	SK     string `dynamodbav:"SK"`
	GSI1PK string `dynamodbav:"GSI1PK,omitempty"`
	GSI1SK string `dynamodbav:"GSI1SK,omitempty"`
	GSI2PK string `dynamodbav:"GSI2PK,omitempty"`
	GSI2SK string `dynamodbav:"GSI2SK,omitempty"`
	GSI3PK string `dynamodbav:"GSI3PK,omitempty"`
	GSI3SK string `dynamodbav:"GSI3SK,omitempty"`
	TTL    int64  `dynamodbav:"TTL,omitempty"`
	Data   string `dynamodbav:"Data"`
	Type   string `dynamodbav:"Type"`
}

func NewDynamo(client *dynamodb.Client, table string) *Dynamo {
	return NewDynamoWithClient(client, table)
}

func NewDynamoWithClient(client dynamoAPI, table string) *Dynamo {
	return &Dynamo{client: faultMarkingClient{client}, table: table, blobs: NewMemory()}
}

// UnwrapClient returns the client underneath the storage-fault marking, so
// tests can reach a FakeDynamoClient.
func (d *Dynamo) UnwrapClient() dynamoAPI {
	if f, ok := d.client.(faultMarkingClient); ok {
		return f.dynamoAPI
	}
	return d.client
}

// faultMarkingClient marks every DynamoDB failure as a storage failure
// (UnavailableError), so a handler that turns an error into a 4xx can still
// tell a throttled or failed call apart from a missing record and answer 503.
// Conditional check failures pass through unchanged: they mean "changed".
type faultMarkingClient struct{ dynamoAPI }

func markFault(err error) error {
	if err == nil {
		return nil
	}
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		return err
	}
	return StorageFault(err)
}

func (c faultMarkingClient) PutItem(ctx context.Context, in *dynamodb.PutItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	cacheClear(ctx)
	out, err := c.dynamoAPI.PutItem(ctx, in, optFns...)
	return out, markFault(err)
}

func (c faultMarkingClient) GetItem(ctx context.Context, in *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	out, err := c.dynamoAPI.GetItem(ctx, in, optFns...)
	return out, markFault(err)
}

func (c faultMarkingClient) DeleteItem(ctx context.Context, in *dynamodb.DeleteItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error) {
	cacheClear(ctx)
	out, err := c.dynamoAPI.DeleteItem(ctx, in, optFns...)
	return out, markFault(err)
}

func (c faultMarkingClient) Query(ctx context.Context, in *dynamodb.QueryInput, optFns ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	out, err := c.dynamoAPI.Query(ctx, in, optFns...)
	return out, markFault(err)
}

func (c faultMarkingClient) Scan(ctx context.Context, in *dynamodb.ScanInput, optFns ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
	out, err := c.dynamoAPI.Scan(ctx, in, optFns...)
	return out, markFault(err)
}

// UpdateItem is forwarded so atomic counters (IncrWindowCounter) use the
// single UpdateItem write in production instead of falling back to IncrRate.
// If the wrapped client cannot update, the caller falls back as before.
func (c faultMarkingClient) UpdateItem(ctx context.Context, in *dynamodb.UpdateItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	upd, ok := c.dynamoAPI.(dynamoUpdater)
	if !ok {
		return nil, errNoUpdateItem
	}
	cacheClear(ctx)
	out, err := upd.UpdateItem(ctx, in, optFns...)
	return out, markFault(err)
}

func (d *Dynamo) WithBlobs(put func(context.Context, Blob) error, get func(context.Context, string) (Blob, error), del func(context.Context, string) error) {
	d.s3put, d.s3get, d.s3del = put, get, del
}

func (d *Dynamo) put(ctx context.Context, it item) error {
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av})
	if err == nil {
		cp := it
		cacheStore(ctx, it.PK, it.SK, &cp)
	} else {
		cacheDrop(ctx, it.PK, it.SK)
	}
	return err
}

func (d *Dynamo) deleteKey(ctx context.Context, pk, sk string) error {
	_, err := d.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"PK": &types.AttributeValueMemberS{Value: pk},
			"SK": &types.AttributeValueMemberS{Value: sk},
		},
	})
	if err == nil {
		cacheStore(ctx, pk, sk, nil)
	} else {
		cacheDrop(ctx, pk, sk)
	}
	return err
}

func (d *Dynamo) getItem(ctx context.Context, pk, sk string) (item, error) {
	if it, found, ok := cacheLookup(ctx, pk, sk); ok {
		if !found {
			return item{}, ErrNotFound
		}
		return it, nil
	}
	it, err := d.getItemFresh(ctx, pk, sk)
	if err == nil {
		cacheStore(ctx, pk, sk, &it)
	} else if errors.Is(err, ErrNotFound) {
		cacheStore(ctx, pk, sk, nil)
	}
	return it, err
}

// getItemFresh reads straight from DynamoDB, bypassing the per-request cache.
// Compare-and-swap checks use it so they always compare against what is stored.
func (d *Dynamo) getItemFresh(ctx context.Context, pk, sk string) (item, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"PK": &types.AttributeValueMemberS{Value: pk},
			"SK": &types.AttributeValueMemberS{Value: sk},
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return item{}, err
	}
	if out.Item == nil {
		return item{}, ErrNotFound
	}
	var it item
	if err := attributevalue.UnmarshalMap(out.Item, &it); err != nil {
		return item{}, err
	}
	return it, nil
}

func (d *Dynamo) get(ctx context.Context, pk, sk string, dest any) error {
	it, err := d.getItem(ctx, pk, sk)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(it.Data), dest)
}

func (d *Dynamo) queryPK(ctx context.Context, pk string) ([]item, error) {
	var items []item
	var start map[string]types.AttributeValue
	for {
		out, err := d.client.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(d.table),
			KeyConditionExpression: aws.String("PK = :pk"),
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pk": &types.AttributeValueMemberS{Value: pk},
			},
			ConsistentRead:    aws.Bool(true),
			ExclusiveStartKey: start,
		})
		if err != nil {
			return nil, err
		}
		var page []item
		if err := attributevalue.UnmarshalListOfMaps(out.Items, &page); err != nil {
			return nil, err
		}
		items = append(items, page...)
		if len(out.LastEvaluatedKey) == 0 {
			return items, nil
		}
		start = out.LastEvaluatedKey
	}
}

func (d *Dynamo) queryPKPrefix(ctx context.Context, pk, skPrefix string) ([]item, error) {
	var items []item
	var start map[string]types.AttributeValue
	for {
		out, err := d.client.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(d.table),
			KeyConditionExpression: aws.String("PK = :pk AND begins_with(SK, :sk)"),
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pk": &types.AttributeValueMemberS{Value: pk},
				":sk": &types.AttributeValueMemberS{Value: skPrefix},
			},
			ConsistentRead:    aws.Bool(true),
			ExclusiveStartKey: start,
		})
		if err != nil {
			return nil, err
		}
		var page []item
		if err := attributevalue.UnmarshalListOfMaps(out.Items, &page); err != nil {
			return nil, err
		}
		items = append(items, page...)
		if len(out.LastEvaluatedKey) == 0 {
			return items, nil
		}
		start = out.LastEvaluatedKey
	}
}

func (d *Dynamo) queryGSI(ctx context.Context, index, pkName, pk string) ([]item, error) {
	out, err := d.client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(d.table),
		IndexName:              aws.String(index),
		KeyConditionExpression: aws.String(pkName + " = :pk"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk": &types.AttributeValueMemberS{Value: pk},
		},
	})
	if err != nil {
		return nil, err
	}
	var items []item
	if err := attributevalue.UnmarshalListOfMaps(out.Items, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func encode(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

func ttlUnix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func (d *Dynamo) PutUser(ctx context.Context, u User) error {
	if prev, err := d.GetUser(ctx, u.ID); err == nil && prev.Email != "" && prev.Email != u.Email {
		_ = d.deleteKey(ctx, "EMAIL#"+prev.Email, "USER#"+u.ID)
	}
	data, err := encodeUser(u)
	if err != nil {
		return err
	}
	if err := d.put(ctx, item{PK: "USER#" + u.ID, SK: "PROFILE", GSI1PK: "EMAIL#" + u.Email, GSI1SK: "USER#" + u.ID, Data: data, Type: "user"}); err != nil {
		return err
	}
	return d.put(ctx, item{PK: "EMAIL#" + u.Email, SK: "USER#" + u.ID, Data: data, Type: "user-email"})
}

func (d *Dynamo) GetUser(ctx context.Context, id string) (User, error) {
	it, err := d.getItem(ctx, "USER#"+id, "PROFILE")
	if err != nil {
		return User{}, err
	}
	return decodeUser(it.Data)
}

func (d *Dynamo) GetUserByEmail(ctx context.Context, email string) (User, error) {
	// Query the base-table EMAIL# partition with ConsistentRead first so new or
	// updated users are visible immediately, then load the authoritative USER#
	// profile item. Fall back to GSI1 if only the profile item exists.
	items, err := d.queryPK(ctx, "EMAIL#"+email)
	if err != nil {
		return User{}, err
	}
	if len(items) == 0 {
		items, err = d.queryGSI(ctx, "GSI1", "GSI1PK", "EMAIL#"+email)
		if err != nil {
			return User{}, err
		}
	}
	if len(items) == 0 {
		return User{}, ErrNotFound
	}
	u, err := decodeUser(items[0].Data)
	if err != nil {
		return User{}, err
	}
	if u.ID != "" {
		fresh, err := d.GetUser(ctx, u.ID)
		if err == nil {
			if fresh.Email == email {
				return fresh, nil
			}
			return User{}, ErrNotFound
		}
		if !errors.Is(err, ErrNotFound) {
			// Do not fall back to the lookup copy when the profile could not be read.
			return User{}, err
		}
	}
	return u, nil
}

func (d *Dynamo) PutSession(ctx context.Context, s Session) error {
	data, err := encodeSession(s)
	if err != nil {
		return err
	}
	it := item{PK: "SESSION#" + s.ID, SK: "META", GSI1PK: "USERSESS#" + s.UserID, GSI1SK: "SESSION#" + s.ID, GSI2PK: "FAMILY#" + s.FamilyID, GSI2SK: "SESSION#" + s.ID, Data: data, Type: "session"}
	if err := d.put(ctx, it); err != nil {
		return err
	}
	if s.AccessHash != "" {
		if err := d.put(ctx, item{PK: "ACCESS#" + s.AccessHash, SK: "META", Data: data, Type: "session-access"}); err != nil {
			return err
		}
	}
	if s.RefreshHash != "" {
		if err := d.put(ctx, item{PK: "REFRESH#" + s.RefreshHash, SK: "META", Data: data, Type: "session-refresh"}); err != nil {
			return err
		}
	}
	if s.PrevRefreshHash != "" {
		if err := d.put(ctx, item{PK: "PREVREFRESH#" + s.PrevRefreshHash, SK: "META", Data: data, Type: "session-prev"}); err != nil {
			return err
		}
	}
	return nil
}

func (d *Dynamo) CompareAndSwapSession(ctx context.Context, prev, next Session) (bool, error) {
	if prev.ID == "" || next.ID != prev.ID {
		return false, fmt.Errorf("session compare-and-swap needs the same session id")
	}
	if prev.Revoked && !next.Revoked {
		return false, nil
	}
	cur, err := d.getItemFresh(ctx, "SESSION#"+prev.ID, "META")
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	want, err := encodeSession(prev)
	if err != nil {
		return false, err
	}
	if cur.Data != want {
		return false, nil
	}
	data, err := encodeSession(next)
	if err != nil {
		return false, err
	}
	it := item{PK: "SESSION#" + next.ID, SK: "META", GSI1PK: "USERSESS#" + next.UserID, GSI1SK: "SESSION#" + next.ID, GSI2PK: "FAMILY#" + next.FamilyID, GSI2SK: "SESSION#" + next.ID, Data: data, Type: "session"}
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return false, err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:                 aws.String(d.table),
		Item:                      av,
		ConditionExpression:       aws.String("attribute_exists(PK) AND #d = :data"),
		ExpressionAttributeNames:  map[string]string{"#d": "Data"},
		ExpressionAttributeValues: map[string]types.AttributeValue{":data": &types.AttributeValueMemberS{Value: cur.Data}},
	})
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if next.AccessHash != "" {
		if err := d.put(ctx, item{PK: "ACCESS#" + next.AccessHash, SK: "META", Data: data, Type: "session-access"}); err != nil {
			return false, err
		}
	}
	if next.RefreshHash != "" {
		if err := d.put(ctx, item{PK: "REFRESH#" + next.RefreshHash, SK: "META", Data: data, Type: "session-refresh"}); err != nil {
			return false, err
		}
	}
	if next.PrevRefreshHash != "" {
		if err := d.put(ctx, item{PK: "PREVREFRESH#" + next.PrevRefreshHash, SK: "META", Data: data, Type: "session-prev"}); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (d *Dynamo) GetSession(ctx context.Context, id string) (Session, error) {
	it, err := d.getItem(ctx, "SESSION#"+id, "META")
	if err != nil {
		return Session{}, err
	}
	return decodeSession(it.Data)
}

func (d *Dynamo) GetSessionByAccessHash(ctx context.Context, hash string) (Session, error) {
	it, err := d.getItem(ctx, "ACCESS#"+hash, "META")
	if err != nil {
		return Session{}, err
	}
	lookup, err := decodeSession(it.Data)
	if err != nil {
		return Session{}, err
	}
	if lookup.ID != "" {
		sess, err := d.GetSession(ctx, lookup.ID)
		if err != nil {
			return Session{}, err
		}
		if sess.AccessHash != "" && sess.AccessHash != hash {
			return Session{}, ErrNotFound
		}
		return sess, nil
	}
	return lookup, nil
}

func (d *Dynamo) GetSessionByRefreshHash(ctx context.Context, hash string) (Session, error) {
	it, err := d.getItem(ctx, "REFRESH#"+hash, "META")
	if err != nil {
		return Session{}, err
	}
	lookup, err := decodeSession(it.Data)
	if err != nil {
		return Session{}, err
	}
	if lookup.ID != "" {
		sess, err := d.GetSession(ctx, lookup.ID)
		if err != nil {
			return Session{}, err
		}
		if sess.RefreshHash != "" && sess.RefreshHash != hash {
			return Session{}, ErrNotFound
		}
		return sess, nil
	}
	return lookup, nil
}

func (d *Dynamo) GetSessionByPrevRefreshHash(ctx context.Context, hash string) (Session, error) {
	it, err := d.getItem(ctx, "PREVREFRESH#"+hash, "META")
	if err != nil {
		return Session{}, err
	}
	lookup, err := decodeSession(it.Data)
	if err != nil {
		return Session{}, err
	}
	if lookup.ID != "" {
		sess, err := d.GetSession(ctx, lookup.ID)
		if err != nil {
			return Session{}, err
		}
		return sess, nil
	}
	return lookup, nil
}

func (d *Dynamo) ListSessionsByUser(ctx context.Context, userID string) ([]Session, error) {
	items, err := d.queryGSI(ctx, "GSI1", "GSI1PK", "USERSESS#"+userID)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, it := range items {
		s, err := decodeSession(it.Data)
		if err != nil {
			return nil, err
		}
		if s.ID != "" {
			fresh, err := d.GetSession(ctx, s.ID)
			if err == nil {
				s = fresh
			} else if !errors.Is(err, ErrNotFound) {
				// The index copy can be out of date (for example still show a
				// signed-out session as active), so a failed read is an error.
				return nil, err
			}
		}
		if !s.Revoked {
			out = append(out, s)
		}
	}
	return out, nil
}

func (d *Dynamo) RevokeSessionFamily(ctx context.Context, familyID string) error {
	items, err := d.queryGSI(ctx, "GSI2", "GSI2PK", "FAMILY#"+familyID)
	if err != nil {
		return err
	}
	for _, it := range items {
		s, err := decodeSession(it.Data)
		if err != nil {
			return err
		}
		if s.ID != "" {
			fresh, err := d.GetSession(ctx, s.ID)
			if err == nil {
				s = fresh
			} else if !errors.Is(err, ErrNotFound) {
				// The index copy can be out of date (for example still show a
				// signed-out session as active), so a failed read is an error.
				return err
			}
		}
		s.Revoked = true
		if err := d.PutSession(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

func (d *Dynamo) PutOTP(ctx context.Context, o OTP) error {
	data, err := encode(o)
	if err != nil {
		return err
	}
	it := item{PK: "OTP#" + o.Purpose + "#" + o.Target, SK: "META", TTL: ttlUnix(o.ExpiresAt), Data: data, Type: "otp"}
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return err
	}
	if o.Rev != 0 {
		av["Rev"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(o.Rev, 10)}
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av})
	return err
}

func (d *Dynamo) GetOTP(ctx context.Context, purpose, target string) (OTP, error) {
	var o OTP
	err := d.get(ctx, "OTP#"+purpose+"#"+target, "META", &o)
	return o, err
}

func (d *Dynamo) CompareAndSwapOTP(ctx context.Context, next OTP, expectRev int64, exists bool) (bool, error) {
	data, err := encode(next)
	if err != nil {
		return false, err
	}
	it := item{PK: "OTP#" + next.Purpose + "#" + next.Target, SK: "META", TTL: ttlUnix(next.ExpiresAt), Data: data, Type: "otp"}
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return false, err
	}
	av["Rev"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(next.Rev, 10)}
	in := &dynamodb.PutItemInput{
		TableName: aws.String(d.table),
		Item:      av,
	}
	switch {
	case !exists:
		in.ConditionExpression = aws.String("attribute_not_exists(PK)")
	case expectRev == 0:
		// Records written before revisions existed have no Rev attribute.
		in.ConditionExpression = aws.String("attribute_exists(PK) AND attribute_not_exists(Rev)")
	default:
		in.ConditionExpression = aws.String("Rev = :rev")
		in.ExpressionAttributeValues = map[string]types.AttributeValue{":rev": &types.AttributeValueMemberN{Value: strconv.FormatInt(expectRev, 10)}}
	}
	_, err = d.client.PutItem(ctx, in)
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (d *Dynamo) PutMagic(ctx context.Context, m MagicLink) error {
	if m.TokenHash == "" {
		return fmt.Errorf("magic link token hash is required")
	}
	data, err := encodeMagicLink(m)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "MAGIC#" + m.TokenHash, SK: "META", TTL: ttlUnix(m.ExpiresAt), Data: data, Type: "magic"})
}

func (d *Dynamo) GetMagic(ctx context.Context, tokenHash string) (MagicLink, error) {
	it, err := d.getItem(ctx, "MAGIC#"+tokenHash, "META")
	if err != nil {
		return MagicLink{}, err
	}
	m, err := decodeMagicLink(it.Data)
	if err != nil {
		return MagicLink{}, err
	}
	if m.TokenHash == "" {
		m.TokenHash = tokenHash
	}
	return m, nil
}

func (d *Dynamo) IncrRate(ctx context.Context, key string, window time.Duration, limit int) (int, error) {
	pk := "RL#" + key
	now := time.Now().UTC()
	var b RateBucket
	err := d.get(ctx, pk, "META", &b)
	if err != nil && err != ErrNotFound {
		return 0, err
	}
	if err == ErrNotFound || now.After(b.ExpiresAt) {
		b = RateBucket{Key: key, Count: 0, ExpiresAt: now.Add(window)}
	}
	b.Count++
	data, err := encode(b)
	if err != nil {
		return 0, err
	}
	if err := d.put(ctx, item{PK: pk, SK: "META", TTL: ttlUnix(b.ExpiresAt), Data: data, Type: "rate"}); err != nil {
		return 0, err
	}
	if b.Count > limit {
		return b.Count, ErrConflict
	}
	return b.Count, nil
}

func (d *Dynamo) PeekRate(ctx context.Context, key string) (int, error) {
	var b RateBucket
	err := d.get(ctx, "RL#"+key, "META", &b)
	if err == ErrNotFound {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if time.Now().UTC().After(b.ExpiresAt) {
		return 0, nil
	}
	return b.Count, nil
}

func (d *Dynamo) RateWindowEnd(ctx context.Context, key string) (time.Time, error) {
	var b RateBucket
	err := d.get(ctx, "RL#"+key, "META", &b)
	if err == ErrNotFound {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	if time.Now().UTC().After(b.ExpiresAt) {
		return time.Time{}, nil
	}
	return b.ExpiresAt, nil
}

// IncrWindowCounter atomically increments a fixed-window counter in a single
// UpdateItem write (0 RCUs, 1 WCU), used for high-frequency API rate limits.
var errNoUpdateItem = errors.New("dynamo client does not support UpdateItem")

type dynamoUpdater interface {
	UpdateItem(ctx context.Context, params *dynamodb.UpdateItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
}

func (d *Dynamo) IncrWindowCounter(ctx context.Context, key string, expiresAt time.Time, limit int) (int, error) {
	upd, ok := d.client.(dynamoUpdater)
	if !ok {
		return d.IncrRate(ctx, key, time.Until(expiresAt), limit)
	}
	out, err := upd.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"PK": &types.AttributeValueMemberS{Value: "RL#" + key},
			"SK": &types.AttributeValueMemberS{Value: "META"},
		},
		UpdateExpression: aws.String("SET #ttl = if_not_exists(#ttl, :ttl), #tp = if_not_exists(#tp, :tp) ADD #cnt :one"),
		ExpressionAttributeNames: map[string]string{
			"#ttl": "TTL",
			"#tp":  "Type",
			"#cnt": "Count",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":ttl": &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", ttlUnix(expiresAt))},
			":tp":  &types.AttributeValueMemberS{Value: "rate"},
			":one": &types.AttributeValueMemberN{Value: "1"},
		},
		ReturnValues: types.ReturnValueUpdatedNew,
	})
	if errors.Is(err, errNoUpdateItem) {
		return d.IncrRate(ctx, key, time.Until(expiresAt), limit)
	}
	if err != nil {
		return 0, err
	}
	var got struct {
		Count int `dynamodbav:"Count"`
	}
	if err := attributevalue.UnmarshalMap(out.Attributes, &got); err != nil {
		return 0, err
	}
	if got.Count > limit {
		return got.Count, ErrConflict
	}
	return got.Count, nil
}

func (d *Dynamo) PutBusiness(ctx context.Context, b Business) error {
	data, err := encode(b)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + b.ID, SK: "META", Data: data, Type: "business"})
}

func (d *Dynamo) GetBusiness(ctx context.Context, id string) (Business, error) {
	var b Business
	err := d.get(ctx, "BIZ#"+id, "META", &b)
	return b, err
}

func (d *Dynamo) ListBusinessesForUser(ctx context.Context, userID string) ([]Business, error) {
	mems, err := d.ListMemberships(ctx, userID)
	if err != nil {
		return nil, err
	}
	var out []Business
	for _, m := range mems {
		if m.Status == MemberRemoved {
			continue
		}
		b, err := d.GetBusiness(ctx, m.BusinessID)
		if err == nil {
			out = append(out, b)
		}
	}
	return out, nil
}

func (d *Dynamo) PutMember(ctx context.Context, m Member) error {
	data, err := encode(m)
	if err != nil {
		return err
	}
	return d.put(ctx, item{
		PK: "BIZ#" + m.BusinessID, SK: "MEMBER#" + m.UserID,
		GSI1PK: "USER#" + m.UserID, GSI1SK: "BIZ#" + m.BusinessID,
		GSI2PK: "BIZ#" + m.BusinessID + "#TITLE#" + m.Title, GSI2SK: "MEMBER#" + m.UserID,
		Data: data, Type: "member",
	})
}

func (d *Dynamo) GetMember(ctx context.Context, businessID, userID string) (Member, error) {
	var m Member
	err := d.get(ctx, "BIZ#"+businessID, "MEMBER#"+userID, &m)
	return m, err
}

func (d *Dynamo) ListMembers(ctx context.Context, businessID string) ([]Member, error) {
	items, err := d.queryPKPrefix(ctx, "BIZ#"+businessID, "MEMBER#")
	if err != nil {
		return nil, err
	}
	var out []Member
	for _, it := range items {
		if it.Type != "member" {
			continue
		}
		var m Member
		if err := json.Unmarshal([]byte(it.Data), &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// ListMembersWithSpecimens reads the business partition once and picks out the
// member rows and the current Specimen rows.
func (d *Dynamo) ListMembersWithSpecimens(ctx context.Context, businessID string) ([]Member, map[string]Specimen, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, nil, err
	}
	var out []Member
	specs := map[string]Specimen{}
	for _, it := range items {
		switch it.Type {
		case "member":
			var m Member
			if err := json.Unmarshal([]byte(it.Data), &m); err != nil {
				return nil, nil, err
			}
			out = append(out, m)
		case "specimen":
			var sp Specimen
			if err := json.Unmarshal([]byte(it.Data), &sp); err != nil {
				return nil, nil, err
			}
			specs[sp.UserID] = sp
		}
	}
	return out, specs, nil
}

func (d *Dynamo) ListMemberships(ctx context.Context, userID string) ([]Member, error) {
	items, err := d.queryGSI(ctx, "GSI1", "GSI1PK", "USER#"+userID)
	if err != nil {
		return nil, err
	}
	var out []Member
	for _, it := range items {
		if it.Type != "member" {
			continue
		}
		var m Member
		if err := json.Unmarshal([]byte(it.Data), &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (d *Dynamo) PutInvite(ctx context.Context, inv Invite) error {
	data, err := encodeInvite(inv)
	if err != nil {
		return err
	}
	if err := d.put(ctx, item{PK: "BIZ#" + inv.BusinessID, SK: "INVITE#" + inv.ID, GSI3PK: "INVITEID#" + inv.ID, GSI3SK: "META", TTL: ttlUnix(inv.ExpiresAt), Data: data, Type: "invite"}); err != nil {
		return err
	}
	if inv.TokenHash != "" {
		return d.put(ctx, item{PK: "INVITETOK#" + inv.TokenHash, SK: "META", GSI1PK: "INVITETOK#" + inv.TokenHash, GSI1SK: "META", TTL: ttlUnix(inv.ExpiresAt), Data: data, Type: "invite-tok"})
	}
	return nil
}

func (d *Dynamo) GetInvite(ctx context.Context, id string) (Invite, error) {
	items, err := d.queryGSI(ctx, "GSI3", "GSI3PK", "INVITEID#"+id)
	if err != nil {
		return Invite{}, err
	}
	if len(items) == 0 {
		return Invite{}, ErrNotFound
	}
	inv, err := decodeInvite(items[0].Data)
	if err != nil {
		return Invite{}, err
	}
	if inv.BusinessID != "" && inv.ID != "" {
		if it, err := d.getItem(ctx, "BIZ#"+inv.BusinessID, "INVITE#"+inv.ID); err == nil {
			return decodeInvite(it.Data)
		}
	}
	return inv, nil
}

func (d *Dynamo) GetInviteByTokenHash(ctx context.Context, hash string) (Invite, error) {
	it, err := d.getItem(ctx, "INVITETOK#"+hash, "META")
	if err != nil {
		return Invite{}, err
	}
	inv, err := decodeInvite(it.Data)
	if err != nil {
		return Invite{}, err
	}
	if inv.BusinessID != "" && inv.ID != "" {
		if authIt, err := d.getItem(ctx, "BIZ#"+inv.BusinessID, "INVITE#"+inv.ID); err == nil {
			if fresh, err := decodeInvite(authIt.Data); err == nil {
				inv = fresh
			}
		}
	}
	if inv.TokenHash == "" {
		inv.TokenHash = hash
	}
	return inv, nil
}

func (d *Dynamo) ListInvites(ctx context.Context, businessID string) ([]Invite, error) {
	items, err := d.queryPKPrefix(ctx, "BIZ#"+businessID, "INVITE#")
	if err != nil {
		return nil, err
	}
	var out []Invite
	for _, it := range items {
		if it.Type != "invite" {
			continue
		}
		inv, err := decodeInvite(it.Data)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, nil
}

func (d *Dynamo) PutSpecimen(ctx context.Context, s Specimen) error {
	data, err := encode(s)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + s.BusinessID, SK: "SPECIMEN#" + s.UserID, Data: data, Type: "specimen"})
}

func (d *Dynamo) CompareAndSwapSpecimen(ctx context.Context, next Specimen, prev *Specimen) (bool, error) {
	data, err := encode(next)
	if err != nil {
		return false, err
	}
	av, err := attributevalue.MarshalMap(item{PK: "BIZ#" + next.BusinessID, SK: "SPECIMEN#" + next.UserID, Data: data, Type: "specimen"})
	if err != nil {
		return false, err
	}
	in := &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av}
	if prev == nil {
		in.ConditionExpression = aws.String("attribute_not_exists(PK)")
	} else {
		// Read the exact stored text and make sure it still decodes to prev, then
		// only write if the stored text has not changed since that read.
		cur, err := d.getItemFresh(ctx, "BIZ#"+next.BusinessID, "SPECIMEN#"+next.UserID)
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		var stored Specimen
		if err := json.Unmarshal([]byte(cur.Data), &stored); err != nil {
			return false, err
		}
		if stored != *prev {
			return false, nil
		}
		in.ConditionExpression = aws.String("attribute_exists(PK) AND #d = :prev")
		in.ExpressionAttributeNames = map[string]string{"#d": "Data"}
		in.ExpressionAttributeValues = map[string]types.AttributeValue{":prev": &types.AttributeValueMemberS{Value: cur.Data}}
	}
	_, err = d.client.PutItem(ctx, in)
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (d *Dynamo) GetSpecimen(ctx context.Context, businessID, userID string) (Specimen, error) {
	var s Specimen
	err := d.get(ctx, "BIZ#"+businessID, "SPECIMEN#"+userID, &s)
	return s, err
}

func (d *Dynamo) PutSpecimenVersion(ctx context.Context, v SpecimenVersion) error {
	data, err := encode(v)
	if err != nil {
		return err
	}
	sk := fmt.Sprintf("SPECVER#%s#%06d#%d", v.UserID, v.Version, v.CreatedAt.UnixNano())
	return d.put(ctx, item{PK: "BIZ#" + v.BusinessID, SK: sk, Data: data, Type: "specimen-version"})
}

func (d *Dynamo) ListSpecimenVersions(ctx context.Context, businessID, userID string) ([]SpecimenVersion, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	prefix := "SPECVER#" + userID + "#"
	var out []SpecimenVersion
	for _, it := range items {
		if it.Type != "specimen-version" {
			continue
		}
		if len(it.SK) < len(prefix) || it.SK[:len(prefix)] != prefix {
			continue
		}
		var v SpecimenVersion
		if err := json.Unmarshal([]byte(it.Data), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (d *Dynamo) PutTemplate(ctx context.Context, t Template) error {
	data, err := encode(t)
	if err != nil {
		return err
	}
	data, err = d.packLargeData(ctx, t.BusinessID, t.ID, data)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + t.BusinessID, SK: "TEMPLATE#" + t.ID, Data: data, Type: "template"})
}

func (d *Dynamo) GetTemplate(ctx context.Context, businessID, id string) (Template, error) {
	var t Template
	it, err := d.getItem(ctx, "BIZ#"+businessID, "TEMPLATE#"+id)
	if err != nil {
		return t, err
	}
	data, err := d.unpackLargeData(ctx, it.Data)
	if err != nil {
		return t, err
	}
	err = json.Unmarshal([]byte(data), &t)
	return t, err
}

func (d *Dynamo) ListTemplates(ctx context.Context, businessID string) ([]Template, error) {
	items, err := d.queryPKPrefix(ctx, "BIZ#"+businessID, "TEMPLATE#")
	if err != nil {
		return nil, err
	}
	var out []Template
	for _, it := range items {
		if it.Type != "template" {
			continue
		}
		data, err := d.unpackLargeData(ctx, it.Data)
		if err != nil {
			return nil, err
		}
		var t Template
		if err := json.Unmarshal([]byte(data), &t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (d *Dynamo) PutPackage(ctx context.Context, p Package) error {
	data, err := encodePackage(p)
	if err != nil {
		return err
	}
	it := item{
		PK: "BIZ#" + p.BusinessID, SK: "PKG#" + p.ID,
		GSI2PK: "BIZ#" + p.BusinessID + "#STATUS#" + p.Status, GSI2SK: "UPDATED#" + p.UpdatedAt.UTC().Format(time.RFC3339Nano),
		Data: data, Type: "package",
	}
	if err := d.put(ctx, it); err != nil {
		return err
	}
	for _, c := range p.AllShortCodes() {
		if err := d.put(ctx, item{PK: "CODE#" + c, SK: "META", GSI3PK: "CODE#" + c, GSI3SK: "META", Data: data, Type: "package-code"}); err != nil {
			return err
		}
	}
	return d.indexSignerPackage(ctx, p)
}

func (d *Dynamo) GetPackage(ctx context.Context, businessID, id string) (Package, error) {
	it, err := d.getItem(ctx, "BIZ#"+businessID, "PKG#"+id)
	if err != nil {
		return Package{}, err
	}
	return decodePackage(it.Data)
}

func (d *Dynamo) GetPackageByCode(ctx context.Context, code string) (Package, error) {
	it, err := d.getItem(ctx, "CODE#"+code, "META")
	if err != nil {
		return Package{}, err
	}
	p, err := decodePackage(it.Data)
	if err != nil {
		return Package{}, err
	}
	if p.BusinessID != "" && p.ID != "" {
		fresh, err := d.GetPackage(ctx, p.BusinessID, p.ID)
		if err == nil {
			return fresh, nil
		}
		if !errors.Is(err, ErrNotFound) {
			// Do not fall back to the possibly stale link copy when the package
			// could not be read.
			return Package{}, err
		}
	}
	return p, nil
}

func (d *Dynamo) ListPackages(ctx context.Context, businessID string) ([]Package, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	var out []Package
	for _, it := range items {
		if it.Type != "package" {
			continue
		}
		p, err := decodePackage(it.Data)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (d *Dynamo) AppendAudit(ctx context.Context, e AuditEvent) error {
	data, err := encode(e)
	if err != nil {
		return err
	}
	av, err := attributevalue.MarshalMap(item{
		PK: "PKG#" + e.PackageID, SK: "EVT#" + e.CreatedAt.UTC().Format(time.RFC3339Nano) + "#" + e.ID,
		Data: data, Type: "audit",
	})
	if err != nil {
		return err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(d.table),
		Item:                av,
		ConditionExpression: aws.String("attribute_not_exists(PK) AND attribute_not_exists(SK)"),
	})
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		return ErrAuditImmutable
	}
	if err != nil {
		// A throttled or failed write is a storage error, not a duplicate event.
		return err
	}
	return nil
}

func (d *Dynamo) ListAudit(ctx context.Context, packageID string) ([]AuditEvent, error) {
	items, err := d.queryPK(ctx, "PKG#"+packageID)
	if err != nil {
		return nil, err
	}
	var out []AuditEvent
	for _, it := range items {
		if it.Type != "audit" {
			continue
		}
		var e AuditEvent
		if err := json.Unmarshal([]byte(it.Data), &e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// LastAudit reads only the newest audit event (one item), instead of the
// whole history, so each appended event costs one small read.
func (d *Dynamo) LastAudit(ctx context.Context, packageID string) (AuditEvent, error) {
	out, err := d.client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(d.table),
		KeyConditionExpression: aws.String("PK = :pk"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk": &types.AttributeValueMemberS{Value: "PKG#" + packageID},
		},
		ConsistentRead:   aws.Bool(true),
		ScanIndexForward: aws.Bool(false),
		Limit:            aws.Int32(1),
	})
	if err != nil {
		return AuditEvent{}, err
	}
	if len(out.Items) == 0 {
		return AuditEvent{}, ErrNotFound
	}
	var it item
	if err := attributevalue.UnmarshalMap(out.Items[0], &it); err != nil {
		return AuditEvent{}, err
	}
	var e AuditEvent
	if err := json.Unmarshal([]byte(it.Data), &e); err != nil {
		return AuditEvent{}, err
	}
	return e, nil
}

func (d *Dynamo) PutAPIKey(ctx context.Context, k APIKey) error {
	data, err := encodeAPIKey(k)
	if err != nil {
		return err
	}
	if err := d.put(ctx, item{PK: "BIZ#" + k.BusinessID, SK: "APIKEY#" + k.ID, Data: data, Type: "apikey"}); err != nil {
		return err
	}
	if k.Hash != "" {
		return d.put(ctx, item{PK: "APIHASH#" + k.Hash, SK: "META", GSI1PK: "APIHASH#" + k.Hash, GSI1SK: "META", Data: data, Type: "apikey-hash"})
	}
	return nil
}

func (d *Dynamo) GetAPIKeyByHash(ctx context.Context, hash string) (APIKey, error) {
	it, err := d.getItem(ctx, "APIHASH#"+hash, "META")
	if err != nil {
		return APIKey{}, err
	}
	k, err := decodeAPIKey(it.Data)
	if err != nil {
		return APIKey{}, err
	}
	if k.BusinessID != "" && k.ID != "" {
		if authIt, err := d.getItem(ctx, "BIZ#"+k.BusinessID, "APIKEY#"+k.ID); err == nil {
			if fresh, err := decodeAPIKey(authIt.Data); err == nil {
				if fresh.Deleted {
					return APIKey{}, ErrNotFound
				}
				return fresh, nil
			}
		} else if err != ErrNotFound {
			// Do not fall back to the lookup copy when the business copy could
			// not be read: it may be a deleted or deactivated key.
			return APIKey{}, err
		}
	}
	if k.Deleted {
		return APIKey{}, ErrNotFound
	}
	return k, nil
}

func (d *Dynamo) ListAPIKeys(ctx context.Context, businessID string) ([]APIKey, error) {
	items, err := d.queryPKPrefix(ctx, "BIZ#"+businessID, "APIKEY#")
	if err != nil {
		return nil, err
	}
	var out []APIKey
	for _, it := range items {
		if it.Type != "apikey" {
			continue
		}
		k, err := decodeAPIKey(it.Data)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, nil
}

func (d *Dynamo) PutWebhook(ctx context.Context, w Webhook) error {
	data, err := encodeWebhook(w)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + w.BusinessID, SK: "WEBHOOK#" + w.ID, Data: data, Type: "webhook"})
}

func (d *Dynamo) ListWebhooks(ctx context.Context, businessID string) ([]Webhook, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	var out []Webhook
	for _, it := range items {
		if it.Type != "webhook" {
			continue
		}
		w, err := decodeWebhook(it.Data)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

func (d *Dynamo) GetWebhook(ctx context.Context, businessID, id string) (Webhook, error) {
	it, err := d.getItem(ctx, "BIZ#"+businessID, "WEBHOOK#"+id)
	if err != nil {
		return Webhook{}, err
	}
	return decodeWebhook(it.Data)
}

func (d *Dynamo) DeleteWebhook(ctx context.Context, businessID, id string) error {
	return d.deleteKey(ctx, "BIZ#"+businessID, "WEBHOOK#"+id)
}

func (d *Dynamo) PutTitleAlert(ctx context.Context, a TitleAlert) error {
	data, err := encode(a)
	if err != nil {
		return err
	}
	sk := "ALERT#" + a.CreatedAt.UTC().Format(time.RFC3339Nano) + "#" + a.TemplateID
	return d.put(ctx, item{PK: "BIZ#" + a.BusinessID, SK: sk, Data: data, Type: "alert"})
}

func (d *Dynamo) ListTitleAlerts(ctx context.Context, businessID string) ([]TitleAlert, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	var out []TitleAlert
	for _, it := range items {
		if it.Type != "alert" {
			continue
		}
		var a TitleAlert
		if err := json.Unmarshal([]byte(it.Data), &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (d *Dynamo) ClearTitleAlerts(ctx context.Context, businessID string) error {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.Type != "alert" {
			continue
		}
		if err := d.deleteKey(ctx, it.PK, it.SK); err != nil {
			return err
		}
	}
	return nil
}

func (d *Dynamo) PutBlob(ctx context.Context, b Blob) error {
	if d.s3put != nil {
		return d.s3put(ctx, b)
	}
	return d.blobs.PutBlob(ctx, b)
}

// blobNotFoundCodes are the S3 error codes for a missing object or bucket key.
var blobNotFoundCodes = map[string]bool{"NoSuchKey": true, "NotFound": true}

func (d *Dynamo) GetBlob(ctx context.Context, key string) (Blob, error) {
	if d.s3get != nil {
		b, err := d.s3get(ctx, key)
		// Report a missing file as ErrNotFound, like the memory store, so callers
		// can tell it apart from S3 being unavailable.
		var apiErr interface{ ErrorCode() string }
		if err != nil && errors.As(err, &apiErr) && blobNotFoundCodes[apiErr.ErrorCode()] {
			return Blob{}, ErrNotFound
		}
		return b, err
	}
	return d.blobs.GetBlob(ctx, key)
}

func (d *Dynamo) DeleteBlob(ctx context.Context, key string) error {
	if d.s3del != nil {
		return d.s3del(ctx, key)
	}
	return d.blobs.DeleteBlob(ctx, key)
}
