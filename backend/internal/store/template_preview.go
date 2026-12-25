package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// TemplatePreviewStore keeps the share-for-preview link of each template.
// It is separate from Store so existing Store implementations keep working.
//
// There is one record per template (the current link, on or off) and one
// lookup record per token ever issued. Turning a link off marks both
// inactive; turning it on again issues a new token, so an old token's
// lookup record stays inactive for good.
//
// Preview tokens are 16 characters from a-z0-9. A link issued in the older
// 32-character format is replaced: the new token's lookup record is written
// only if no record has that key yet, the template's record is moved to the
// new token only if it still holds the old one, and the old token's lookup
// record is then deleted.
type TemplatePreviewStore interface {
	GetTemplatePreview(ctx context.Context, businessID, templateID string) (TemplatePreviewLink, error)
	PutTemplatePreview(ctx context.Context, l TemplatePreviewLink) error
	GetTemplatePreviewByTokenHash(ctx context.Context, tokenHash string) (TemplatePreviewLink, error)
	// PutTemplatePreviewTokenIfAbsent writes the lookup record for l.TokenHash
	// only when no lookup record has that key. It returns false on a collision.
	PutTemplatePreviewTokenIfAbsent(ctx context.Context, l TemplatePreviewLink) (bool, error)
	// ReplaceTemplatePreview moves the template's record from oldTokenHash to
	// next, only if it still holds oldTokenHash and is still on. It returns
	// false when another write got there first.
	ReplaceTemplatePreview(ctx context.Context, next TemplatePreviewLink, oldTokenHash string) (bool, error)
	// DeleteTemplatePreviewToken removes one token lookup record.
	DeleteTemplatePreviewToken(ctx context.Context, tokenHash string) error
}

func previewKey(businessID, templateID string) string { return businessID + "/" + templateID }

func (m *Memory) previewMaps() {
	if m.tplPreviews == nil {
		m.tplPreviews = map[string]TemplatePreviewLink{}
	}
	if m.tplPreviewTok == nil {
		m.tplPreviewTok = map[string]TemplatePreviewLink{}
	}
}

func (m *Memory) GetTemplatePreview(_ context.Context, businessID, templateID string) (TemplatePreviewLink, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	l, ok := m.tplPreviews[previewKey(businessID, templateID)]
	if !ok {
		return TemplatePreviewLink{}, ErrNotFound
	}
	return l, nil
}

func (m *Memory) PutTemplatePreview(_ context.Context, l TemplatePreviewLink) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.previewMaps()
	m.tplPreviews[previewKey(l.BusinessID, l.TemplateID)] = l
	if l.TokenHash != "" {
		m.tplPreviewTok[l.TokenHash] = l
	}
	return nil
}

func (m *Memory) GetTemplatePreviewByTokenHash(_ context.Context, tokenHash string) (TemplatePreviewLink, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	l, ok := m.tplPreviewTok[tokenHash]
	if !ok {
		return TemplatePreviewLink{}, ErrNotFound
	}
	return l, nil
}

func (m *Memory) PutTemplatePreviewTokenIfAbsent(_ context.Context, l TemplatePreviewLink) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.previewMaps()
	if _, ok := m.tplPreviewTok[l.TokenHash]; ok {
		return false, nil
	}
	m.tplPreviewTok[l.TokenHash] = l
	return true, nil
}

func (m *Memory) ReplaceTemplatePreview(_ context.Context, next TemplatePreviewLink, oldTokenHash string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.previewMaps()
	cur, ok := m.tplPreviews[previewKey(next.BusinessID, next.TemplateID)]
	if !ok || !cur.Active || cur.TokenHash != oldTokenHash {
		return false, nil
	}
	m.tplPreviews[previewKey(next.BusinessID, next.TemplateID)] = next
	return true, nil
}

func (m *Memory) DeleteTemplatePreviewToken(_ context.Context, tokenHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.previewMaps()
	delete(m.tplPreviewTok, tokenHash)
	return nil
}

func (d *Dynamo) GetTemplatePreview(ctx context.Context, businessID, templateID string) (TemplatePreviewLink, error) {
	var l TemplatePreviewLink
	err := d.get(ctx, "BIZ#"+businessID, "TPLPREVIEW#"+templateID, &l)
	return l, err
}

// PutTemplatePreview writes the token lookup record first, then the
// template's current-link record, so a link is never listed as on before
// its token can be found.
func (d *Dynamo) PutTemplatePreview(ctx context.Context, l TemplatePreviewLink) error {
	data, err := encode(l)
	if err != nil {
		return err
	}
	if l.TokenHash != "" {
		if err := d.put(ctx, item{PK: "TPLPREVIEW#" + l.TokenHash, SK: "META", Data: data, Type: "template-preview-token"}); err != nil {
			return err
		}
	}
	return d.put(ctx, item{PK: "BIZ#" + l.BusinessID, SK: "TPLPREVIEW#" + l.TemplateID, Data: data, Type: "template-preview"})
}

func (d *Dynamo) GetTemplatePreviewByTokenHash(ctx context.Context, tokenHash string) (TemplatePreviewLink, error) {
	var l TemplatePreviewLink
	err := d.get(ctx, "TPLPREVIEW#"+tokenHash, "META", &l)
	return l, err
}

func (d *Dynamo) PutTemplatePreviewTokenIfAbsent(ctx context.Context, l TemplatePreviewLink) (bool, error) {
	data, err := encode(l)
	if err != nil {
		return false, err
	}
	av, err := attributevalue.MarshalMap(item{PK: "TPLPREVIEW#" + l.TokenHash, SK: "META", Data: data, Type: "template-preview-token"})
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

// ReplaceTemplatePreview writes the template's record only while it still
// holds the old token and is on. The stored Data is compared with the Data
// read just before, so a turn-off or another replacement in between wins.
func (d *Dynamo) ReplaceTemplatePreview(ctx context.Context, next TemplatePreviewLink, oldTokenHash string) (bool, error) {
	it, err := d.getItem(ctx, "BIZ#"+next.BusinessID, "TPLPREVIEW#"+next.TemplateID)
	if err != nil {
		return false, err
	}
	var cur TemplatePreviewLink
	if err := json.Unmarshal([]byte(it.Data), &cur); err != nil {
		return false, err
	}
	if !cur.Active || cur.TokenHash != oldTokenHash {
		return false, nil
	}
	data, err := encode(next)
	if err != nil {
		return false, err
	}
	av, err := attributevalue.MarshalMap(item{PK: "BIZ#" + next.BusinessID, SK: "TPLPREVIEW#" + next.TemplateID, Data: data, Type: "template-preview"})
	if err != nil {
		return false, err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:                 aws.String(d.table),
		Item:                      av,
		ConditionExpression:       aws.String("attribute_exists(PK) AND #d = :prev"),
		ExpressionAttributeNames:  map[string]string{"#d": "Data"},
		ExpressionAttributeValues: map[string]types.AttributeValue{":prev": &types.AttributeValueMemberS{Value: it.Data}},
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

func (d *Dynamo) DeleteTemplatePreviewToken(ctx context.Context, tokenHash string) error {
	return d.deleteKey(ctx, "TPLPREVIEW#"+tokenHash, "META")
}
