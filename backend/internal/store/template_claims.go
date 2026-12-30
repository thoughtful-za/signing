package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// TemplateHandleClaim reserves a handle for one template within one business.
// Previous handles remain reserved so their links keep redirecting.
type TemplateHandleClaim struct {
	BusinessID string    `json:"businessId"`
	Handle     string    `json:"handle"`
	TemplateID string    `json:"templateId"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type TemplateClaimStore interface {
	GetTemplateHandleClaim(ctx context.Context, businessID, handle string) (TemplateHandleClaim, error)
	ClaimTemplateHandle(ctx context.Context, c TemplateHandleClaim) error
	ReleaseTemplateHandleClaim(ctx context.Context, c TemplateHandleClaim) error
}

var ErrTemplateHandleTaken = errors.New("This template handle is already taken by another template in this business. Choose a different one.")

func normClaim(c TemplateHandleClaim) TemplateHandleClaim {
	c.Handle = strings.ToLower(strings.TrimSpace(c.Handle))
	return c
}

func (d *Dynamo) GetTemplateHandleClaim(ctx context.Context, bid, handle string) (TemplateHandleClaim, error) {
	var c TemplateHandleClaim
	err := d.get(WithoutRequestCache(ctx), "TPLHANDLE#"+bid, strings.ToLower(strings.TrimSpace(handle)), &c)
	return c, err
}

func (d *Dynamo) ClaimTemplateHandle(ctx context.Context, c TemplateHandleClaim) error {
	c = normClaim(c)
	data, err := encode(c)
	if err != nil {
		return err
	}
	it := item{PK: "TPLHANDLE#" + c.BusinessID, SK: c.Handle, GSI1PK: "", Data: data, Type: "template-handle"}
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table), Item: av,
		ConditionExpression: aws.String("attribute_not_exists(PK)"),
	})
	cacheClear(ctx)
	if err == nil {
		return nil
	}
	var cf *types.ConditionalCheckFailedException
	if !errors.As(err, &cf) {
		return err
	}
	ex, err := d.GetTemplateHandleClaim(ctx, c.BusinessID, c.Handle)
	if err != nil {
		return fmt.Errorf("could not claim template handle: %w", err)
	}
	if ex.TemplateID == c.TemplateID {
		return nil
	}
	return ErrTemplateHandleTaken
}

func (d *Dynamo) ReleaseTemplateHandleClaim(ctx context.Context, c TemplateHandleClaim) error {
	c = normClaim(c)
	ex, err := d.GetTemplateHandleClaim(ctx, c.BusinessID, c.Handle)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if ex.TemplateID != c.TemplateID {
		return nil
	}
	data, err := encode(ex)
	if err != nil {
		return err
	}
	return d.MergeDeleteRecord(ctx, MergeRecord{PK: "TPLHANDLE#" + c.BusinessID, SK: c.Handle, Data: data})
}

func templateClaimKey(bid, h string) string {
	return bid + "/" + strings.ToLower(strings.TrimSpace(h))
}

func (m *Memory) GetTemplateHandleClaim(_ context.Context, bid, handle string) (TemplateHandleClaim, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.tplHandleClaims[templateClaimKey(bid, handle)]
	if !ok {
		return TemplateHandleClaim{}, ErrNotFound
	}
	return c, nil
}

func (m *Memory) ClaimTemplateHandle(_ context.Context, c TemplateHandleClaim) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c = normClaim(c)
	if m.tplHandleClaims == nil {
		m.tplHandleClaims = map[string]TemplateHandleClaim{}
	}
	k := templateClaimKey(c.BusinessID, c.Handle)
	if ex, ok := m.tplHandleClaims[k]; ok && ex.TemplateID != c.TemplateID {
		return ErrTemplateHandleTaken
	}
	if _, ok := m.tplHandleClaims[k]; !ok {
		m.tplHandleClaims[k] = c
	}
	return nil
}

func (m *Memory) ReleaseTemplateHandleClaim(_ context.Context, c TemplateHandleClaim) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := templateClaimKey(c.BusinessID, c.Handle)
	if ex, ok := m.tplHandleClaims[k]; ok && ex.TemplateID == c.TemplateID {
		delete(m.tplHandleClaims, k)
	}
	return nil
}

// ReserveTemplateHandle also checks templates saved before claim records existed.
// The claim itself is a conditional write, so only one template can win.
func ReserveTemplateHandle(ctx context.Context, st Store, bid, tid, handle string) error {
	handle = strings.ToLower(strings.TrimSpace(handle))
	if handle == "" {
		return nil
	}
	list, err := st.ListTemplates(ctx, bid)
	if err != nil {
		return err
	}
	for _, other := range list {
		if other.ID != tid && strings.EqualFold(strings.TrimSpace(other.Handle), handle) {
			return ErrTemplateHandleTaken
		}
	}
	cs, ok := st.(TemplateClaimStore)
	if !ok {
		return errors.New("template handle claims are unavailable")
	}
	return cs.ClaimTemplateHandle(ctx, TemplateHandleClaim{BusinessID: bid, Handle: handle, TemplateID: tid, UpdatedAt: time.Now().UTC()})
}
