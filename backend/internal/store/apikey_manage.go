package store

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// ErrAPIKeyBusy is returned when an API key kept changing while a change was
// being saved. The caller can try again.
var ErrAPIKeyBusy = errors.New("api key changed at the same time")

// APIKeyChange decides the next state of a stored key. Returning write=false
// leaves the stored key untouched.
type APIKeyChange func(k APIKey) (next APIKey, write bool, err error)

// APIKeyManager is implemented by stores that can change one API key safely
// against concurrent changes (deactivate, reactivate, delete, account disable).
type APIKeyManager interface {
	// GetAPIKey returns the business copy of one key, including a deleted one.
	GetAPIKey(ctx context.Context, businessID, keyID string) (APIKey, error)
	// MutateAPIKey reads the key, applies change, and writes the result only if
	// the stored key did not change in between. It never creates a key and never
	// brings back a deleted key.
	MutateAPIKey(ctx context.Context, businessID, keyID string, change APIKeyChange) (APIKey, error)
	// ListAPIKeysStrict lists every stored key of a business, deleted ones
	// included, and reports read errors instead of hiding them.
	ListAPIKeysStrict(ctx context.Context, businessID string) ([]APIKey, error)
}

func (d *Dynamo) GetAPIKey(ctx context.Context, businessID, keyID string) (APIKey, error) {
	it, err := d.getItemFresh(ctx, "BIZ#"+businessID, "APIKEY#"+keyID)
	if err != nil {
		return APIKey{}, err
	}
	return decodeAPIKey(it.Data)
}

func (d *Dynamo) MutateAPIKey(ctx context.Context, businessID, keyID string, change APIKeyChange) (APIKey, error) {
	for attempt := 0; attempt < 6; attempt++ {
		it, err := d.getItemFresh(ctx, "BIZ#"+businessID, "APIKEY#"+keyID)
		if err != nil {
			return APIKey{}, err
		}
		cur, err := decodeAPIKey(it.Data)
		if err != nil {
			return APIKey{}, err
		}
		if cur.Deleted {
			return APIKey{}, ErrNotFound
		}
		next, write, err := change(cur)
		if err != nil || !write {
			return cur, err
		}
		// Identity and secret never change through a mutation.
		next.ID, next.BusinessID, next.Hash = cur.ID, cur.BusinessID, cur.Hash
		data, err := encodeAPIKey(next)
		if err != nil {
			return APIKey{}, err
		}
		av, err := attributevalue.MarshalMap(item{PK: "BIZ#" + businessID, SK: "APIKEY#" + keyID, Data: data, Type: "apikey"})
		if err != nil {
			return APIKey{}, err
		}
		_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName:                aws.String(d.table),
			Item:                     av,
			ConditionExpression:      aws.String("attribute_exists(PK) AND #d = :data"),
			ExpressionAttributeNames: map[string]string{"#d": "Data"},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":data": &types.AttributeValueMemberS{Value: it.Data},
			},
		})
		var ccf *types.ConditionalCheckFailedException
		if errors.As(err, &ccf) {
			continue
		}
		if err != nil {
			return APIKey{}, err
		}
		if next.Deleted && cur.Hash != "" {
			// The lookup copy is no longer needed. The business copy above is
			// the one authentication trusts, and it is already a tombstone.
			_ = d.deleteKey(ctx, "APIHASH#"+cur.Hash, "META")
		}
		return next, nil
	}
	return APIKey{}, ErrAPIKeyBusy
}

func (d *Dynamo) ListAPIKeysStrict(ctx context.Context, businessID string) ([]APIKey, error) {
	var out []APIKey
	var start map[string]types.AttributeValue
	for {
		res, err := d.client.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(d.table),
			KeyConditionExpression: aws.String("PK = :pk"),
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pk": &types.AttributeValueMemberS{Value: "BIZ#" + businessID},
			},
			ConsistentRead:    aws.Bool(true),
			ExclusiveStartKey: start,
		})
		if err != nil {
			return nil, err
		}
		var items []item
		if err := attributevalue.UnmarshalListOfMaps(res.Items, &items); err != nil {
			return nil, err
		}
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
		if len(res.LastEvaluatedKey) == 0 {
			return out, nil
		}
		start = res.LastEvaluatedKey
	}
}

func (m *Memory) GetAPIKey(_ context.Context, businessID, keyID string) (APIKey, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	k, ok := m.apiKeys[keyID]
	if !ok || k.BusinessID != businessID {
		return APIKey{}, ErrNotFound
	}
	return k, nil
}

func (m *Memory) MutateAPIKey(_ context.Context, businessID, keyID string, change APIKeyChange) (APIKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.apiKeys[keyID]
	if !ok || cur.BusinessID != businessID || cur.Deleted {
		return APIKey{}, ErrNotFound
	}
	next, write, err := change(cur)
	if err != nil || !write {
		return cur, err
	}
	next.ID, next.BusinessID, next.Hash = cur.ID, cur.BusinessID, cur.Hash
	m.apiKeys[keyID] = next
	if next.Deleted {
		delete(m.apiHash, cur.Hash)
	}
	return next, nil
}

func (m *Memory) ListAPIKeysStrict(ctx context.Context, businessID string) ([]APIKey, error) {
	return m.ListAPIKeys(ctx, businessID)
}
