package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func clientDynamoItem(c Client) (item, error) {
	data, err := encode(c)
	if err != nil {
		return item{}, err
	}
	it := item{
		PK:   "CLIENTS#" + c.BusinessID,
		SK:   "CLIENT#" + c.ID,
		Data: data,
		Type: "client",
	}
	if c.Status == ClientStatusActive {
		if c.EmailNormalized != "" {
			it.GSI1PK = "CLIENTS#" + c.BusinessID + "#EMAIL#" + c.EmailNormalized
			it.GSI1SK = "CLIENT#" + c.ID
		}
		if c.PhoneNormalized != "" {
			it.GSI2PK = "CLIENTS#" + c.BusinessID + "#PHONE#" + c.PhoneNormalized
			it.GSI2SK = "CLIENT#" + c.ID
		}
		it.GSI3PK = "CLIENTS#" + c.BusinessID + "#ACTIVE"
		it.GSI3SK = clientActivitySK(c)
	} else if c.Status == ClientStatusHidden {
		it.GSI3PK = "CLIENTS#" + c.BusinessID + "#HIDDEN"
		it.GSI3SK = clientActivitySK(c)
	} else if c.Status == ClientStatusRemoved {
		it.GSI3PK = "CLIENTS#" + c.BusinessID + "#REMOVED"
		it.GSI3SK = clientActivitySK(c)
	}
	return it, nil
}

func (d *Dynamo) PutClient(ctx context.Context, c Client) error {
	it, err := clientDynamoItem(c)
	if err != nil {
		return err
	}
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return err
	}
	av["Rev"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(c.Rev, 10)}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av})
	if err == nil {
		cp := it
		cacheStore(ctx, it.PK, it.SK, &cp)
	} else {
		cacheDrop(ctx, it.PK, it.SK)
	}
	return err
}

func (d *Dynamo) CompareAndSwapClient(ctx context.Context, next Client, expectRev int64, exists bool) (bool, error) {
	it, err := clientDynamoItem(next)
	if err != nil {
		return false, err
	}
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return false, err
	}
	av["Rev"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(next.Rev, 10)}
	in := &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av}
	if !exists {
		in.ConditionExpression = aws.String("attribute_not_exists(PK)")
	} else if expectRev == 0 {
		in.ConditionExpression = aws.String("attribute_exists(PK) AND attribute_not_exists(Rev)")
	} else {
		in.ConditionExpression = aws.String("Rev = :rev")
		in.ExpressionAttributeValues = map[string]types.AttributeValue{
			":rev": &types.AttributeValueMemberN{Value: strconv.FormatInt(expectRev, 10)},
		}
	}
	_, err = d.client.PutItem(ctx, in)
	if err != nil {
		cacheDrop(ctx, it.PK, it.SK)
		var ccf *types.ConditionalCheckFailedException
		if errors.As(err, &ccf) {
			return false, nil
		}
		return false, err
	}
	cp := it
	cacheStore(ctx, it.PK, it.SK, &cp)
	return true, nil
}

func (d *Dynamo) GetClient(ctx context.Context, businessID, clientID string) (Client, error) {
	var c Client
	err := d.get(ctx, "CLIENTS#"+businessID, "CLIENT#"+clientID, &c)
	return c, err
}

type clientCursorPayload struct {
	PK     string `json:"pk"`
	SK     string `json:"sk"`
	GSI3PK string `json:"g3pk"`
	GSI3SK string `json:"g3sk"`
}

func (d *Dynamo) ListClientsPage(ctx context.Context, businessID string, limit int, cursor string) (ClientPage, error) {
	if limit <= 0 {
		limit = 25
	}
	if limit > 200 {
		limit = 200
	}
	in := &dynamodb.QueryInput{
		TableName:              aws.String(d.table),
		IndexName:              aws.String("GSI3"),
		KeyConditionExpression: aws.String("GSI3PK = :pk"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk": &types.AttributeValueMemberS{Value: "CLIENTS#" + businessID + "#ACTIVE"},
		},
		ScanIndexForward: aws.Bool(false),
		Limit:            aws.Int32(int32(limit)),
	}
	if cursor != "" {
		if raw, err := base64.RawURLEncoding.DecodeString(cursor); err == nil {
			var cp clientCursorPayload
			if json.Unmarshal(raw, &cp) == nil && cp.PK != "" && cp.SK != "" && cp.GSI3PK == "CLIENTS#"+businessID+"#ACTIVE" {
				in.ExclusiveStartKey = map[string]types.AttributeValue{
					"PK":     &types.AttributeValueMemberS{Value: cp.PK},
					"SK":     &types.AttributeValueMemberS{Value: cp.SK},
					"GSI3PK": &types.AttributeValueMemberS{Value: cp.GSI3PK},
					"GSI3SK": &types.AttributeValueMemberS{Value: cp.GSI3SK},
				}
			}
		}
	}
	out, err := d.client.Query(ctx, in)
	if err != nil {
		return ClientPage{}, err
	}
	var rawItems []item
	if err := attributevalue.UnmarshalListOfMaps(out.Items, &rawItems); err != nil {
		return ClientPage{}, err
	}
	clients := make([]Client, 0, len(rawItems))
	for _, it := range rawItems {
		if it.Type != "client" {
			continue
		}
		var c Client
		if err := json.Unmarshal([]byte(it.Data), &c); err != nil {
			return ClientPage{}, err
		}
		clients = append(clients, c)
	}
	var nextCursor string
	if len(out.LastEvaluatedKey) > 0 {
		pkAV, _ := out.LastEvaluatedKey["PK"].(*types.AttributeValueMemberS)
		skAV, _ := out.LastEvaluatedKey["SK"].(*types.AttributeValueMemberS)
		g3pkAV, _ := out.LastEvaluatedKey["GSI3PK"].(*types.AttributeValueMemberS)
		g3skAV, _ := out.LastEvaluatedKey["GSI3SK"].(*types.AttributeValueMemberS)
		if pkAV != nil && skAV != nil && g3pkAV != nil && g3skAV != nil {
			if b, err := json.Marshal(clientCursorPayload{
				PK: pkAV.Value, SK: skAV.Value, GSI3PK: g3pkAV.Value, GSI3SK: g3skAV.Value,
			}); err == nil {
				nextCursor = base64.RawURLEncoding.EncodeToString(b)
			}
		}
	}
	return ClientPage{Items: clients, NextCursor: nextCursor}, nil
}

func (d *Dynamo) FindClientsByEmail(ctx context.Context, businessID, emailNorm string) ([]Client, error) {
	emailNorm = strings.ToLower(strings.TrimSpace(emailNorm))
	if emailNorm == "" {
		return nil, nil
	}
	items, err := d.queryGSI(ctx, "GSI1", "GSI1PK", "CLIENTS#"+businessID+"#EMAIL#"+emailNorm)
	if err != nil {
		return nil, err
	}
	var out []Client
	for _, it := range items {
		if it.Type != "client" {
			continue
		}
		var c Client
		if err := json.Unmarshal([]byte(it.Data), &c); err != nil {
			return nil, err
		}
		if c.Status == ClientStatusActive {
			out = append(out, c)
		}
	}
	return out, nil
}

func (d *Dynamo) FindClientsByPhone(ctx context.Context, businessID, phoneNorm string) ([]Client, error) {
	phoneNorm = strings.TrimSpace(phoneNorm)
	if phoneNorm == "" {
		return nil, nil
	}
	items, err := d.queryGSI(ctx, "GSI2", "GSI2PK", "CLIENTS#"+businessID+"#PHONE#"+phoneNorm)
	if err != nil {
		return nil, err
	}
	var out []Client
	for _, it := range items {
		if it.Type != "client" {
			continue
		}
		var c Client
		if err := json.Unmarshal([]byte(it.Data), &c); err != nil {
			return nil, err
		}
		if c.Status == ClientStatusActive {
			out = append(out, c)
		}
	}
	return out, nil
}

func (d *Dynamo) ListRemovedClients(ctx context.Context, businessID string) ([]Client, error) {
	var out []Client
	var start map[string]types.AttributeValue
	for {
		outQ, err := d.client.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(d.table),
			IndexName:              aws.String("GSI3"),
			KeyConditionExpression: aws.String("GSI3PK = :pk"),
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pk": &types.AttributeValueMemberS{Value: "CLIENTS#" + businessID + "#REMOVED"},
			},
			ExclusiveStartKey: start,
		})
		if err != nil {
			return nil, err
		}
		var raw []item
		if err := attributevalue.UnmarshalListOfMaps(outQ.Items, &raw); err != nil {
			return nil, err
		}
		for _, it := range raw {
			if it.Type != "client" {
				continue
			}
			var c Client
			if err := json.Unmarshal([]byte(it.Data), &c); err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		if len(outQ.LastEvaluatedKey) == 0 {
			return out, nil
		}
		start = outQ.LastEvaluatedKey
	}
}

func (d *Dynamo) AppendClientHistory(ctx context.Context, e ClientHistoryEvent) error {
	data, err := encode(e)
	if err != nil {
		return err
	}
	return d.put(ctx, item{
		PK:   "CLIENTHIST#" + e.BusinessID + "#" + e.ClientID,
		SK:   e.CreatedAt.UTC().Format(time.RFC3339Nano) + "#" + e.ID,
		Data: data,
		Type: "client-history",
	})
}

func (d *Dynamo) ListClientHistory(ctx context.Context, businessID, clientID string, limit int) ([]ClientHistoryEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	out, err := d.client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(d.table),
		KeyConditionExpression: aws.String("PK = :pk"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk": &types.AttributeValueMemberS{Value: "CLIENTHIST#" + businessID + "#" + clientID},
		},
		ScanIndexForward: aws.Bool(false),
		Limit:            aws.Int32(int32(limit)),
	})
	if err != nil {
		return nil, err
	}
	var raw []item
	if err := attributevalue.UnmarshalListOfMaps(out.Items, &raw); err != nil {
		return nil, err
	}
	events := make([]ClientHistoryEvent, 0, len(raw))
	for _, it := range raw {
		if it.Type != "client-history" {
			continue
		}
		var e ClientHistoryEvent
		if err := json.Unmarshal([]byte(it.Data), &e); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, nil
}

func (d *Dynamo) PutClientMerge(ctx context.Context, snap ClientMergeSnapshot) error {
	data, err := encode(snap)
	if err != nil {
		return err
	}
	return d.put(ctx, item{
		PK:   "CLIENTMERGE#" + snap.BusinessID,
		SK:   "MERGE#" + snap.ID,
		Data: data,
		Type: "client-merge",
	})
}

func (d *Dynamo) GetClientMerge(ctx context.Context, businessID, mergeID string) (ClientMergeSnapshot, error) {
	var snap ClientMergeSnapshot
	err := d.get(ctx, "CLIENTMERGE#"+businessID, "MERGE#"+mergeID, &snap)
	return snap, err
}

func (d *Dynamo) GetClientSyncState(ctx context.Context, businessID string) (ClientSyncState, bool, error) {
	var st ClientSyncState
	err := d.get(ctx, "CLIENTS#"+businessID, "SYNC#META", &st)
	if errors.Is(err, ErrNotFound) {
		return ClientSyncState{}, false, nil
	}
	if err != nil {
		return ClientSyncState{}, false, err
	}
	return st, true, nil
}

func (d *Dynamo) PutClientSyncState(ctx context.Context, st ClientSyncState) error {
	data, err := encode(st)
	if err != nil {
		return err
	}
	return d.put(ctx, item{
		PK:   "CLIENTS#" + st.BusinessID,
		SK:   "SYNC#META",
		Data: data,
		Type: "client-sync",
	})
}

func (d *Dynamo) ListClientMerges(ctx context.Context, businessID string) ([]ClientMergeSnapshot, error) {
	items, err := d.queryPK(ctx, "CLIENTMERGE#"+businessID)
	if err != nil {
		return nil, err
	}
	var out []ClientMergeSnapshot
	for _, it := range items {
		if it.Type != "client-merge" {
			continue
		}
		var snap ClientMergeSnapshot
		if err := json.Unmarshal([]byte(it.Data), &snap); err != nil {
			return nil, err
		}
		out = append(out, snap)
	}
	return out, nil
}

func (d *Dynamo) RedactClientHistory(ctx context.Context, businessID, clientID string) error {
	items, err := d.queryPK(ctx, "CLIENTHIST#"+businessID+"#"+clientID)
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.Type != "client-history" {
			continue
		}
		var e ClientHistoryEvent
		if err := json.Unmarshal([]byte(it.Data), &e); err != nil {
			continue
		}
		e.FieldLabel = ""
		if e.Action != "removed" {
			e.Summary = "Personal details removed under POPIA"
		}
		data, err := encode(e)
		if err != nil {
			return err
		}
		it.Data = data
		if err := d.put(ctx, it); err != nil {
			return err
		}
	}
	return nil
}

func (d *Dynamo) ListHiddenClients(ctx context.Context, businessID string) ([]Client, error) {
	var out []Client
	var start map[string]types.AttributeValue
	for {
		outQ, err := d.client.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(d.table),
			IndexName:              aws.String("GSI3"),
			KeyConditionExpression: aws.String("GSI3PK = :pk"),
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pk": &types.AttributeValueMemberS{Value: "CLIENTS#" + businessID + "#HIDDEN"},
			},
			ScanIndexForward:  aws.Bool(false),
			ExclusiveStartKey: start,
		})
		if err != nil {
			return nil, err
		}
		var raw []item
		if err := attributevalue.UnmarshalListOfMaps(outQ.Items, &raw); err != nil {
			return nil, err
		}
		for _, it := range raw {
			if it.Type != "client" {
				continue
			}
			var c Client
			if err := json.Unmarshal([]byte(it.Data), &c); err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		if len(outQ.LastEvaluatedKey) == 0 {
			return out, nil
		}
		start = outQ.LastEvaluatedKey
	}
}

func (d *Dynamo) GetClientTidyReport(ctx context.Context, businessID string) (ClientTidyReport, bool, error) {
	var rep ClientTidyReport
	err := d.get(ctx, "CLIENTS#"+businessID, "TIDY#REPORT", &rep)
	if errors.Is(err, ErrNotFound) {
		return ClientTidyReport{}, false, nil
	}
	if err != nil {
		return ClientTidyReport{}, false, err
	}
	return rep, true, nil
}

func (d *Dynamo) CompareAndSwapClientTidyReport(ctx context.Context, next ClientTidyReport, expectRev int64, exists bool) (bool, error) {
	data, err := encode(next)
	if err != nil {
		return false, err
	}
	it := item{
		PK:   "CLIENTS#" + next.BusinessID,
		SK:   "TIDY#REPORT",
		Data: data,
		Type: "client-tidy-report",
	}
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return false, err
	}
	av["Rev"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(next.Rev, 10)}
	in := &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av}
	if !exists {
		in.ConditionExpression = aws.String("attribute_not_exists(PK)")
	} else if expectRev == 0 {
		in.ConditionExpression = aws.String("attribute_exists(PK) AND attribute_not_exists(Rev)")
	} else {
		in.ConditionExpression = aws.String("Rev = :rev")
		in.ExpressionAttributeValues = map[string]types.AttributeValue{
			":rev": &types.AttributeValueMemberN{Value: strconv.FormatInt(expectRev, 10)},
		}
	}
	_, err = d.client.PutItem(ctx, in)
	if err != nil {
		cacheDrop(ctx, it.PK, it.SK)
		var ccf *types.ConditionalCheckFailedException
		if errors.As(err, &ccf) {
			return false, nil
		}
		return false, err
	}
	cp := it
	cacheStore(ctx, it.PK, it.SK, &cp)
	return true, nil
}

func (d *Dynamo) GetClientsAIConsent(ctx context.Context, businessID string) (ClientsAIConsent, bool, error) {
	var c ClientsAIConsent
	err := d.get(ctx, "CLIENTS#"+businessID, "AI#CONSENT", &c)
	if errors.Is(err, ErrNotFound) {
		return ClientsAIConsent{BusinessID: businessID}, false, nil
	}
	if err != nil {
		return ClientsAIConsent{}, false, err
	}
	return c, true, nil
}

func (d *Dynamo) PutClientsAIConsent(ctx context.Context, c ClientsAIConsent) error {
	data, err := encode(c)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "CLIENTS#" + c.BusinessID, SK: "AI#CONSENT", Data: data, Type: "clients-ai-consent"})
}
