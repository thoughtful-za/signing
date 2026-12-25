package store

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

func TestDynamoRecordRoundTrip(t *testing.T) {
	u := User{ID: "u1", Email: "thandi@example.co.za", FullName: "Thandi Mokoena", Phone: "+27717772233"}
	data, err := encodeUser(u)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeUser(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Phone != "+27717772233" {
		t.Fatalf("phone %s", got.Phone)
	}
	p := Package{ID: "p1", BusinessID: "b1", ShortCode: "k7m9p2x4q8r3", Status: PkgSent, CreatedAt: time.Now().UTC()}
	data, err = encodePackage(p)
	if err != nil {
		t.Fatal(err)
	}
	pg, err := decodePackage(data)
	if err != nil {
		t.Fatal(err)
	}
	if pg.ShortCode != "k7m9p2x4q8r3" {
		t.Fatal(pg.ShortCode)
	}
}

func TestMemoryAuditAppendOnly(t *testing.T) {
	m := NewMemory()
	ev := AuditEvent{ID: "e1", PackageID: "p1", Action: "viewed", Name: "Thandi Mokoena"}
	if err := m.AppendAudit(t.Context(), ev); err != nil {
		t.Fatal(err)
	}
	if err := m.AppendAudit(t.Context(), ev); err == nil {
		t.Fatal("expected immutable audit")
	}
	list, err := m.ListAudit(t.Context(), "p1")
	if err != nil || len(list) != 1 || list[0].Name != "Thandi Mokoena" {
		t.Fatalf("%v %v", list, err)
	}
}

func TestDynamoHiddenFieldsRoundTrip(t *testing.T) {
	ctx := t.Context()
	fake := NewFakeDynamoClient()
	d := NewDynamoWithClient(fake, "test-table")
	now := time.Now().UTC().Truncate(time.Second)

	// User
	u := User{
		ID: "u1", FullName: "Thandi Mokoena", Email: "thandi@example.co.za", Phone: "+27717772233",
		EmailVerified: true, PhoneVerified: true,
		PasswordHash: "pw-hash-1", TOTPEnabled: true, TOTPSecretEnc: "totp-enc-1",
		RecoveryHashes: []string{"rec-1", "rec-2"}, CreatedAt: now, UpdatedAt: now,
	}
	if err := d.PutUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	gotU, err := d.GetUser(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if gotU.PasswordHash != "pw-hash-1" || gotU.TOTPSecretEnc != "totp-enc-1" || len(gotU.RecoveryHashes) != 2 || gotU.RecoveryHashes[1] != "rec-2" {
		t.Fatalf("user hidden fields lost: %+v", gotU)
	}
	gotByEmail, err := d.GetUserByEmail(ctx, "thandi@example.co.za")
	if err != nil || gotByEmail.PasswordHash != "pw-hash-1" || gotByEmail.TOTPSecretEnc != "totp-enc-1" {
		t.Fatalf("GetUserByEmail lost hidden fields: %+v %v", gotByEmail, err)
	}

	// Session
	sess := Session{
		ID: "s1", UserID: "u1", FamilyID: "f1",
		AccessHash: "acc-1", RefreshHash: "ref-1", PrevRefreshHash: "prev-1",
		Pending2FA: true, AccessExpires: now.Add(time.Hour), LastActive: now, CreatedAt: now,
	}
	if err := d.PutSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	for name, fn := range map[string]func() (Session, error){
		"GetSession":                  func() (Session, error) { return d.GetSession(ctx, "s1") },
		"GetSessionByAccessHash":      func() (Session, error) { return d.GetSessionByAccessHash(ctx, "acc-1") },
		"GetSessionByRefreshHash":     func() (Session, error) { return d.GetSessionByRefreshHash(ctx, "ref-1") },
		"GetSessionByPrevRefreshHash": func() (Session, error) { return d.GetSessionByPrevRefreshHash(ctx, "prev-1") },
	} {
		gotS, err := fn()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if gotS.AccessHash != "acc-1" || gotS.RefreshHash != "ref-1" || gotS.PrevRefreshHash != "prev-1" {
			t.Fatalf("%s lost hashes: %+v", name, gotS)
		}
	}

	// MagicLink
	ml := MagicLink{TokenHash: "magic-tok-1", UserID: "u1", ExpiresAt: now.Add(5 * time.Minute)}
	if err := d.PutMagic(ctx, ml); err != nil {
		t.Fatal(err)
	}
	gotML, err := d.GetMagic(ctx, "magic-tok-1")
	if err != nil || gotML.TokenHash != "magic-tok-1" || gotML.Used {
		t.Fatalf("magic link round trip: %+v %v", gotML, err)
	}
	gotML.Used = true
	if err := d.PutMagic(ctx, gotML); err != nil {
		t.Fatal(err)
	}
	gotML2, err := d.GetMagic(ctx, "magic-tok-1")
	if err != nil || !gotML2.Used {
		t.Fatalf("magic link single use failed: %+v %v", gotML2, err)
	}

	// Invite
	inv := Invite{ID: "i1", BusinessID: "b1", Email: "sipho@example.co.za", Role: RoleManager, TokenHash: "inv-tok-1", ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	if err := d.PutInvite(ctx, inv); err != nil {
		t.Fatal(err)
	}
	gotInv, err := d.GetInviteByTokenHash(ctx, "inv-tok-1")
	if err != nil || gotInv.TokenHash != "inv-tok-1" || gotInv.Accepted {
		t.Fatalf("invite round trip: %+v %v", gotInv, err)
	}
	gotInv.Accepted = true
	if err := d.PutInvite(ctx, gotInv); err != nil {
		t.Fatal(err)
	}
	gotInv2, err := d.GetInviteByTokenHash(ctx, "inv-tok-1")
	if err != nil || !gotInv2.Accepted {
		t.Fatalf("invite single use failed: %+v %v", gotInv2, err)
	}

	// Package
	pkg := Package{ID: "p1", BusinessID: "b1", ShortCode: "abc123def456", Status: PkgSent, PINProtected: true, PINHash: "pin-hash-1", CreatedAt: now, UpdatedAt: now}
	if err := d.PutPackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	gotPkg, err := d.GetPackageByCode(ctx, "abc123def456")
	if err != nil || gotPkg.PINHash != "pin-hash-1" || !gotPkg.PINProtected {
		t.Fatalf("package PINHash lost: %+v %v", gotPkg, err)
	}

	// APIKey
	key := APIKey{ID: "k1", BusinessID: "b1", Name: "ERP", Prefix: "12345678", Hash: "key-hash-1", Role: RoleAdmin, UserID: "u1", CreatedAt: now}
	if err := d.PutAPIKey(ctx, key); err != nil {
		t.Fatal(err)
	}
	keys, err := d.ListAPIKeys(ctx, "b1")
	if err != nil || len(keys) != 1 || keys[0].Hash != "key-hash-1" {
		t.Fatalf("ListAPIKeys lost hash: %+v %v", keys, err)
	}
	keys[0].Revoked = true
	if err := d.PutAPIKey(ctx, keys[0]); err != nil {
		t.Fatal(err)
	}
	gotKey, err := d.GetAPIKeyByHash(ctx, "key-hash-1")
	if err != nil || !gotKey.Revoked {
		t.Fatalf("revoked API key not reflected in GetAPIKeyByHash: %+v %v", gotKey, err)
	}

	// Webhook
	wh := Webhook{ID: "w1", BusinessID: "b1", URL: "https://example.co.za/hook", Secret: "wh-sec-1", Events: []string{"package.signed"}, CreatedAt: now}
	if err := d.PutWebhook(ctx, wh); err != nil {
		t.Fatal(err)
	}
	gotWH, err := d.GetWebhook(ctx, "b1", "w1")
	if err != nil || gotWH.Secret != "wh-sec-1" {
		t.Fatalf("webhook secret lost: %+v %v", gotWH, err)
	}
	whList, err := d.ListWebhooks(ctx, "b1")
	if err != nil || len(whList) != 1 || whList[0].Secret != "wh-sec-1" {
		t.Fatalf("ListWebhooks lost secret: %+v %v", whList, err)
	}

	// ConsistentRead must be used on all GetItem calls.
	if fake.GetCalls == 0 || fake.ConsistentGets != fake.GetCalls {
		t.Fatalf("expected all GetItem calls to use ConsistentRead, got %d/%d", fake.ConsistentGets, fake.GetCalls)
	}
}

func TestDynamoSessionRevocationAndRotation(t *testing.T) {
	ctx := t.Context()
	d := NewFakeDynamo()
	now := time.Now().UTC()

	s := Session{
		ID: "s1", UserID: "u1", FamilyID: "f1",
		AccessHash: "acc-old", RefreshHash: "ref-old",
		Pending2FA: true, AccessExpires: now.Add(time.Hour), LastActive: now, CreatedAt: now,
	}
	if err := d.PutSession(ctx, s); err != nil {
		t.Fatal(err)
	}

	// Complete2FA updates SESSION# and ACCESS# lookup immediately sees Pending2FA=false.
	s.Pending2FA = false
	if err := d.PutSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	got, err := d.GetSessionByAccessHash(ctx, "acc-old")
	if err != nil || got.Pending2FA {
		t.Fatalf("Complete2FA not visible via access hash: %+v %v", got, err)
	}

	// Rotate session: old access and old refresh must stop returning as active.
	s.PrevRefreshHash = s.RefreshHash
	s.RefreshHash = "ref-new"
	s.AccessHash = "acc-new"
	if err := d.PutSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	if _, err := d.GetSessionByAccessHash(ctx, "acc-old"); err != ErrNotFound {
		t.Fatalf("rotated-out access token should return ErrNotFound, got %v", err)
	}
	if _, err := d.GetSessionByRefreshHash(ctx, "ref-old"); err != ErrNotFound {
		t.Fatalf("rotated-out refresh token should return ErrNotFound, got %v", err)
	}
	prev, err := d.GetSessionByPrevRefreshHash(ctx, "ref-old")
	if err != nil || prev.ID != "s1" {
		t.Fatalf("prev refresh lookup failed: %+v %v", prev, err)
	}

	// RevokeSessionFamily must immediately revoke active access & refresh lookups.
	if err := d.RevokeSessionFamily(ctx, "f1"); err != nil {
		t.Fatal(err)
	}
	gotAcc, err := d.GetSessionByAccessHash(ctx, "acc-new")
	if err != nil || !gotAcc.Revoked {
		t.Fatalf("access token not revoked: %+v %v", gotAcc, err)
	}
	gotRef, err := d.GetSessionByRefreshHash(ctx, "ref-new")
	if err != nil || !gotRef.Revoked {
		t.Fatalf("refresh token not revoked: %+v %v", gotRef, err)
	}
	list, err := d.ListSessionsByUser(ctx, "u1")
	if err != nil || len(list) != 0 {
		t.Fatalf("revoked session still listed: %+v %v", list, err)
	}
}

func TestDynamoUserEmailChangeDeletesOldEmailRecord(t *testing.T) {
	ctx := t.Context()
	fake := NewFakeDynamoClient()
	d := NewDynamoWithClient(fake, "test-table")

	u := User{ID: "u1", FullName: "Thandi Mokoena", Email: "old@example.co.za", PasswordHash: "pw-1"}
	if err := d.PutUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	u.Email = "new@example.co.za"
	if err := d.PutUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.RawItem("EMAIL#old@example.co.za", "USER#u1"); ok {
		t.Fatal("stale EMAIL# item was left behind after email change")
	}
	if _, err := d.GetUserByEmail(ctx, "old@example.co.za"); err != ErrNotFound {
		t.Fatalf("old email should not resolve, got %v", err)
	}
	got, err := d.GetUserByEmail(ctx, "new@example.co.za")
	if err != nil || got.ID != "u1" || got.PasswordHash != "pw-1" {
		t.Fatalf("new email lookup failed: %+v %v", got, err)
	}
}

func TestDynamoLegacyRecordsStillLoad(t *testing.T) {
	ctx := t.Context()
	fake := NewFakeDynamoClient()
	d := NewDynamoWithClient(fake, "test-table")

	putLegacy := func(it item) {
		av, err := attributevalue.MarshalMap(it)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fake.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String("test-table"), Item: av}); err != nil {
			t.Fatal(err)
		}
	}

	// Pre-fix user (no passwordHash / totpSecretEnc / recoveryHashes in Data)
	putLegacy(item{PK: "USER#u-old", SK: "PROFILE", GSI1PK: "EMAIL#old@signing.co.za", GSI1SK: "USER#u-old", Data: `{"id":"u-old","email":"old@signing.co.za","emailVerified":true}`, Type: "user"})
	u, err := d.GetUser(ctx, "u-old")
	if err != nil || u.Email != "old@signing.co.za" || u.PasswordHash != "" {
		t.Fatalf("legacy user load: %+v %v", u, err)
	}
	// Pre-fix magic link (no tokenHash in Data) -> GetMagic restores TokenHash so re-save marks the right record Used.
	putLegacy(item{PK: "MAGIC#leg-hash", SK: "META", Data: `{"userId":"u-old","used":false,"expiresAt":"2099-01-01T00:00:00Z"}`, Type: "magic"})
	ml, err := d.GetMagic(ctx, "leg-hash")
	if err != nil || ml.TokenHash != "leg-hash" {
		t.Fatalf("legacy magic load: %+v %v", ml, err)
	}
	ml.Used = true
	if err := d.PutMagic(ctx, ml); err != nil {
		t.Fatal(err)
	}
	ml2, err := d.GetMagic(ctx, "leg-hash")
	if err != nil || !ml2.Used {
		t.Fatalf("legacy magic mark used failed: %+v %v", ml2, err)
	}
}

// TestGuardNoModelDropsHiddenFields fails if any model in models.go has a
// json:"-" field that is dropped by DynamoDB storage encoding, or if any
// json:"-" field leaks into standard json.Marshal output.
func TestGuardNoModelDropsHiddenFields(t *testing.T) {
	ctx := t.Context()
	d := NewFakeDynamo()
	now := time.Now().UTC().Truncate(time.Second)

	type caseDef struct {
		name      string
		model     any
		roundTrip func(any) (any, error)
	}

	cases := []caseDef{
		{
			name:  "User",
			model: User{ID: "u-g", Email: "g@example.co.za", FullName: "Guard User", CreatedAt: now, UpdatedAt: now},
			roundTrip: func(v any) (any, error) {
				if err := d.PutUser(ctx, v.(User)); err != nil {
					return nil, err
				}
				return d.GetUser(ctx, "u-g")
			},
		},
		{
			name:  "Session",
			model: Session{ID: "s-g", UserID: "u-g", FamilyID: "f-g", AccessExpires: now.Add(time.Hour), LastActive: now, CreatedAt: now},
			roundTrip: func(v any) (any, error) {
				if err := d.PutSession(ctx, v.(Session)); err != nil {
					return nil, err
				}
				return d.GetSession(ctx, "s-g")
			},
		},
		{
			name:  "MagicLink",
			model: MagicLink{UserID: "u-g", ExpiresAt: now.Add(time.Hour)},
			roundTrip: func(v any) (any, error) {
				ml := v.(MagicLink)
				if err := d.PutMagic(ctx, ml); err != nil {
					return nil, err
				}
				return d.GetMagic(ctx, ml.TokenHash)
			},
		},
		{
			name:  "Invite",
			model: Invite{ID: "i-g", BusinessID: "b-g", Email: "inv@example.co.za", Role: RoleClerk, ExpiresAt: now.Add(time.Hour), CreatedAt: now},
			roundTrip: func(v any) (any, error) {
				inv := v.(Invite)
				if err := d.PutInvite(ctx, inv); err != nil {
					return nil, err
				}
				return d.GetInvite(ctx, inv.ID)
			},
		},
		{
			name:  "Package",
			model: Package{ID: "p-g", BusinessID: "b-g", ShortCode: "code-guard-1", Status: PkgSent, CreatedAt: now, UpdatedAt: now},
			roundTrip: func(v any) (any, error) {
				p := v.(Package)
				if err := d.PutPackage(ctx, p); err != nil {
					return nil, err
				}
				return d.GetPackage(ctx, p.BusinessID, p.ID)
			},
		},
		{
			name:  "APIKey",
			model: APIKey{ID: "k-g", BusinessID: "b-g", Name: "Guard", Prefix: "12345678", Role: RoleClerk, UserID: "u-g", CreatedAt: now},
			roundTrip: func(v any) (any, error) {
				k := v.(APIKey)
				if err := d.PutAPIKey(ctx, k); err != nil {
					return nil, err
				}
				return d.GetAPIKeyByHash(ctx, k.Hash)
			},
		},
		{
			name:  "Webhook",
			model: Webhook{ID: "w-g", BusinessID: "b-g", URL: "https://example.co.za/w", CreatedAt: now},
			roundTrip: func(v any) (any, error) {
				w := v.(Webhook)
				if err := d.PutWebhook(ctx, w); err != nil {
					return nil, err
				}
				return d.GetWebhook(ctx, w.BusinessID, w.ID)
			},
		},
	}

	// Also verify no other model in models.go has an unhandled json:"-" field.
	otherModels := []any{
		OTP{}, RateBucket{}, Business{}, Member{}, Specimen{}, SpecimenVersion{},
		Field{}, Template{}, FieldValue{}, AppliedMark{}, AuditEvent{}, TitleAlert{},
	}
	for _, m := range otherModels {
		rt := reflect.TypeOf(m)
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if f.Tag.Get("json") == "-" {
				t.Fatalf("model %s has json:\"-\" field %s without a DynamoDB storage codec and guard test case", rt.Name(), f.Name)
			}
		}
	}

	for _, tc := range cases {
		rv := reflect.New(reflect.TypeOf(tc.model)).Elem()
		rv.Set(reflect.ValueOf(tc.model))
		rt := rv.Type()

		var sentinels []string
		hiddenIdx := []int{}
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if f.Tag.Get("json") != "-" {
				continue
			}
			hiddenIdx = append(hiddenIdx, i)
			sentinel := "SENTINEL_" + tc.name + "_" + f.Name
			sentinels = append(sentinels, sentinel)
			switch f.Type.Kind() {
			case reflect.String:
				rv.Field(i).SetString(sentinel)
			case reflect.Slice:
				if f.Type.Elem().Kind() == reflect.String {
					rv.Field(i).Set(reflect.ValueOf([]string{sentinel}))
				} else {
					t.Fatalf("unsupported json:\"-\" slice type %s.%s", tc.name, f.Name)
				}
			default:
				if f.Type == reflect.TypeOf(time.Time{}) {
					rv.Field(i).Set(reflect.ValueOf(now.Add(time.Duration(i) * time.Minute)))
				} else {
					t.Fatalf("unsupported json:\"-\" field type %s.%s (%s)", tc.name, f.Name, f.Type.Kind())
				}
			}
		}
		if len(hiddenIdx) == 0 {
			t.Fatalf("expected %s to have at least one json:\"-\" field", tc.name)
		}

		// 1. Standard json.Marshal must NOT leak any hidden field.
		apiJSON, err := json.Marshal(rv.Interface())
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range sentinels {
			if strings.Contains(string(apiJSON), s) {
				t.Fatalf("model %s leaked hidden field sentinel %q into json.Marshal output", tc.name, s)
			}
		}

		// 2. DynamoDB round trip MUST preserve every hidden field.
		got, err := tc.roundTrip(rv.Interface())
		if err != nil {
			t.Fatalf("%s roundTrip: %v", tc.name, err)
		}
		gotV := reflect.ValueOf(got)
		for _, idx := range hiddenIdx {
			f := rt.Field(idx)
			if !reflect.DeepEqual(gotV.Field(idx).Interface(), rv.Field(idx).Interface()) {
				t.Fatalf("%s.%s was dropped or altered by DynamoDB storage: want %v, got %v",
					tc.name, f.Name, rv.Field(idx).Interface(), gotV.Field(idx).Interface())
			}
		}
	}
}

func TestOldSessionRecordWithoutNewFieldsLoads(t *testing.T) {
	old := `{"id":"s-old","userId":"u-old","familyId":"f-old","deviceLabel":"Chrome","ip":"1.2.3.4","userAgent":"UA","pending2fa":false,"revoked":false,"accessExpires":"2026-12-25T08:00:00Z","lastActive":"2026-12-25T07:45:00Z","createdAt":"2026-12-25T07:45:00Z","accessHash":"acc-old","refreshHash":"ref-old","prevRefreshHash":"prev-old"}`
	s, err := decodeSession(old)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "s-old" || s.AccessHash != "acc-old" || s.RefreshHash != "ref-old" || s.PrevRefreshHash != "prev-old" {
		t.Fatalf("old record decoded wrong: %+v", s)
	}
	if s.RefreshEnc != "" || !s.RefreshRotatedAt.IsZero() {
		t.Fatal("missing new fields should load as empty")
	}
	// Re-encoding an unchanged old record gives the same JSON, so a
	// compare-and-swap against it still matches.
	again, err := encodeSession(s)
	if err != nil {
		t.Fatal(err)
	}
	var a, b map[string]any
	_ = json.Unmarshal([]byte(old), &a)
	_ = json.Unmarshal([]byte(again), &b)
	if len(a) != len(b) {
		t.Fatalf("re-encoded old record changed: %s", again)
	}
}
