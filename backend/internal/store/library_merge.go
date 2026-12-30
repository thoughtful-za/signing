package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type MergeRecord struct {
	PK, SK, GSI1PK, GSI1SK, GSI2PK, GSI2SK, GSI3PK, GSI3SK string
	TTL                                                    int64
	Data, Type                                             string
	Plain                                                  string
}

type LibraryMergeStore interface {
	MergeRecords(ctx context.Context, businessID string) ([]MergeRecord, error)
	MergeCreateTemplate(ctx context.Context, t Template) error
	MergeCreateRawTemplate(ctx context.Context, t Template, plain string) error
	MergePutPublicID(ctx context.Context, rec TemplatePublicIDRecord) error
	MergePutRecord(ctx context.Context, rec MergeRecord) error
	MergeDeleteRecord(ctx context.Context, rec MergeRecord) error
	MergeAllHandles(ctx context.Context) ([]Business, []Template, []BusinessHandleRecord, error)
}

func sortMerge(rs []MergeRecord) {
	sort.Slice(rs, func(i, j int) bool {
		if rs[i].PK != rs[j].PK {
			return rs[i].PK < rs[j].PK
		}
		return rs[i].SK < rs[j].SK
	})
}

func mergeToItem(r MergeRecord) item {
	return item{PK: r.PK, SK: r.SK, GSI1PK: r.GSI1PK, GSI1SK: r.GSI1SK, GSI2PK: r.GSI2PK, GSI2SK: r.GSI2SK, GSI3PK: r.GSI3PK, GSI3SK: r.GSI3SK, TTL: r.TTL, Data: r.Data, Type: r.Type}
}

func (d *Dynamo) mergeScan(ctx context.Context, filter string, names map[string]string, vals map[string]types.AttributeValue) ([]item, error) {
	var out []item
	var start map[string]types.AttributeValue
	for {
		res, err := d.client.Scan(ctx, &dynamodb.ScanInput{
			TableName:                 aws.String(d.table),
			FilterExpression:          aws.String(filter),
			ExpressionAttributeNames:  names,
			ExpressionAttributeValues: vals,
			ConsistentRead:            aws.Bool(true),
			ExclusiveStartKey:         start,
		})
		if err != nil {
			return nil, err
		}
		var page []item
		if err := attributevalue.UnmarshalListOfMaps(res.Items, &page); err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(res.LastEvaluatedKey) == 0 {
			return out, nil
		}
		start = res.LastEvaluatedKey
	}
}

func ms(s string) types.AttributeValue { return &types.AttributeValueMemberS{Value: s} }

func (d *Dynamo) MergeRecords(ctx context.Context, bid string) ([]MergeRecord, error) {
	items, err := d.mergeScan(ctx,
		"PK = :biz OR begins_with(PK, :prefix) OR contains(#d, :id) OR contains(SK, :id) OR contains(GSI1PK, :id) OR contains(GSI2PK, :id)",
		map[string]string{"#d": "Data"},
		map[string]types.AttributeValue{":biz": ms("BIZ#" + bid), ":prefix": ms("BIZ#" + bid + "#"), ":id": ms(bid)})
	if err != nil {
		return nil, err
	}
	out := make([]MergeRecord, 0, len(items))
	for _, it := range items {
		r := MergeRecord{PK: it.PK, SK: it.SK, GSI1PK: it.GSI1PK, GSI1SK: it.GSI1SK, GSI2PK: it.GSI2PK, GSI2SK: it.GSI2SK, GSI3PK: it.GSI3PK, GSI3SK: it.GSI3SK, TTL: it.TTL, Data: it.Data, Type: it.Type}
		if isPackedLargeData(it.Data) {
			p, err := d.unpackLargeData(ctx, it.Data)
			if err != nil {
				return nil, err
			}
			r.Plain = p
		}
		out = append(out, r)
	}
	sortMerge(out)
	return out, nil
}

func isConditionFail(err error) bool {
	var c *types.ConditionalCheckFailedException
	return errors.As(err, &c)
}

func (d *Dynamo) MergeCreateTemplate(ctx context.Context, t Template) error {
	data, err := encode(t)
	if err != nil {
		return err
	}
	pk, sk := "BIZ#"+t.BusinessID, "TEMPLATE#"+t.ID
	if _, err := d.getItemFresh(ctx, pk, sk); err == nil {
		return ErrConflict
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	data, err = d.packLargeData(ctx, t.BusinessID, t.ID, data)
	if err != nil {
		return err
	}
	av, err := attributevalue.MarshalMap(item{PK: pk, SK: sk, Data: data, Type: "template"})
	if err != nil {
		return err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table), Item: av, ConditionExpression: aws.String("attribute_not_exists(PK)"),
	})
	cacheClear(ctx)
	if isConditionFail(err) {
		return ErrConflict
	}
	return err
}

func (d *Dynamo) MergePutPublicID(ctx context.Context, rec TemplatePublicIDRecord) error {
	data, err := encode(rec)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "DOCID#" + rec.PublicID, SK: "DOCID", Data: data, Type: "template-public-id"})
}

func (d *Dynamo) MergePutRecord(ctx context.Context, rec MergeRecord) error {
	return d.put(ctx, mergeToItem(rec))
}

func (d *Dynamo) MergeDeleteRecord(ctx context.Context, rec MergeRecord) error {
	if rec.PK == "" || rec.SK == "" {
		return errors.New("missing key")
	}
	_, err := d.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:                 aws.String(d.table),
		Key:                       map[string]types.AttributeValue{"PK": ms(rec.PK), "SK": ms(rec.SK)},
		ConditionExpression:       aws.String("#d = :d"),
		ExpressionAttributeNames:  map[string]string{"#d": "Data"},
		ExpressionAttributeValues: map[string]types.AttributeValue{":d": ms(rec.Data)},
	})
	cacheClear(ctx)
	return err
}

func (d *Dynamo) MergeAllHandles(ctx context.Context) ([]Business, []Template, []BusinessHandleRecord, error) {
	items, err := d.mergeScan(ctx, "#t IN (:b, :t, :h)", map[string]string{"#t": "Type"},
		map[string]types.AttributeValue{":b": ms("business"), ":t": ms("template"), ":h": ms("business-handle")})
	if err != nil {
		return nil, nil, nil, err
	}
	var bs []Business
	var ts []Template
	var hs []BusinessHandleRecord
	for _, it := range items {
		data, err := d.unpackLargeData(ctx, it.Data)
		if err != nil {
			return nil, nil, nil, err
		}
		switch it.Type {
		case "business":
			var b Business
			if err := json.Unmarshal([]byte(data), &b); err != nil {
				return nil, nil, nil, err
			}
			bs = append(bs, b)
		case "template":
			var t Template
			if err := json.Unmarshal([]byte(data), &t); err != nil {
				return nil, nil, nil, err
			}
			ts = append(ts, t)
		case "business-handle":
			var h BusinessHandleRecord
			if err := json.Unmarshal([]byte(data), &h); err != nil {
				return nil, nil, nil, err
			}
			hs = append(hs, h)
		}
	}
	return bs, ts, hs, nil
}

func mergeJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (m *Memory) MergeRecords(ctx context.Context, bid string) ([]MergeRecord, error) {
	var out []MergeRecord
	b, err := m.GetBusiness(ctx, bid)
	if err == nil {
		out = append(out, MergeRecord{PK: "BIZ#" + bid, SK: "META", Data: mergeJSON(b), Type: "business"})
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	ts, _ := m.ListTemplates(ctx, bid)
	for _, t := range ts {
		out = append(out, MergeRecord{PK: "BIZ#" + bid, SK: "TEMPLATE#" + t.ID, Data: mergeJSON(t), Type: "template"})
	}
	mems, _ := m.ListMembers(ctx, bid)
	for _, x := range mems {
		out = append(out, MergeRecord{PK: "BIZ#" + bid, SK: "MEMBER#" + x.UserID, Data: mergeJSON(x), Type: "member"})
	}
	m.mu.RLock()
	for _, c := range m.tplHandleClaims {
		if c.BusinessID == bid {
			out = append(out, MergeRecord{PK: "TPLHANDLE#" + bid, SK: c.Handle, Data: mergeJSON(c), Type: "template-handle"})
		}
	}
	if h, ok := m.bizHandles[bid]; ok && h.BusinessID != bid {
		out = append(out, MergeRecord{PK: "BIZHANDLE#" + h.Handle, SK: "HANDLE", Data: mergeJSON(h), Type: "business-handle"})
	}
	for _, h := range m.bizHandles {
		if h.BusinessID == bid {
			out = append(out, MergeRecord{PK: "BIZHANDLE#" + h.Handle, SK: "HANDLE", Data: mergeJSON(h), Type: "business-handle"})
		}
	}
	for _, p := range m.tplPublicIDs {
		if p.BusinessID == bid {
			out = append(out, MergeRecord{PK: "DOCID#" + p.PublicID, SK: "DOCID", Data: mergeJSON(p), Type: "template-public-id"})
		}
	}
	m.mu.RUnlock()
	sortMerge(out)
	return out, nil
}

func (m *Memory) MergeCreateTemplate(_ context.Context, t Template) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := tmplKey(t.BusinessID, t.ID)
	if _, ok := m.templates[k]; ok {
		return ErrConflict
	}
	m.templates[k] = t
	return nil
}
func (m *Memory) MergePutPublicID(_ context.Context, r TemplatePublicIDRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handleMaps()
	m.tplPublicIDs[r.PublicID] = r
	return nil
}
func (m *Memory) MergePutRecord(_ context.Context, r MergeRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.HasPrefix(r.PK, "BIZHANDLE#") {
		var h BusinessHandleRecord
		if err := json.Unmarshal([]byte(r.Data), &h); err != nil {
			return err
		}
		m.handleMaps()
		m.bizHandles[h.Handle] = h
		return nil
	}
	bid := strings.TrimPrefix(r.PK, "BIZ#")
	switch {
	case r.SK == "META":
		var b Business
		if err := json.Unmarshal([]byte(r.Data), &b); err != nil {
			return err
		}
		m.businesses[bid] = b
	case strings.HasPrefix(r.SK, "TEMPLATE#"):
		var t Template
		if err := json.Unmarshal([]byte(r.Data), &t); err != nil {
			return err
		}
		m.templates[tmplKey(bid, t.ID)] = t
	default:
		return errors.New("unsupported memory merge record")
	}
	return nil
}
func (m *Memory) MergeDeleteRecord(_ context.Context, r MergeRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.HasPrefix(r.PK, "BIZHANDLE#") {
		delete(m.bizHandles, strings.TrimPrefix(r.PK, "BIZHANDLE#"))
		return nil
	}
	if strings.HasPrefix(r.PK, "DOCID#") {
		delete(m.tplPublicIDs, strings.TrimPrefix(r.PK, "DOCID#"))
		return nil
	}
	if strings.HasPrefix(r.PK, "TPLHANDLE#") {
		delete(m.tplHandleClaims, templateClaimKey(strings.TrimPrefix(r.PK, "TPLHANDLE#"), r.SK))
		return nil
	}
	bid := strings.TrimPrefix(r.PK, "BIZ#")
	switch {
	case r.SK == "META":
		delete(m.businesses, bid)
		// Remove any remaining in-memory entries owned by the deleted business.
		v := reflect.ValueOf(m).Elem()
		for i := 0; i < v.NumField(); i++ {
			f := v.Field(i)
			if f.Kind() != reflect.Map || f.IsNil() {
				continue
			}
			for _, k := range f.MapKeys() {
				e := f.MapIndex(k)
				if e.Kind() == reflect.Struct {
					bf := e.FieldByName("BusinessID")
					if bf.IsValid() && bf.Kind() == reflect.String && bf.String() == bid {
						f.SetMapIndex(k, reflect.Value{})
					}
				}
			}
		}
	case strings.HasPrefix(r.SK, "TEMPLATE#"):
		delete(m.templates, tmplKey(bid, strings.TrimPrefix(r.SK, "TEMPLATE#")))
	case strings.HasPrefix(r.SK, "MEMBER#"):
		delete(m.members, memberKey(bid, strings.TrimPrefix(r.SK, "MEMBER#")))
	}
	return nil
}

func (m *Memory) MergeAllHandles(_ context.Context) ([]Business, []Template, []BusinessHandleRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var bs []Business
	var ts []Template
	var hs []BusinessHandleRecord
	for _, b := range m.businesses {
		bs = append(bs, b)
	}
	for _, t := range m.templates {
		ts = append(ts, t)
	}
	for _, h := range m.bizHandles {
		hs = append(hs, h)
	}
	return bs, ts, hs, nil
}

func (m *Memory) MergeCreateRawTemplate(ctx context.Context, t Template, plain string) error {
	if err := json.Unmarshal([]byte(plain), &t); err != nil {
		return err
	}
	return m.MergeCreateTemplate(ctx, t)
}

func (d *Dynamo) MergeCreateRawTemplate(ctx context.Context, t Template, plain string) error {
	pk, sk := "BIZ#"+t.BusinessID, "TEMPLATE#"+t.ID
	if _, err := d.getItemFresh(ctx, pk, sk); err == nil {
		return ErrConflict
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	data, err := d.packLargeData(ctx, t.BusinessID, t.ID, plain)
	if err != nil {
		return err
	}
	av, err := attributevalue.MarshalMap(item{PK: pk, SK: sk, Data: data, Type: "template"})
	if err != nil {
		return err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table), Item: av, ConditionExpression: aws.String("attribute_not_exists(PK)"),
	})
	cacheClear(ctx)
	if isConditionFail(err) {
		return ErrConflict
	}
	return err
}

var _ LibraryMergeStore = (*Dynamo)(nil)
var _ LibraryMergeStore = (*Memory)(nil)
