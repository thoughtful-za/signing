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

// Account state for "Disable my account".
//
// The disabled flag lives in its own item (USER#<id> / ACCOUNT) instead of the
// user profile. Many handlers load a user, change one field and write the whole
// profile back (profile edits, verification, recovery codes). If one of those
// started before a disable and finished after it, writing the profile would
// silently switch the account back on. A separate item cannot be overwritten
// that way.

// AccountState is the disable/re-enable state of one user. No record means active.
type AccountState struct {
	UserID   string `json:"userId"`
	Disabled bool   `json:"disabled"`
	// DisabledAt is when the account was last disabled.
	DisabledAt time.Time `json:"disabledAt,omitempty"`
	// EnabledAt is when the account was last turned back on.
	EnabledAt time.Time `json:"enabledAt,omitempty"`
	// SessionsInvalidBefore: sessions created before this instant are refused,
	// even if a session revocation was missed or a sign-in raced the disable.
	SessionsInvalidBefore time.Time `json:"sessionsInvalidBefore,omitempty"`
	Rev                   int64     `json:"rev,omitempty"`
}

// ReenableLink is a single-use emailed link that lets the owner turn a disabled
// account back on. Only the SHA-256 of the token is stored.
type ReenableLink struct {
	TokenHash string    `json:"-"`
	UserID    string    `json:"userId"`
	Used      bool      `json:"used"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
}

// AdminGuard serialises changes that could remove the last active Admin of a
// business (account disable, and later role/pause/remove changes if wired in).
type AdminGuard struct {
	BusinessID string `json:"businessId"`
	Rev        int64  `json:"rev"`
}

// AccountStateStore is implemented by both Memory and Dynamo.
type AccountStateStore interface {
	GetAccountState(ctx context.Context, userID string) (AccountState, error)
	// CompareAndSwapAccountState writes next only if the stored Rev equals
	// expectRev. expectRev 0 with no stored record creates it. Returns false
	// when another writer won.
	CompareAndSwapAccountState(ctx context.Context, next AccountState, expectRev int64) (bool, error)

	PutReenableLink(ctx context.Context, l ReenableLink) error
	GetReenableLink(ctx context.Context, tokenHash string) (ReenableLink, error)
	// ConsumeReenableLink marks the link used if it is still unused.
	ConsumeReenableLink(ctx context.Context, tokenHash string) (bool, error)

	GetAdminGuard(ctx context.Context, businessID string) (AdminGuard, error)
	// CompareAndSwapAdminGuard bumps the guard revision if it still equals expectRev.
	CompareAndSwapAdminGuard(ctx context.Context, businessID string, expectRev int64) (bool, error)
}

func accountStateKey(userID string) (string, string) { return "USER#" + userID, "ACCOUNT" }

func revAttr(rev int64) types.AttributeValue {
	return &types.AttributeValueMemberN{Value: strconv.FormatInt(rev, 10)}
}

func isCondFail(err error) bool {
	var ccf *types.ConditionalCheckFailedException
	return errors.As(err, &ccf)
}

// casRevPut writes it with a Rev attribute, conditional on the previous revision.
func (d *Dynamo) casRevPut(ctx context.Context, it item, nextRev, expectRev int64) (bool, error) {
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return false, err
	}
	av["Rev"] = revAttr(nextRev)
	in := &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av}
	if expectRev == 0 {
		in.ConditionExpression = aws.String("attribute_not_exists(PK)")
	} else {
		in.ConditionExpression = aws.String("Rev = :rev")
		in.ExpressionAttributeValues = map[string]types.AttributeValue{":rev": revAttr(expectRev)}
	}
	_, err = d.client.PutItem(ctx, in)
	if isCondFail(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (d *Dynamo) GetAccountState(ctx context.Context, userID string) (AccountState, error) {
	pk, sk := accountStateKey(userID)
	it, err := d.getItem(ctx, pk, sk)
	if err == ErrNotFound {
		return AccountState{UserID: userID}, nil
	}
	if err != nil {
		return AccountState{}, err
	}
	var st AccountState
	if err := json.Unmarshal([]byte(it.Data), &st); err != nil {
		return AccountState{}, err
	}
	st.UserID = userID
	return st, nil
}

func (d *Dynamo) CompareAndSwapAccountState(ctx context.Context, next AccountState, expectRev int64) (bool, error) {
	next.Rev = expectRev + 1
	data, err := encode(next)
	if err != nil {
		return false, err
	}
	pk, sk := accountStateKey(next.UserID)
	return d.casRevPut(ctx, item{PK: pk, SK: sk, Data: data, Type: "account-state"}, next.Rev, expectRev)
}

func (d *Dynamo) PutReenableLink(ctx context.Context, l ReenableLink) error {
	if l.TokenHash == "" {
		return errors.New("re-enable token hash is required")
	}
	data, err := encodeReenableLink(l)
	if err != nil {
		return err
	}
	av, err := attributevalue.MarshalMap(item{PK: "REENABLE#" + l.TokenHash, SK: "META", TTL: ttlUnix(l.ExpiresAt.Add(24 * time.Hour)), Data: data, Type: "reenable"})
	if err != nil {
		return err
	}
	if l.Used {
		av["UsedFlag"] = &types.AttributeValueMemberBOOL{Value: true}
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av})
	return err
}

func (d *Dynamo) GetReenableLink(ctx context.Context, tokenHash string) (ReenableLink, error) {
	it, err := d.getItem(ctx, "REENABLE#"+tokenHash, "META")
	if err != nil {
		return ReenableLink{}, err
	}
	return decodeReenableLink(it.Data, tokenHash)
}

func (d *Dynamo) ConsumeReenableLink(ctx context.Context, tokenHash string) (bool, error) {
	l, err := d.GetReenableLink(ctx, tokenHash)
	if err != nil {
		return false, err
	}
	if l.Used {
		return false, nil
	}
	l.Used = true
	data, err := encodeReenableLink(l)
	if err != nil {
		return false, err
	}
	av, err := attributevalue.MarshalMap(item{PK: "REENABLE#" + tokenHash, SK: "META", TTL: ttlUnix(l.ExpiresAt.Add(24 * time.Hour)), Data: data, Type: "reenable"})
	if err != nil {
		return false, err
	}
	av["UsedFlag"] = &types.AttributeValueMemberBOOL{Value: true}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(d.table),
		Item:                av,
		ConditionExpression: aws.String("attribute_exists(PK) AND attribute_not_exists(UsedFlag)"),
	})
	if isCondFail(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (d *Dynamo) GetAdminGuard(ctx context.Context, businessID string) (AdminGuard, error) {
	it, err := d.getItem(ctx, "BIZ#"+businessID, "ADMINGUARD")
	if err == ErrNotFound {
		return AdminGuard{BusinessID: businessID}, nil
	}
	if err != nil {
		return AdminGuard{}, err
	}
	var g AdminGuard
	if err := json.Unmarshal([]byte(it.Data), &g); err != nil {
		return AdminGuard{}, err
	}
	g.BusinessID = businessID
	return g, nil
}

func (d *Dynamo) CompareAndSwapAdminGuard(ctx context.Context, businessID string, expectRev int64) (bool, error) {
	next := AdminGuard{BusinessID: businessID, Rev: expectRev + 1}
	data, err := encode(next)
	if err != nil {
		return false, err
	}
	return d.casRevPut(ctx, item{PK: "BIZ#" + businessID, SK: "ADMINGUARD", Data: data, Type: "admin-guard"}, next.Rev, expectRev)
}

type reenableStorage struct {
	ReenableLink
	TokenHash string `json:"tokenHash,omitempty"`
}

func encodeReenableLink(l ReenableLink) (string, error) {
	b, err := json.Marshal(reenableStorage{ReenableLink: l, TokenHash: l.TokenHash})
	return string(b), err
}

func decodeReenableLink(data, tokenHash string) (ReenableLink, error) {
	var st reenableStorage
	if err := json.Unmarshal([]byte(data), &st); err != nil {
		return ReenableLink{}, err
	}
	l := st.ReenableLink
	l.TokenHash = st.TokenHash
	if l.TokenHash == "" {
		l.TokenHash = tokenHash
	}
	return l, nil
}
