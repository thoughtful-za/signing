package store

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// TitleAlertNotice remembers one title problem (template + title + kind) so
// Admins are emailed once per new problem, not on every refresh.
type TitleAlertNotice struct {
	Open bool `json:"open"`
	// NotifiedAt is when Admins were last emailed about this problem. For
	// problems that were already open before notices existed it is the time the
	// notice was first recorded.
	NotifiedAt time.Time `json:"notifiedAt"`
	Emailed    bool      `json:"emailed"`
}

// TitleAlertState is the per-business record of title problem notices.
type TitleAlertState struct {
	BusinessID string                      `json:"businessId"`
	Rev        int64                       `json:"rev"`
	Notices    map[string]TitleAlertNotice `json:"notices"`
}

func titleAlertStateSK() string { return "ALERTSTATE" }

// GetTitleAlertState returns the notice record. found is false when none exists yet.
func (d *Dynamo) GetTitleAlertState(ctx context.Context, businessID string) (TitleAlertState, bool, error) {
	it, err := d.getItem(ctx, "BIZ#"+businessID, titleAlertStateSK())
	if errors.Is(err, ErrNotFound) {
		return TitleAlertState{BusinessID: businessID, Notices: map[string]TitleAlertNotice{}}, false, nil
	}
	if err != nil {
		return TitleAlertState{}, false, err
	}
	var s TitleAlertState
	if err := json.Unmarshal([]byte(it.Data), &s); err != nil {
		return TitleAlertState{}, false, err
	}
	if s.Notices == nil {
		s.Notices = map[string]TitleAlertNotice{}
	}
	return s, true, nil
}

// CompareAndSwapTitleAlertState writes next only if the stored record still has
// revision expectRev. expectRev 0 with exists false means create only if absent.
func (d *Dynamo) CompareAndSwapTitleAlertState(ctx context.Context, next TitleAlertState, expectRev int64, exists bool) (bool, error) {
	data, err := encode(next)
	if err != nil {
		return false, err
	}
	it := item{PK: "BIZ#" + next.BusinessID, SK: titleAlertStateSK(), Data: data, Type: "alertstate"}
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return false, err
	}
	av["Rev"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(next.Rev, 10)}
	in := &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av}
	if !exists {
		in.ConditionExpression = aws.String("attribute_not_exists(PK)")
	} else {
		in.ConditionExpression = aws.String("Rev = :rev")
		in.ExpressionAttributeValues = map[string]types.AttributeValue{":rev": &types.AttributeValueMemberN{Value: strconv.FormatInt(expectRev, 10)}}
	}
	_, err = d.client.PutItem(ctx, in)
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (m *Memory) GetTitleAlertState(_ context.Context, businessID string) (TitleAlertState, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.alertStates[businessID]
	if !ok {
		return TitleAlertState{BusinessID: businessID, Notices: map[string]TitleAlertNotice{}}, false, nil
	}
	cp := TitleAlertState{BusinessID: s.BusinessID, Rev: s.Rev, Notices: map[string]TitleAlertNotice{}}
	for k, v := range s.Notices {
		cp.Notices[k] = v
	}
	return cp, true, nil
}

func (m *Memory) CompareAndSwapTitleAlertState(_ context.Context, next TitleAlertState, expectRev int64, exists bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.alertStates == nil {
		m.alertStates = map[string]TitleAlertState{}
	}
	cur, ok := m.alertStates[next.BusinessID]
	if !exists {
		if ok {
			return false, nil
		}
	} else if !ok || cur.Rev != expectRev {
		return false, nil
	}
	cp := TitleAlertState{BusinessID: next.BusinessID, Rev: next.Rev, Notices: map[string]TitleAlertNotice{}}
	for k, v := range next.Notices {
		cp.Notices[k] = v
	}
	m.alertStates[next.BusinessID] = cp
	return true, nil
}
