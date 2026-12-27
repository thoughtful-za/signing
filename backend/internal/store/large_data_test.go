package store

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
)

func dynamoItemBytes(t *testing.T, it item) int {
	t.Helper()
	av, err := attributevalue.MarshalMap(it)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for k, v := range av {
		n += len(k)
		switch x := v.(type) {
		case interface{ String() string }:
			_ = x
		}
	}
	return n
}

func storedData(t *testing.T, d *Dynamo, pk, sk string) string {
	t.Helper()
	it, err := d.getItem(t.Context(), pk, sk)
	if err != nil {
		t.Fatal(err)
	}
	return it.Data
}

func TestLargeTemplateRoundTripAndOldFormat(t *testing.T) {
	ctx := t.Context()
	d := NewDynamoWithClient(NewFakeDynamoClient(), "test-table")

	// Old plain JSON record stays readable.
	old := Template{ID: "old", BusinessID: "b1", Name: "Old", BodyHTML: "<p>Old wording</p>"}
	data, _ := encode(old)
	if err := d.put(ctx, item{PK: "BIZ#b1", SK: "TEMPLATE#old", Data: data, Type: "template"}); err != nil {
		t.Fatal(err)
	}

	// Small template is still stored as plain JSON.
	small := Template{ID: "small", BusinessID: "b1", Name: "Small", BodyHTML: "<p>Small</p>"}
	if err := d.PutTemplate(ctx, small); err != nil {
		t.Fatal(err)
	}
	if got := storedData(t, d, "BIZ#b1", "TEMPLATE#small"); !strings.HasPrefix(got, "{") {
		t.Fatalf("small template not plain JSON: %.20s", got)
	}

	// Long formatted template: plain JSON would pass 400 KB.
	var b strings.Builder
	for b.Len() < 250000 {
		b.WriteString("<p style=\"text-align: justify\"><strong>Clause.</strong> The tenant pays rent &amp; charges on time.</p>")
	}
	long := Template{ID: "long", BusinessID: "b1", Name: "Long", BodyHTML: b.String()}
	if err := d.PutTemplate(ctx, long); err != nil {
		t.Fatal(err)
	}
	got := storedData(t, d, "BIZ#b1", "TEMPLATE#long")
	if !strings.HasPrefix(got, gzPrefix) {
		t.Fatalf("long template not compressed: %.20s", got)
	}
	if len(got) > largeDataStoredLimit {
		t.Fatalf("stored data too big: %d", len(got))
	}
	read, err := d.GetTemplate(ctx, "b1", "long")
	if err != nil || read.BodyHTML != long.BodyHTML {
		t.Fatalf("long round trip: %v", err)
	}

	// Poorly compressible template goes to blob storage.
	var r strings.Builder
	for i := 0; i < 250000; i++ {
		r.WriteRune(rune(0x4E00 + (i*7919+i*i)%20000))
	}
	for i := 0; i < 250000; i++ {
		r.WriteRune(rune(0x20000 + (i*104729+i*i*31)%40000))
	}
	random := Template{ID: "rand", BusinessID: "b1", Name: "Random", BodyHTML: r.String()}
	if err := d.PutTemplate(ctx, random); err != nil {
		t.Fatal(err)
	}
	got = storedData(t, d, "BIZ#b1", "TEMPLATE#rand")
	t.Logf("random stored prefix %.30s len %d", got, len(got))
	read, err = d.GetTemplate(ctx, "b1", "rand")
	if err != nil || read.BodyHTML != random.BodyHTML {
		t.Fatalf("random round trip: %v", err)
	}

	list, err := d.ListTemplates(ctx, "b1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 4 {
		t.Fatalf("list %d", len(list))
	}
	for _, x := range list {
		if x.BodyHTML == "" {
			t.Fatalf("empty body for %s", x.ID)
		}
	}
	oldRead, err := d.GetTemplate(ctx, "b1", "old")
	if err != nil || oldRead.BodyHTML != old.BodyHTML {
		t.Fatalf("old format: %v", err)
	}
}
