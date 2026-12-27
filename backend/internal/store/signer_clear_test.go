package store

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func (m *Memory) ClearSignerIndexForTest(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.signerIndex = map[string]map[string]SignerIndexEntry{}
	m.signerBackfill = SignerBackfillState{}
	return nil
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
