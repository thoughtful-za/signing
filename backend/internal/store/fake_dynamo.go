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
	PutCalls       int
	QueryCalls     int
	DeleteCalls    int

	// Fail, when set, is asked before every call with the operation name
	// ("GetItem", "PutItem", "Query", "DeleteItem") and the partition key.
	// A non-nil result is returned as the call's error, to inject throttling.
	Fail func(op, pk string) error

	// Trace records each call, for counting tests.
	Trace []string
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

func keySK(m map[string]types.AttributeValue) string {
	if sk, ok := m["SK"].(*types.AttributeValueMemberS); ok {
		return sk.Value
	}
	return ""
}

func keyPK(m map[string]types.AttributeValue) string {
	if pk, ok := m["PK"].(*types.AttributeValueMemberS); ok {
		return pk.Value
	}
	return ""
}

func queryPKValue(in *dynamodb.QueryInput) string {
	for _, v := range in.ExpressionAttributeValues {
		if sv, ok := v.(*types.AttributeValueMemberS); ok {
			return sv.Value
		}
	}
	return ""
}

func (f *FakeDynamoClient) fail(op, pk string) error {
	if f.Fail == nil {
		return nil
	}
	return f.Fail(op, pk)
}

// Counts returns the number of read calls (GetItem and Query) and write calls
// (PutItem and DeleteItem) made so far.
func (f *FakeDynamoClient) Counts() (reads, writes int) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.GetCalls + f.QueryCalls, f.PutCalls + f.DeleteCalls
}

func (f *FakeDynamoClient) ResetCounts() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.GetCalls, f.ConsistentGets, f.PutCalls, f.QueryCalls, f.DeleteCalls = 0, 0, 0, 0, 0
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
	f.PutCalls++
	f.Trace = append(f.Trace, "Put "+keyPK(in.Item)+" "+keySK(in.Item))
	if err := f.fail("PutItem", keyPK(in.Item)); err != nil {
		return nil, err
	}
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
	f.Trace = append(f.Trace, "Get "+keyPK(in.Key)+" "+keySK(in.Key))
	if err := f.fail("GetItem", keyPK(in.Key)); err != nil {
		f.mu.Unlock()
		return nil, err
	}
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
	f.DeleteCalls++
	if err := f.fail("DeleteItem", keyPK(in.Key)); err != nil {
		return nil, err
	}
	k, err := fakeKey(in.Key)
	if err != nil {
		return nil, err
	}
	delete(f.items, k)
	return &dynamodb.DeleteItemOutput{}, nil
}

func (f *FakeDynamoClient) Query(_ context.Context, in *dynamodb.QueryInput, _ ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	f.mu.Lock()
	f.QueryCalls++
	f.Trace = append(f.Trace, "Query "+queryPKValue(in))
	f.mu.Unlock()
	if err := f.fail("Query", queryPKValue(in)); err != nil {
		return nil, err
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	if aws.ToString(in.IndexName) != "" && aws.ToBool(in.ConsistentRead) {
		return nil, fmt.Errorf("ConsistentRead is not supported on a GSI")
	}
	expr := strings.TrimSpace(aws.ToString(in.KeyConditionExpression))
	skPrefix := ""
	if idx := strings.Index(expr, " AND begins_with("); idx >= 0 {
		rest := expr[idx+len(" AND begins_with("):]
		expr = strings.TrimSpace(expr[:idx])
		if rp := strings.IndexByte(rest, ')'); rp >= 0 {
			args := strings.Split(rest[:rp], ",")
			if len(args) == 2 {
				skValName := strings.TrimSpace(args[1])
				if av, ok := in.ExpressionAttributeValues[skValName].(*types.AttributeValueMemberS); ok {
					skPrefix = av.Value
				}
			}
		}
	}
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
		if skPrefix != "" {
			sv, sok := it[skAttr].(*types.AttributeValueMemberS)
			if !sok || !strings.HasPrefix(sv.Value, skPrefix) {
				continue
			}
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
	if in.ScanIndexForward != nil && !*in.ScanIndexForward {
		for i, j := 0, len(matched)-1; i < j; i, j = i+1, j-1 {
			matched[i], matched[j] = matched[j], matched[i]
		}
	}
	if len(in.ExclusiveStartKey) > 0 {
		startSK := ""
		if av, ok := in.ExclusiveStartKey[skAttr].(*types.AttributeValueMemberS); ok {
			startSK = av.Value
		}
		startPK := keyPK(in.ExclusiveStartKey)
		startItemSK := keySK(in.ExclusiveStartKey)
		desc := in.ScanIndexForward != nil && !*in.ScanIndexForward
		idx := len(matched)
		for i, it := range matched {
			av, _ := it[skAttr].(*types.AttributeValueMemberS)
			curSK := ""
			if av != nil {
				curSK = av.Value
			}
			if curSK == startSK && keyPK(it) == startPK && keySK(it) == startItemSK {
				idx = i + 1
				break
			}
			if desc && curSK < startSK {
				idx = i
				break
			}
			if !desc && curSK > startSK {
				idx = i
				break
			}
		}
		if idx < len(matched) {
			matched = matched[idx:]
		} else {
			matched = nil
		}
	}
	var lastKey map[string]types.AttributeValue
	if in.Limit != nil && int(*in.Limit) < len(matched) {
		matched = matched[:*in.Limit]
		if len(matched) > 0 {
			last := matched[len(matched)-1]
			lastKey = map[string]types.AttributeValue{
				"PK": last["PK"],
				"SK": last["SK"],
			}
			if idxName := aws.ToString(in.IndexName); idxName != "" {
				pkIdx := idxName + "PK"
				skIdx := idxName + "SK"
				if v, ok := last[pkIdx]; ok {
					lastKey[pkIdx] = v
				}
				if v, ok := last[skIdx]; ok {
					lastKey[skIdx] = v
				}
			}
		}
	}
	return &dynamodb.QueryOutput{Items: matched, LastEvaluatedKey: lastKey}, nil
}

func (f *FakeDynamoClient) Scan(_ context.Context, in *dynamodb.ScanInput, _ ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
	f.mu.Lock()
	f.Trace = append(f.Trace, "Scan")
	f.mu.Unlock()
	if err := f.fail("Scan", ""); err != nil {
		return nil, err
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	wantType := ""
	if in.ExpressionAttributeValues != nil {
		if av, ok := in.ExpressionAttributeValues[":pkg"].(*types.AttributeValueMemberS); ok {
			wantType = av.Value
		}
	}
	var matched []map[string]types.AttributeValue
	for _, it := range f.items {
		if wantType != "" {
			tv, _ := it["Type"].(*types.AttributeValueMemberS)
			if tv == nil || tv.Value != wantType {
				continue
			}
		}
		matched = append(matched, cloneAVMap(it))
	}
	sort.Slice(matched, func(i, j int) bool {
		a, b := keyPK(matched[i])+"\x00"+keySK(matched[i]), keyPK(matched[j])+"\x00"+keySK(matched[j])
		return a < b
	})
	if len(in.ExclusiveStartKey) > 0 {
		start := keyPK(in.ExclusiveStartKey) + "\x00" + keySK(in.ExclusiveStartKey)
		idx := len(matched)
		for i, it := range matched {
			if keyPK(it)+"\x00"+keySK(it) == start {
				idx = i + 1
				break
			}
		}
		if idx < len(matched) {
			matched = matched[idx:]
		} else {
			matched = nil
		}
	}
	return &dynamodb.ScanOutput{Items: matched}, nil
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
