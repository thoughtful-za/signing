package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// IdempotencyRecord remembers one Idempotency-Key used to create a package, so
// that repeating the same request returns the package made the first time.
type IdempotencyRecord struct {
	BusinessID  string    `json:"businessId"`
	Caller      string    `json:"caller"`
	Key         string    `json:"key"`
	RequestHash string    `json:"requestHash"`
	PackageID   string    `json:"packageId"`
	Done        bool      `json:"done"`
	CreatedAt   time.Time `json:"createdAt"`
}

// IdempotencyStore is implemented by stores that can remember Idempotency-Key
// values. Records are kept; nothing here deletes them.
type IdempotencyStore interface {
	GetIdempotency(ctx context.Context, businessID, caller, key string) (IdempotencyRecord, error)
	// PutIdempotencyIfAbsent stores rec only if no record exists for the same
	// business, caller and key. It returns false, nil when one already exists.
	PutIdempotencyIfAbsent(ctx context.Context, rec IdempotencyRecord) (bool, error)
	// ReplaceIdempotency writes next only if the stored record still equals prev.
	ReplaceIdempotency(ctx context.Context, prev, next IdempotencyRecord) (bool, error)
}

func idemKey(businessID, caller, key string) string {
	return businessID + "\x00" + caller + "\x00" + key
}

func (m *Memory) GetIdempotency(_ context.Context, businessID, caller, key string) (IdempotencyRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.idempotency[idemKey(businessID, caller, key)]
	if !ok {
		return IdempotencyRecord{}, ErrNotFound
	}
	return rec, nil
}

func (m *Memory) PutIdempotencyIfAbsent(_ context.Context, rec IdempotencyRecord) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.idempotency == nil {
		m.idempotency = map[string]IdempotencyRecord{}
	}
	k := idemKey(rec.BusinessID, rec.Caller, rec.Key)
	if _, ok := m.idempotency[k]; ok {
		return false, nil
	}
	m.idempotency[k] = rec
	return true, nil
}

func (m *Memory) ReplaceIdempotency(_ context.Context, prev, next IdempotencyRecord) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := idemKey(prev.BusinessID, prev.Caller, prev.Key)
	cur, ok := m.idempotency[k]
	if !ok || cur != prev {
		return false, nil
	}
	m.idempotency[k] = next
	return true, nil
}

func idemPK(businessID, caller, key string) string {
	sum := sha256.Sum256([]byte(key))
	return "IDEM#" + businessID + "#" + caller + "#" + hex.EncodeToString(sum[:])
}

func (d *Dynamo) GetIdempotency(ctx context.Context, businessID, caller, key string) (IdempotencyRecord, error) {
	it, err := d.getItem(ctx, idemPK(businessID, caller, key), "META")
	if err != nil {
		return IdempotencyRecord{}, err
	}
	var rec IdempotencyRecord
	if err := json.Unmarshal([]byte(it.Data), &rec); err != nil {
		return IdempotencyRecord{}, err
	}
	return rec, nil
}

func (d *Dynamo) PutIdempotencyIfAbsent(ctx context.Context, rec IdempotencyRecord) (bool, error) {
	data, err := json.Marshal(rec)
	if err != nil {
		return false, err
	}
	av, err := attributevalue.MarshalMap(item{PK: idemPK(rec.BusinessID, rec.Caller, rec.Key), SK: "META", Data: string(data), Type: "idempotency"})
	if err != nil {
		return false, err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(d.table),
		Item:                av,
		ConditionExpression: aws.String("attribute_not_exists(PK)"),
	})
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (d *Dynamo) ReplaceIdempotency(ctx context.Context, prev, next IdempotencyRecord) (bool, error) {
	it, err := d.getItemFresh(ctx, idemPK(prev.BusinessID, prev.Caller, prev.Key), "META")
	if err != nil {
		return false, err
	}
	var cur IdempotencyRecord
	if err := json.Unmarshal([]byte(it.Data), &cur); err != nil {
		return false, err
	}
	if cur != prev {
		return false, nil
	}
	data, err := json.Marshal(next)
	if err != nil {
		return false, err
	}
	av, err := attributevalue.MarshalMap(item{PK: idemPK(next.BusinessID, next.Caller, next.Key), SK: "META", Data: string(data), Type: "idempotency"})
	if err != nil {
		return false, err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:                 aws.String(d.table),
		Item:                      av,
		ConditionExpression:       aws.String("attribute_exists(PK) AND #d = :data"),
		ExpressionAttributeNames:  map[string]string{"#d": "Data"},
		ExpressionAttributeValues: map[string]types.AttributeValue{":data": &types.AttributeValueMemberS{Value: it.Data}},
	})
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
