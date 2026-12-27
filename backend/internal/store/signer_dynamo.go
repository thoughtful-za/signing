package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func (d *Dynamo) indexSignerPackage(ctx context.Context, p Package) error {
	for _, row := range SignerIndexEntries(p) {
		data, err := encode(row.Entry)
		if err != nil {
			return err
		}
		if err := d.put(ctx, item{PK: row.PK, SK: row.SK, Data: data, Type: "signer-index"}); err != nil {
			return err
		}
	}
	return nil
}

func (d *Dynamo) ListSignerIndex(ctx context.Context, pk string) ([]SignerIndexEntry, error) {
	items, err := d.queryPK(ctx, pk)
	if err != nil {
		return nil, err
	}
	out := make([]SignerIndexEntry, 0, len(items))
	for _, it := range items {
		if it.Type != "signer-index" {
			continue
		}
		var e SignerIndexEntry
		if err := json.Unmarshal([]byte(it.Data), &e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func (d *Dynamo) GetSignerBackfillState(ctx context.Context) (SignerBackfillState, error) {
	it, err := d.getItem(ctx, "SIGNERIDX#META", "BACKFILL")
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return SignerBackfillState{}, nil
		}
		return SignerBackfillState{}, err
	}
	var st SignerBackfillState
	if err := json.Unmarshal([]byte(it.Data), &st); err != nil {
		return SignerBackfillState{}, err
	}
	return st, nil
}

func (d *Dynamo) PutSignerBackfillState(ctx context.Context, st SignerBackfillState) error {
	data, err := encode(st)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "SIGNERIDX#META", SK: "BACKFILL", Data: data, Type: "signer-backfill"})
}

const (
	signerBackfillPageLimit  = 200
	signerBackfillMaxPages   = 5
	signerBackfillTimeBudget = 4 * time.Second
)

// BackfillSignerIndex indexes older signed packages in bounded, resumable
// steps so a single Lambda request never times out on a large table.
func (d *Dynamo) BackfillSignerIndex(ctx context.Context) error {
	st, err := d.GetSignerBackfillState(ctx)
	if err != nil || st.Done {
		return err
	}
	var start map[string]types.AttributeValue
	if st.CursorPK != "" && st.CursorSK != "" {
		start = map[string]types.AttributeValue{
			"PK": &types.AttributeValueMemberS{Value: st.CursorPK},
			"SK": &types.AttributeValueMemberS{Value: st.CursorSK},
		}
	}
	deadline := time.Now().Add(signerBackfillTimeBudget)
	for page := 0; page < signerBackfillMaxPages; page++ {
		out, err := d.client.Scan(ctx, &dynamodb.ScanInput{
			TableName:         aws.String(d.table),
			ExclusiveStartKey: start,
			Limit:             aws.Int32(signerBackfillPageLimit),
			FilterExpression:  aws.String("#t = :pkg"),
			ExpressionAttributeNames: map[string]string{
				"#t": "Type",
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pkg": &types.AttributeValueMemberS{Value: "package"},
			},
		})
		if err != nil {
			return err
		}
		var items []item
		if err := attributevalue.UnmarshalListOfMaps(out.Items, &items); err != nil {
			return err
		}
		for _, it := range items {
			if it.Type != "package" || !strings.HasPrefix(it.PK, "BIZ#") || !strings.HasPrefix(it.SK, "PKG#") {
				continue
			}
			p, err := decodePackage(it.Data)
			if err != nil {
				return err
			}
			if err := d.indexSignerPackage(ctx, p); err != nil {
				return err
			}
		}
		if len(out.LastEvaluatedKey) == 0 {
			return d.PutSignerBackfillState(ctx, SignerBackfillState{Done: true, UpdatedAt: time.Now().UTC()})
		}
		start = out.LastEvaluatedKey
		if time.Now().After(deadline) {
			break
		}
	}
	var cpk, csk string
	if v, ok := start["PK"].(*types.AttributeValueMemberS); ok {
		cpk = v.Value
	}
	if v, ok := start["SK"].(*types.AttributeValueMemberS); ok {
		csk = v.Value
	}
	return d.PutSignerBackfillState(ctx, SignerBackfillState{
		Done:      false,
		CursorPK:  cpk,
		CursorSK:  csk,
		UpdatedAt: time.Now().UTC(),
	})
}

func (d *Dynamo) ClearSignerIndexForTest(ctx context.Context) error {
	var start map[string]types.AttributeValue
	for {
		out, err := d.client.Scan(ctx, &dynamodb.ScanInput{
			TableName:         aws.String(d.table),
			ExclusiveStartKey: start,
		})
		if err != nil {
			return err
		}
		var items []item
		if err := attributevalue.UnmarshalListOfMaps(out.Items, &items); err != nil {
			return err
		}
		for _, it := range items {
			if it.Type == "signer-index" || it.Type == "signer-backfill" {
				if err := d.deleteKey(ctx, it.PK, it.SK); err != nil {
					return err
				}
			}
		}
		if len(out.LastEvaluatedKey) == 0 {
			return nil
		}
		start = out.LastEvaluatedKey
	}
}
