package store

import (
	"context"
	"errors"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// Dynamo is the single-table DynamoDB implementation of Store.
type Dynamo struct {
	client *dynamodb.Client
	table  string
	blobs  *Memory // document bytes live in S3; this fallback is unused in AWS mode
	s3get  func(ctx context.Context, key string) (Blob, error)
	s3put  func(ctx context.Context, b Blob) error
	s3del  func(ctx context.Context, key string) error
}

type item struct {
	PK     string `dynamodbav:"PK"`
	SK     string `dynamodbav:"SK"`
	GSI1PK string `dynamodbav:"GSI1PK,omitempty"`
	GSI1SK string `dynamodbav:"GSI1SK,omitempty"`
	GSI2PK string `dynamodbav:"GSI2PK,omitempty"`
	GSI2SK string `dynamodbav:"GSI2SK,omitempty"`
	GSI3PK string `dynamodbav:"GSI3PK,omitempty"`
	GSI3SK string `dynamodbav:"GSI3SK,omitempty"`
	TTL    int64  `dynamodbav:"TTL,omitempty"`
	Data   string `dynamodbav:"Data"`
	Type   string `dynamodbav:"Type"`
}

func NewDynamo(client *dynamodb.Client, table string) *Dynamo {
	return &Dynamo{client: client, table: table, blobs: NewMemory()}
}

func (d *Dynamo) WithBlobs(put func(context.Context, Blob) error, get func(context.Context, string) (Blob, error), del func(context.Context, string) error) {
	d.s3put, d.s3get, d.s3del = put, get, del
}

func (d *Dynamo) put(ctx context.Context, it item) error {
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av})
	return err
}

func (d *Dynamo) get(ctx context.Context, pk, sk string, dest any) error {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"PK": &types.AttributeValueMemberS{Value: pk},
			"SK": &types.AttributeValueMemberS{Value: sk},
		},
	})
	if err != nil {
		return err
	}
	if out.Item == nil {
		return ErrNotFound
	}
	var it item
	if err := attributevalue.UnmarshalMap(out.Item, &it); err != nil {
		return err
	}
	return json.Unmarshal([]byte(it.Data), dest)
}

func (d *Dynamo) queryPK(ctx context.Context, pk string) ([]item, error) {
	out, err := d.client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(d.table),
		KeyConditionExpression: aws.String("PK = :pk"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk": &types.AttributeValueMemberS{Value: pk},
		},
	})
	if err != nil {
		return nil, err
	}
	var items []item
	if err := attributevalue.UnmarshalListOfMaps(out.Items, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (d *Dynamo) queryGSI(ctx context.Context, index, pkName, pk string) ([]item, error) {
	out, err := d.client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(d.table),
		IndexName:              aws.String(index),
		KeyConditionExpression: aws.String(pkName + " = :pk"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk": &types.AttributeValueMemberS{Value: pk},
		},
	})
	if err != nil {
		return nil, err
	}
	var items []item
	if err := attributevalue.UnmarshalListOfMaps(out.Items, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func encode(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

func ttlUnix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func (d *Dynamo) PutUser(ctx context.Context, u User) error {
	data, err := encode(u)
	if err != nil {
		return err
	}
	if err := d.put(ctx, item{PK: "USER#" + u.ID, SK: "PROFILE", GSI1PK: "EMAIL#" + u.Email, GSI1SK: "USER#" + u.ID, Data: data, Type: "user"}); err != nil {
		return err
	}
	return d.put(ctx, item{PK: "EMAIL#" + u.Email, SK: "USER#" + u.ID, Data: data, Type: "user-email"})
}

func (d *Dynamo) GetUser(ctx context.Context, id string) (User, error) {
	var u User
	err := d.get(ctx, "USER#"+id, "PROFILE", &u)
	return u, err
}

func (d *Dynamo) GetUserByEmail(ctx context.Context, email string) (User, error) {
	items, err := d.queryGSI(ctx, "GSI1", "GSI1PK", "EMAIL#"+email)
	if err != nil {
		return User{}, err
	}
	if len(items) == 0 {
		return User{}, ErrNotFound
	}
	var u User
	if err := json.Unmarshal([]byte(items[0].Data), &u); err != nil {
		return User{}, err
	}
	return u, nil
}

func (d *Dynamo) PutSession(ctx context.Context, s Session) error {
	data, err := encode(s)
	if err != nil {
		return err
	}
	it := item{PK: "SESSION#" + s.ID, SK: "META", GSI1PK: "USERSESS#" + s.UserID, GSI1SK: "SESSION#" + s.ID, GSI2PK: "FAMILY#" + s.FamilyID, GSI2SK: "SESSION#" + s.ID, Data: data, Type: "session"}
	if err := d.put(ctx, it); err != nil {
		return err
	}
	if s.AccessHash != "" {
		if err := d.put(ctx, item{PK: "ACCESS#" + s.AccessHash, SK: "META", Data: data, Type: "session-access"}); err != nil {
			return err
		}
	}
	if s.RefreshHash != "" {
		if err := d.put(ctx, item{PK: "REFRESH#" + s.RefreshHash, SK: "META", Data: data, Type: "session-refresh"}); err != nil {
			return err
		}
	}
	if s.PrevRefreshHash != "" {
		if err := d.put(ctx, item{PK: "PREVREFRESH#" + s.PrevRefreshHash, SK: "META", Data: data, Type: "session-prev"}); err != nil {
			return err
		}
	}
	return nil
}

func (d *Dynamo) GetSession(ctx context.Context, id string) (Session, error) {
	var s Session
	err := d.get(ctx, "SESSION#"+id, "META", &s)
	return s, err
}

func (d *Dynamo) GetSessionByAccessHash(ctx context.Context, hash string) (Session, error) {
	var s Session
	err := d.get(ctx, "ACCESS#"+hash, "META", &s)
	return s, err
}

func (d *Dynamo) GetSessionByRefreshHash(ctx context.Context, hash string) (Session, error) {
	var s Session
	err := d.get(ctx, "REFRESH#"+hash, "META", &s)
	return s, err
}

func (d *Dynamo) GetSessionByPrevRefreshHash(ctx context.Context, hash string) (Session, error) {
	var s Session
	err := d.get(ctx, "PREVREFRESH#"+hash, "META", &s)
	return s, err
}

func (d *Dynamo) ListSessionsByUser(ctx context.Context, userID string) ([]Session, error) {
	items, err := d.queryGSI(ctx, "GSI1", "GSI1PK", "USERSESS#"+userID)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, it := range items {
		var s Session
		if err := json.Unmarshal([]byte(it.Data), &s); err != nil {
			return nil, err
		}
		if !s.Revoked {
			out = append(out, s)
		}
	}
	return out, nil
}

func (d *Dynamo) RevokeSessionFamily(ctx context.Context, familyID string) error {
	// Family membership is stored on each session; scan via user sessions is done by callers
	// after lookup. We mark by querying GSI2 if present. For correctness we store FAMILY index.
	items, err := d.queryGSI(ctx, "GSI2", "GSI2PK", "FAMILY#"+familyID)
	if err != nil {
		return err
	}
	for _, it := range items {
		var s Session
		if err := json.Unmarshal([]byte(it.Data), &s); err != nil {
			return err
		}
		s.Revoked = true
		if err := d.PutSession(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

func (d *Dynamo) PutOTP(ctx context.Context, o OTP) error {
	data, err := encode(o)
	if err != nil {
		return err
	}
	it := item{PK: "OTP#" + o.Purpose + "#" + o.Target, SK: "META", TTL: ttlUnix(o.ExpiresAt), Data: data, Type: "otp"}
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return err
	}
	if o.Rev != 0 {
		av["Rev"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(o.Rev, 10)}
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av})
	return err
}

// GetOTP reads the code record strongly consistently, so a verify that follows a
// send or resend never sees the previous record.
func (d *Dynamo) GetOTP(ctx context.Context, purpose, target string) (OTP, error) {
	var o OTP
	err := d.getConsistent(ctx, "OTP#"+purpose+"#"+target, "META", &o)
	return o, err
}

func (d *Dynamo) getConsistent(ctx context.Context, pk, sk string, dest any) error {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(d.table),
		ConsistentRead: aws.Bool(true),
		Key: map[string]types.AttributeValue{
			"PK": &types.AttributeValueMemberS{Value: pk},
			"SK": &types.AttributeValueMemberS{Value: sk},
		},
	})
	if err != nil {
		return err
	}
	if out.Item == nil {
		return ErrNotFound
	}
	var it item
	if err := attributevalue.UnmarshalMap(out.Item, &it); err != nil {
		return err
	}
	return json.Unmarshal([]byte(it.Data), dest)
}

func (d *Dynamo) CompareAndSwapOTP(ctx context.Context, next OTP, expectRev int64, exists bool) (bool, error) {
	data, err := encode(next)
	if err != nil {
		return false, err
	}
	it := item{PK: "OTP#" + next.Purpose + "#" + next.Target, SK: "META", TTL: ttlUnix(next.ExpiresAt), Data: data, Type: "otp"}
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		return false, err
	}
	av["Rev"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(next.Rev, 10)}
	in := &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: av}
	switch {
	case !exists:
		in.ConditionExpression = aws.String("attribute_not_exists(PK)")
	case expectRev == 0:
		// Records written before revisions existed have no Rev attribute.
		in.ConditionExpression = aws.String("attribute_exists(PK) AND attribute_not_exists(Rev)")
	default:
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

func (d *Dynamo) PutMagic(ctx context.Context, m MagicLink) error {
	data, err := encode(m)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "MAGIC#" + m.TokenHash, SK: "META", TTL: ttlUnix(m.ExpiresAt), Data: data, Type: "magic"})
}

func (d *Dynamo) GetMagic(ctx context.Context, tokenHash string) (MagicLink, error) {
	var m MagicLink
	err := d.get(ctx, "MAGIC#"+tokenHash, "META", &m)
	return m, err
}

func (d *Dynamo) IncrRate(ctx context.Context, key string, window time.Duration, limit int) (int, error) {
	pk := "RL#" + key
	now := time.Now().UTC()
	var b RateBucket
	err := d.get(ctx, pk, "META", &b)
	if err != nil && err != ErrNotFound {
		return 0, err
	}
	if err == ErrNotFound || now.After(b.ExpiresAt) {
		b = RateBucket{Key: key, Count: 0, ExpiresAt: now.Add(window)}
	}
	b.Count++
	data, err := encode(b)
	if err != nil {
		return 0, err
	}
	if err := d.put(ctx, item{PK: pk, SK: "META", TTL: ttlUnix(b.ExpiresAt), Data: data, Type: "rate"}); err != nil {
		return 0, err
	}
	if b.Count > limit {
		return b.Count, ErrConflict
	}
	return b.Count, nil
}

func (d *Dynamo) PutBusiness(ctx context.Context, b Business) error {
	data, err := encode(b)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + b.ID, SK: "META", Data: data, Type: "business"})
}

func (d *Dynamo) GetBusiness(ctx context.Context, id string) (Business, error) {
	var b Business
	err := d.get(ctx, "BIZ#"+id, "META", &b)
	return b, err
}

func (d *Dynamo) ListBusinessesForUser(ctx context.Context, userID string) ([]Business, error) {
	mems, err := d.ListMemberships(ctx, userID)
	if err != nil {
		return nil, err
	}
	var out []Business
	for _, m := range mems {
		if m.Status == MemberRemoved {
			continue
		}
		b, err := d.GetBusiness(ctx, m.BusinessID)
		if err == nil {
			out = append(out, b)
		}
	}
	return out, nil
}

func (d *Dynamo) PutMember(ctx context.Context, m Member) error {
	data, err := encode(m)
	if err != nil {
		return err
	}
	return d.put(ctx, item{
		PK: "BIZ#" + m.BusinessID, SK: "MEMBER#" + m.UserID,
		GSI1PK: "USER#" + m.UserID, GSI1SK: "BIZ#" + m.BusinessID,
		GSI2PK: "BIZ#" + m.BusinessID + "#TITLE#" + m.Title, GSI2SK: "MEMBER#" + m.UserID,
		Data: data, Type: "member",
	})
}

func (d *Dynamo) GetMember(ctx context.Context, businessID, userID string) (Member, error) {
	var m Member
	err := d.get(ctx, "BIZ#"+businessID, "MEMBER#"+userID, &m)
	return m, err
}

func (d *Dynamo) ListMembers(ctx context.Context, businessID string) ([]Member, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	var out []Member
	for _, it := range items {
		if it.Type != "member" {
			continue
		}
		var m Member
		if err := json.Unmarshal([]byte(it.Data), &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (d *Dynamo) ListMemberships(ctx context.Context, userID string) ([]Member, error) {
	items, err := d.queryGSI(ctx, "GSI1", "GSI1PK", "USER#"+userID)
	if err != nil {
		return nil, err
	}
	var out []Member
	for _, it := range items {
		if it.Type != "member" {
			continue
		}
		var m Member
		if err := json.Unmarshal([]byte(it.Data), &m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (d *Dynamo) PutInvite(ctx context.Context, inv Invite) error {
	data, err := encode(inv)
	if err != nil {
		return err
	}
	if err := d.put(ctx, item{PK: "BIZ#" + inv.BusinessID, SK: "INVITE#" + inv.ID, GSI3PK: "INVITEID#" + inv.ID, GSI3SK: "META", TTL: ttlUnix(inv.ExpiresAt), Data: data, Type: "invite"}); err != nil {
		return err
	}
	return d.put(ctx, item{PK: "INVITETOK#" + inv.TokenHash, SK: "META", GSI1PK: "INVITETOK#" + inv.TokenHash, GSI1SK: "META", TTL: ttlUnix(inv.ExpiresAt), Data: data, Type: "invite-tok"})
}

func (d *Dynamo) GetInvite(ctx context.Context, id string) (Invite, error) {
	// Invites are listed per business; ID lookup uses GSI3 stored as INVITEID.
	items, err := d.queryGSI(ctx, "GSI3", "GSI3PK", "INVITEID#"+id)
	if err != nil {
		return Invite{}, err
	}
	if len(items) == 0 {
		return Invite{}, ErrNotFound
	}
	var inv Invite
	err = json.Unmarshal([]byte(items[0].Data), &inv)
	return inv, err
}

func (d *Dynamo) GetInviteByTokenHash(ctx context.Context, hash string) (Invite, error) {
	var inv Invite
	err := d.get(ctx, "INVITETOK#"+hash, "META", &inv)
	return inv, err
}

func (d *Dynamo) ListInvites(ctx context.Context, businessID string) ([]Invite, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	var out []Invite
	for _, it := range items {
		if it.Type != "invite" {
			continue
		}
		var inv Invite
		if err := json.Unmarshal([]byte(it.Data), &inv); err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, nil
}

func (d *Dynamo) PutSpecimen(ctx context.Context, s Specimen) error {
	data, err := encode(s)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + s.BusinessID, SK: "SPECIMEN#" + s.UserID, Data: data, Type: "specimen"})
}

func (d *Dynamo) GetSpecimen(ctx context.Context, businessID, userID string) (Specimen, error) {
	var s Specimen
	err := d.get(ctx, "BIZ#"+businessID, "SPECIMEN#"+userID, &s)
	return s, err
}

func (d *Dynamo) PutSpecimenVersion(ctx context.Context, v SpecimenVersion) error {
	data, err := encode(v)
	if err != nil {
		return err
	}
	sk := fmt.Sprintf("SPECVER#%s#%06d#%d", v.UserID, v.Version, v.CreatedAt.UnixNano())
	return d.put(ctx, item{PK: "BIZ#" + v.BusinessID, SK: sk, Data: data, Type: "specimen-version"})
}

func (d *Dynamo) ListSpecimenVersions(ctx context.Context, businessID, userID string) ([]SpecimenVersion, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	prefix := "SPECVER#" + userID + "#"
	var out []SpecimenVersion
	for _, it := range items {
		if it.Type != "specimen-version" {
			continue
		}
		if len(it.SK) < len(prefix) || it.SK[:len(prefix)] != prefix {
			continue
		}
		var v SpecimenVersion
		if err := json.Unmarshal([]byte(it.Data), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (d *Dynamo) PutTemplate(ctx context.Context, t Template) error {
	data, err := encode(t)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + t.BusinessID, SK: "TEMPLATE#" + t.ID, Data: data, Type: "template"})
}

func (d *Dynamo) GetTemplate(ctx context.Context, businessID, id string) (Template, error) {
	var t Template
	err := d.get(ctx, "BIZ#"+businessID, "TEMPLATE#"+id, &t)
	return t, err
}

func (d *Dynamo) ListTemplates(ctx context.Context, businessID string) ([]Template, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	var out []Template
	for _, it := range items {
		if it.Type != "template" {
			continue
		}
		var t Template
		if err := json.Unmarshal([]byte(it.Data), &t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (d *Dynamo) PutPackage(ctx context.Context, p Package) error {
	data, err := encode(p)
	if err != nil {
		return err
	}
	it := item{
		PK: "BIZ#" + p.BusinessID, SK: "PKG#" + p.ID,
		GSI2PK: "BIZ#" + p.BusinessID + "#STATUS#" + p.Status, GSI2SK: "UPDATED#" + p.UpdatedAt.UTC().Format(time.RFC3339Nano),
		Data: data, Type: "package",
	}
	if err := d.put(ctx, it); err != nil {
		return err
	}
	if p.ShortCode != "" {
		return d.put(ctx, item{PK: "CODE#" + p.ShortCode, SK: "META", GSI3PK: "CODE#" + p.ShortCode, GSI3SK: "META", Data: data, Type: "package-code"})
	}
	return nil
}

func (d *Dynamo) GetPackage(ctx context.Context, businessID, id string) (Package, error) {
	var p Package
	err := d.get(ctx, "BIZ#"+businessID, "PKG#"+id, &p)
	return p, err
}

func (d *Dynamo) GetPackageByCode(ctx context.Context, code string) (Package, error) {
	var p Package
	err := d.get(ctx, "CODE#"+code, "META", &p)
	return p, err
}

func (d *Dynamo) ListPackages(ctx context.Context, businessID string) ([]Package, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	var out []Package
	for _, it := range items {
		if it.Type != "package" {
			continue
		}
		var p Package
		if err := json.Unmarshal([]byte(it.Data), &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (d *Dynamo) AppendAudit(ctx context.Context, e AuditEvent) error {
	data, err := encode(e)
	if err != nil {
		return err
	}
	av, err := attributevalue.MarshalMap(item{
		PK: "PKG#" + e.PackageID, SK: "EVT#" + e.CreatedAt.UTC().Format(time.RFC3339Nano) + "#" + e.ID,
		Data: data, Type: "audit",
	})
	if err != nil {
		return err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(d.table),
		Item:                av,
		ConditionExpression: aws.String("attribute_not_exists(PK) AND attribute_not_exists(SK)"),
	})
	if err != nil {
		return ErrAuditImmutable
	}
	return nil
}

func (d *Dynamo) ListAudit(ctx context.Context, packageID string) ([]AuditEvent, error) {
	items, err := d.queryPK(ctx, "PKG#"+packageID)
	if err != nil {
		return nil, err
	}
	var out []AuditEvent
	for _, it := range items {
		if it.Type != "audit" {
			continue
		}
		var e AuditEvent
		if err := json.Unmarshal([]byte(it.Data), &e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func (d *Dynamo) LastAudit(ctx context.Context, packageID string) (AuditEvent, error) {
	list, err := d.ListAudit(ctx, packageID)
	if err != nil {
		return AuditEvent{}, err
	}
	if len(list) == 0 {
		return AuditEvent{}, ErrNotFound
	}
	return list[len(list)-1], nil
}

func (d *Dynamo) PutAPIKey(ctx context.Context, k APIKey) error {
	data, err := encode(k)
	if err != nil {
		return err
	}
	if err := d.put(ctx, item{PK: "BIZ#" + k.BusinessID, SK: "APIKEY#" + k.ID, Data: data, Type: "apikey"}); err != nil {
		return err
	}
	return d.put(ctx, item{PK: "APIHASH#" + k.Hash, SK: "META", GSI1PK: "APIHASH#" + k.Hash, GSI1SK: "META", Data: data, Type: "apikey-hash"})
}

func (d *Dynamo) GetAPIKeyByHash(ctx context.Context, hash string) (APIKey, error) {
	var k APIKey
	err := d.get(ctx, "APIHASH#"+hash, "META", &k)
	return k, err
}

func (d *Dynamo) ListAPIKeys(ctx context.Context, businessID string) ([]APIKey, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	var out []APIKey
	for _, it := range items {
		if it.Type != "apikey" {
			continue
		}
		var k APIKey
		if err := json.Unmarshal([]byte(it.Data), &k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, nil
}

func (d *Dynamo) PutWebhook(ctx context.Context, w Webhook) error {
	data, err := encode(w)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + w.BusinessID, SK: "WEBHOOK#" + w.ID, Data: data, Type: "webhook"})
}

func (d *Dynamo) ListWebhooks(ctx context.Context, businessID string) ([]Webhook, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	var out []Webhook
	for _, it := range items {
		if it.Type != "webhook" {
			continue
		}
		var w Webhook
		if err := json.Unmarshal([]byte(it.Data), &w); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

func (d *Dynamo) GetWebhook(ctx context.Context, businessID, id string) (Webhook, error) {
	var w Webhook
	err := d.get(ctx, "BIZ#"+businessID, "WEBHOOK#"+id, &w)
	return w, err
}

func (d *Dynamo) DeleteWebhook(ctx context.Context, businessID, id string) error {
	_, err := d.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"PK": &types.AttributeValueMemberS{Value: "BIZ#" + businessID},
			"SK": &types.AttributeValueMemberS{Value: "WEBHOOK#" + id},
		},
	})
	return err
}

func (d *Dynamo) PutTitleAlert(ctx context.Context, a TitleAlert) error {
	data, err := encode(a)
	if err != nil {
		return err
	}
	sk := "ALERT#" + a.CreatedAt.UTC().Format(time.RFC3339Nano) + "#" + a.TemplateID
	return d.put(ctx, item{PK: "BIZ#" + a.BusinessID, SK: sk, Data: data, Type: "alert"})
}

func (d *Dynamo) ListTitleAlerts(ctx context.Context, businessID string) ([]TitleAlert, error) {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return nil, err
	}
	var out []TitleAlert
	for _, it := range items {
		if it.Type != "alert" {
			continue
		}
		var a TitleAlert
		if err := json.Unmarshal([]byte(it.Data), &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (d *Dynamo) ClearTitleAlerts(ctx context.Context, businessID string) error {
	items, err := d.queryPK(ctx, "BIZ#"+businessID)
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.Type != "alert" {
			continue
		}
		_, err := d.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
			TableName: aws.String(d.table),
			Key: map[string]types.AttributeValue{
				"PK": &types.AttributeValueMemberS{Value: it.PK},
				"SK": &types.AttributeValueMemberS{Value: it.SK},
			},
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (d *Dynamo) PutBlob(ctx context.Context, b Blob) error {
	if d.s3put != nil {
		return d.s3put(ctx, b)
	}
	return d.blobs.PutBlob(ctx, b)
}

func (d *Dynamo) GetBlob(ctx context.Context, key string) (Blob, error) {
	if d.s3get != nil {
		return d.s3get(ctx, key)
	}
	return d.blobs.GetBlob(ctx, key)
}

func (d *Dynamo) DeleteBlob(ctx context.Context, key string) error {
	if d.s3del != nil {
		return d.s3del(ctx, key)
	}
	return d.blobs.DeleteBlob(ctx, key)
}

// Keep strconv imported if TTL formatting needs it in future expansions.
var _ = strconv.Itoa
