package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// FakeDynamoClient simulates DynamoDB single-table operations in memory using
// real AttributeValue maps so store.Dynamo runs its full marshal/unmarshal,
// key layout, GSI query, ConsistentRead and ConditionExpression paths in tests.
type FakeDynamoClient struct {
	mu             sync.RWMutex
	items          map[string]map[string]types.AttributeValue
	GetCalls       int
	ConsistentGets int
}

func NewFakeDynamoClient() *FakeDynamoClient {
	return &FakeDynamoClient{
		items: map[string]map[string]types.AttributeValue{},
	}
}

// NewFakeDynamo returns a real *Dynamo backed by an in-memory FakeDynamoClient.
func NewFakeDynamo() *Dynamo {
	return NewDynamoWithClient(NewFakeDynamoClient(), "test-table")
}

func fakeKey(m map[string]types.AttributeValue) (string, error) {
	pk, ok1 := m["PK"].(*types.AttributeValueMemberS)
	sk, ok2 := m["SK"].(*types.AttributeValueMemberS)
	if !ok1 || !ok2 {
		return "", fmt.Errorf("missing PK or SK")
	}
	return pk.Value + "\x00" + sk.Value, nil
}

func cloneAVMap(src map[string]types.AttributeValue) map[string]types.AttributeValue {
	dst := make(map[string]types.AttributeValue, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func (f *FakeDynamoClient) PutItem(_ context.Context, in *dynamodb.PutItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k, err := fakeKey(in.Item)
	if err != nil {
		return nil, err
	}
	existing, exists := f.items[k]
	if cond := aws.ToString(in.ConditionExpression); cond != "" {
		switch cond {
		case "attribute_not_exists(PK)", "attribute_not_exists(PK) AND attribute_not_exists(SK)":
			if exists {
				return nil, &types.ConditionalCheckFailedException{Message: aws.String("condition failed")}
			}
		case "attribute_exists(PK) AND attribute_not_exists(Rev)":
			if !exists {
				return nil, &types.ConditionalCheckFailedException{Message: aws.String("condition failed")}
			}
			if _, hasRev := existing["Rev"]; hasRev {
				return nil, &types.ConditionalCheckFailedException{Message: aws.String("condition failed")}
			}
		case "Rev = :rev":
			if !exists {
				return nil, &types.ConditionalCheckFailedException{Message: aws.String("condition failed")}
			}
			want, ok1 := in.ExpressionAttributeValues[":rev"].(*types.AttributeValueMemberN)
			got, ok2 := existing["Rev"].(*types.AttributeValueMemberN)
			if !ok1 || !ok2 || got.Value != want.Value {
				return nil, &types.ConditionalCheckFailedException{Message: aws.String("condition failed")}
			}
		case "attribute_exists(PK) AND attribute_not_exists(UsedFlag)":
			if !exists {
				return nil, &types.ConditionalCheckFailedException{Message: aws.String("condition failed")}
			}
			if _, used := existing["UsedFlag"]; used {
				return nil, &types.ConditionalCheckFailedException{Message: aws.String("condition failed")}
			}
		case "attribute_exists(PK) AND #d = :data", "attribute_exists(PK) AND #d = :prev":
			valKey := ":data"
			if cond == "attribute_exists(PK) AND #d = :prev" {
				valKey = ":prev"
			}
			if !exists {
				return nil, &types.ConditionalCheckFailedException{Message: aws.String("condition failed")}
			}
			want, ok1 := in.ExpressionAttributeValues[valKey].(*types.AttributeValueMemberS)
			got, ok2 := existing["Data"].(*types.AttributeValueMemberS)
			if !ok1 || !ok2 || got.Value != want.Value {
				return nil, &types.ConditionalCheckFailedException{Message: aws.String("condition failed")}
			}

		default:
			return nil, fmt.Errorf("unsupported condition expression in FakeDynamoClient: %s", cond)
		}
	}
	f.items[k] = cloneAVMap(in.Item)
	return &dynamodb.PutItemOutput{}, nil
}

func (f *FakeDynamoClient) GetItem(_ context.Context, in *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	f.mu.Lock()
	f.GetCalls++
	if aws.ToBool(in.ConsistentRead) {
		f.ConsistentGets++
	}
	k, err := fakeKey(in.Key)
	if err != nil {
		f.mu.Unlock()
		return nil, err
	}
	it, ok := f.items[k]
	f.mu.Unlock()
	if !ok {
		return &dynamodb.GetItemOutput{}, nil
	}
	return &dynamodb.GetItemOutput{Item: cloneAVMap(it)}, nil
}

func (f *FakeDynamoClient) DeleteItem(_ context.Context, in *dynamodb.DeleteItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k, err := fakeKey(in.Key)
	if err != nil {
		return nil, err
	}
	delete(f.items, k)
	return &dynamodb.DeleteItemOutput{}, nil
}

func (f *FakeDynamoClient) Query(_ context.Context, in *dynamodb.QueryInput, _ ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if aws.ToString(in.IndexName) != "" && aws.ToBool(in.ConsistentRead) {
		return nil, fmt.Errorf("ConsistentRead is not supported on a GSI")
	}
	expr := strings.TrimSpace(aws.ToString(in.KeyConditionExpression))
	parts := strings.Split(expr, "=")
	if len(parts) != 2 {
		return nil, fmt.Errorf("unsupported KeyConditionExpression: %s", expr)
	}
	attrName := strings.TrimSpace(parts[0])
	valName := strings.TrimSpace(parts[1])
	wantAV, ok := in.ExpressionAttributeValues[valName].(*types.AttributeValueMemberS)
	if !ok {
		return nil, fmt.Errorf("missing string value for %s", valName)
	}
	want := wantAV.Value

	skAttr := "SK"
	switch aws.ToString(in.IndexName) {
	case "GSI1":
		skAttr = "GSI1SK"
	case "GSI2":
		skAttr = "GSI2SK"
	case "GSI3":
		skAttr = "GSI3SK"
	}

	var matched []map[string]types.AttributeValue
	for _, it := range f.items {
		av, ok := it[attrName].(*types.AttributeValueMemberS)
		if !ok || av.Value != want {
			continue
		}
		matched = append(matched, cloneAVMap(it))
	}
	sort.Slice(matched, func(i, j int) bool {
		a, _ := matched[i][skAttr].(*types.AttributeValueMemberS)
		b, _ := matched[j][skAttr].(*types.AttributeValueMemberS)
		av, bv := "", ""
		if a != nil {
			av = a.Value
		}
		if b != nil {
			bv = b.Value
		}
		return av < bv
	})
	return &dynamodb.QueryOutput{Items: matched}, nil
}

// RawItem exposes the stored AttributeValue map for white-box store tests.
func (f *FakeDynamoClient) RawItem(pk, sk string) (map[string]types.AttributeValue, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	it, ok := f.items[pk+"\x00"+sk]
	if !ok {
		return nil, false
	}
	return cloneAVMap(it), true
}
