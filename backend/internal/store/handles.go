package store

import (
	"context"
	"errors"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// BusinessHandleRecord maps a lowercase business handle to a business ID, or
// records a 301 redirect from a previous handle to the new handle.
type BusinessHandleRecord struct {
	Handle     string    `json:"handle"`
	BusinessID string    `json:"businessId"`
	RedirectTo string    `json:"redirectTo,omitempty"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// TemplatePublicIDRecord maps an unguessable /doc/<publicId> token to a
// template so published templates can be opened without a handle.
type TemplatePublicIDRecord struct {
	PublicID   string    `json:"publicId"`
	BusinessID string    `json:"businessId"`
	TemplateID string    `json:"templateId"`
	CreatedAt  time.Time `json:"createdAt"`
}

// HandleStore holds business handle lookup/redirect records and template
// private-link lookup records.
type HandleStore interface {
	GetBusinessHandle(ctx context.Context, handle string) (BusinessHandleRecord, error)
	PutBusinessHandle(ctx context.Context, rec BusinessHandleRecord) error
	PutBusinessHandleIfAbsent(ctx context.Context, rec BusinessHandleRecord) (bool, error)
	DeleteBusinessHandle(ctx context.Context, handle string) error

	GetTemplatePublicID(ctx context.Context, publicID string) (TemplatePublicIDRecord, error)
	PutTemplatePublicIDIfAbsent(ctx context.Context, rec TemplatePublicIDRecord) (bool, error)
}

func (m *Memory) handleMaps() {
	if m.bizHandles == nil {
		m.bizHandles = map[string]BusinessHandleRecord{}
	}
	if m.tplPublicIDs == nil {
		m.tplPublicIDs = map[string]TemplatePublicIDRecord{}
	}
}

func (m *Memory) GetBusinessHandle(_ context.Context, handle string) (BusinessHandleRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.bizHandles[handle]
	if !ok {
		return BusinessHandleRecord{}, ErrNotFound
	}
	return r, nil
}

func (m *Memory) PutBusinessHandle(_ context.Context, rec BusinessHandleRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handleMaps()
	m.bizHandles[rec.Handle] = rec
	return nil
}

func (m *Memory) PutBusinessHandleIfAbsent(_ context.Context, rec BusinessHandleRecord) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handleMaps()
	if _, exists := m.bizHandles[rec.Handle]; exists {
		return false, nil
	}
	m.bizHandles[rec.Handle] = rec
	return true, nil
}

func (m *Memory) DeleteBusinessHandle(_ context.Context, handle string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handleMaps()
	delete(m.bizHandles, handle)
	return nil
}

func (m *Memory) GetTemplatePublicID(_ context.Context, publicID string) (TemplatePublicIDRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.tplPublicIDs[publicID]
	if !ok {
		return TemplatePublicIDRecord{}, ErrNotFound
	}
	return r, nil
}

func (m *Memory) PutTemplatePublicIDIfAbsent(_ context.Context, rec TemplatePublicIDRecord) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handleMaps()
	if _, exists := m.tplPublicIDs[rec.PublicID]; exists {
		return false, nil
	}
	m.tplPublicIDs[rec.PublicID] = rec
	return true, nil
}

func (d *Dynamo) GetBusinessHandle(ctx context.Context, handle string) (BusinessHandleRecord, error) {
	var r BusinessHandleRecord
	err := d.get(ctx, "BIZHANDLE#"+handle, "HANDLE", &r)
	return r, err
}

func (d *Dynamo) PutBusinessHandle(ctx context.Context, rec BusinessHandleRecord) error {
	data, err := encode(rec)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZHANDLE#" + rec.Handle, SK: "HANDLE", Data: data, Type: "business-handle"})
}

func (d *Dynamo) PutBusinessHandleIfAbsent(ctx context.Context, rec BusinessHandleRecord) (bool, error) {
	data, err := encode(rec)
	if err != nil {
		return false, err
	}
	av, err := attributevalue.MarshalMap(item{PK: "BIZHANDLE#" + rec.Handle, SK: "HANDLE", Data: data, Type: "business-handle"})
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

func (d *Dynamo) DeleteBusinessHandle(ctx context.Context, handle string) error {
	_, err := d.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"PK": &types.AttributeValueMemberS{Value: "BIZHANDLE#" + handle},
			"SK": &types.AttributeValueMemberS{Value: "HANDLE"},
		},
	})
	return err
}

func (d *Dynamo) GetTemplatePublicID(ctx context.Context, publicID string) (TemplatePublicIDRecord, error) {
	var r TemplatePublicIDRecord
	err := d.get(ctx, "DOCID#"+publicID, "DOCID", &r)
	return r, err
}

func (d *Dynamo) PutTemplatePublicIDIfAbsent(ctx context.Context, rec TemplatePublicIDRecord) (bool, error) {
	data, err := encode(rec)
	if err != nil {
		return false, err
	}
	av, err := attributevalue.MarshalMap(item{PK: "DOCID#" + rec.PublicID, SK: "DOCID", Data: data, Type: "template-public-id"})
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
