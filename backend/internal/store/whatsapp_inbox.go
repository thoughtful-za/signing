package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const whatsappInboxPK = "WAINBOX#590854"
const whatsappMissedPK = "WAMISSED#590854"

type WhatsAppMessage struct {
	MessageID   string          `json:"messageId"`
	ChannelID   int             `json:"channelId"`
	ContactID   string          `json:"contactId,omitempty"`
	Phone       string          `json:"phone"`
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Text        string          `json:"text"`
	Attachments []string        `json:"attachments"`
	Timestamp   time.Time       `json:"timestamp"`
	ReceivedAt  time.Time       `json:"receivedAt"`
	Source      string          `json:"source"`
	Details     json.RawMessage `json:"details,omitempty"`
}

type WhatsAppMissed struct {
	ID         string    `json:"id"`
	Since      time.Time `json:"since"`
	Count      int       `json:"count"`
	RecordedAt time.Time `json:"recordedAt"`
	Resolved   bool      `json:"resolved"`
}

type WhatsAppInbox interface {
	PutWhatsAppMessage(ctx context.Context, m WhatsAppMessage) (bool, error)
	ListWhatsAppMessages(ctx context.Context) ([]WhatsAppMessage, error)
	PutWhatsAppMissed(ctx context.Context, m WhatsAppMissed) error
	ListWhatsAppMissed(ctx context.Context) ([]WhatsAppMissed, error)
}

func (d *Dynamo) PutWhatsAppMessage(ctx context.Context, m WhatsAppMessage) (bool, error) {
	sk := "MSG#" + m.MessageID
	data, err := encode(m)
	if err != nil {
		return false, err
	}
	av, err := attributevalue.MarshalMap(item{PK: whatsappInboxPK, SK: sk, Data: data, Type: "whatsapp_inbound"})
	if err != nil {
		return false, err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table), Item: av,
		ConditionExpression: aws.String("attribute_not_exists(PK)"),
	})
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		if len(m.Attachments) == 0 {
			return false, nil
		}
		// Fill in an attachment that was still pending when first delivered.
		it, err := d.getItemFresh(ctx, whatsappInboxPK, sk)
		if err != nil {
			return false, err
		}
		var old WhatsAppMessage
		if err := json.Unmarshal([]byte(it.Data), &old); err != nil {
			return false, err
		}
		if len(old.Attachments) > 0 {
			return false, nil
		}
		old.Attachments = m.Attachments
		data, err = encode(old)
		if err != nil {
			return false, err
		}
		av, err = attributevalue.MarshalMap(item{PK: whatsappInboxPK, SK: sk, Data: data, Type: "whatsapp_inbound"})
		if err != nil {
			return false, err
		}
		_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(d.table), Item: av,
			ConditionExpression:       aws.String("attribute_exists(PK) AND #d = :data"),
			ExpressionAttributeNames:  map[string]string{"#d": "Data"},
			ExpressionAttributeValues: map[string]types.AttributeValue{":data": &types.AttributeValueMemberS{Value: it.Data}},
		})
		if errors.As(err, &ccf) {
			return false, nil
		}
		return false, err
	}
	return err == nil, err
}

func (d *Dynamo) ListWhatsAppMessages(ctx context.Context) ([]WhatsAppMessage, error) {
	items, err := d.queryPKPrefix(ctx, whatsappInboxPK, "MSG#")
	if err != nil {
		return nil, err
	}
	out := make([]WhatsAppMessage, 0, len(items))
	for _, it := range items {
		var m WhatsAppMessage
		if err := json.Unmarshal([]byte(it.Data), &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (d *Dynamo) PutWhatsAppMissed(ctx context.Context, m WhatsAppMissed) error {
	data, err := encode(m)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: whatsappMissedPK, SK: "MISSED#" + m.ID, Data: data, Type: "whatsapp_missed"})
}

func (d *Dynamo) ListWhatsAppMissed(ctx context.Context) ([]WhatsAppMissed, error) {
	items, err := d.queryPKPrefix(ctx, whatsappMissedPK, "MISSED#")
	if err != nil {
		return nil, err
	}
	out := make([]WhatsAppMissed, 0, len(items))
	for _, it := range items {
		var m WhatsAppMissed
		if err := json.Unmarshal([]byte(it.Data), &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (m *Memory) PutWhatsAppMessage(_ context.Context, msg WhatsAppMessage) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.whatsappInbox == nil {
		m.whatsappInbox = map[string]WhatsAppMessage{}
	}
	if old, ok := m.whatsappInbox[msg.MessageID]; ok {
		if len(old.Attachments) == 0 && len(msg.Attachments) > 0 {
			old.Attachments = msg.Attachments
			m.whatsappInbox[msg.MessageID] = old
		}
		return false, nil
	}
	m.whatsappInbox[msg.MessageID] = msg
	return true, nil
}

func (m *Memory) ListWhatsAppMessages(context.Context) ([]WhatsAppMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]WhatsAppMessage, 0, len(m.whatsappInbox))
	for _, v := range m.whatsappInbox {
		out = append(out, v)
	}
	return out, nil
}

func (m *Memory) PutWhatsAppMissed(_ context.Context, msg WhatsAppMissed) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.whatsappMissed == nil {
		m.whatsappMissed = map[string]WhatsAppMissed{}
	}
	m.whatsappMissed[msg.ID] = msg
	return nil
}

func (m *Memory) ListWhatsAppMissed(context.Context) ([]WhatsAppMissed, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]WhatsAppMissed, 0, len(m.whatsappMissed))
	for _, v := range m.whatsappMissed {
		out = append(out, v)
	}
	return out, nil
}
