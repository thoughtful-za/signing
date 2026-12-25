package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDynamoTemplatePreviewReplace(t *testing.T) {
	ctx := context.Background()
	d := NewFakeDynamo()
	now := time.Now().UTC()
	old := TemplatePreviewLink{BusinessID: "b1", TemplateID: "t1", Token: "Qm7xK2pL9vTaBcDeFgHjKlMnOpQrStUv", TokenHash: "oldhash", Active: true, CreatedAt: now, UpdatedAt: now}
	if err := d.PutTemplatePreview(ctx, old); err != nil {
		t.Fatal(err)
	}
	next := old
	next.Token, next.TokenHash = "abc123xyz789defg", "newhash"

	if ok, err := d.PutTemplatePreviewTokenIfAbsent(ctx, next); err != nil || !ok {
		t.Fatalf("reserve new token: %v %v", ok, err)
	}
	if ok, err := d.PutTemplatePreviewTokenIfAbsent(ctx, next); err != nil || ok {
		t.Fatalf("collision not refused: %v %v", ok, err)
	}
	if ok, err := d.ReplaceTemplatePreview(ctx, next, "wronghash"); err != nil || ok {
		t.Fatalf("stale replace accepted: %v %v", ok, err)
	}
	if ok, err := d.ReplaceTemplatePreview(ctx, next, "oldhash"); err != nil || !ok {
		t.Fatalf("replace: %v %v", ok, err)
	}
	cur, err := d.GetTemplatePreview(ctx, "b1", "t1")
	if err != nil || cur.Token != next.Token || !cur.Active {
		t.Fatalf("current after replace: %+v %v", cur, err)
	}
	if err := d.DeleteTemplatePreviewToken(ctx, "oldhash"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.GetTemplatePreviewByTokenHash(ctx, "oldhash"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old lookup still there: %v", err)
	}
	if l, err := d.GetTemplatePreviewByTokenHash(ctx, "newhash"); err != nil || l.Token != next.Token {
		t.Fatalf("new lookup: %+v %v", l, err)
	}

	// A link turned off in between is not replaced.
	off := next
	off.Active = false
	if err := d.PutTemplatePreview(ctx, off); err != nil {
		t.Fatal(err)
	}
	if ok, err := d.ReplaceTemplatePreview(ctx, next, "newhash"); err != nil || ok {
		t.Fatalf("replaced a link that is off: %v %v", ok, err)
	}
}
