package store

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// PackageCAS is implemented by stores that can write a package only if it is
// still exactly as it was read. Send, decline and sealing use it so that two
// requests arriving together cannot overwrite each other. A store without it
// falls back to a plain write.
type PackageCAS interface {
	// CompareAndSwapPackage writes next only if the stored package still equals
	// prev. It returns false, nil when another write landed first.
	CompareAndSwapPackage(ctx context.Context, prev, next Package) (bool, error)
}

// Clone returns a deep copy of p so mutating maps, slices or pointers on one
// copy never alters another copy (for example prev and next in a compare-and-swap).
func (p Package) Clone() Package {
	out := p
	if p.TemplateIDs != nil {
		out.TemplateIDs = make([]string, len(p.TemplateIDs))
		copy(out.TemplateIDs, p.TemplateIDs)
	}
	if p.Fields != nil {
		out.Fields = make(map[string]FieldValue, len(p.Fields))
		for k, v := range p.Fields {
			out.Fields[k] = v
		}
	}
	if p.Marks != nil {
		out.Marks = make([]AppliedMark, len(p.Marks))
		copy(out.Marks, p.Marks)
	}
	if p.DocumentPDFs != nil {
		out.DocumentPDFs = make([]DocumentPDF, len(p.DocumentPDFs))
		copy(out.DocumentPDFs, p.DocumentPDFs)
	}
	if p.ClientCompletedAt != nil {
		t := *p.ClientCompletedAt
		out.ClientCompletedAt = &t
	}
	if p.DeletedAt != nil {
		t := *p.DeletedAt
		out.DeletedAt = &t
	}
	return out
}

func samePackage(a, b Package) bool {
	ea, err1 := encodePackage(a)
	eb, err2 := encodePackage(b)
	if err1 != nil || err2 != nil {
		return reflect.DeepEqual(a, b)
	}
	return ea == eb
}

func (m *Memory) CompareAndSwapPackage(_ context.Context, prev, next Package) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := pkgKey(prev.BusinessID, prev.ID)
	cur, ok := m.packages[k]
	if !ok {
		return false, ErrNotFound
	}
	if !samePackage(cur, prev) {
		return false, nil
	}
	if cur.ShortCode != "" && cur.ShortCode != next.ShortCode {
		delete(m.codeIndex, cur.ShortCode)
	}
	m.packages[pkgKey(next.BusinessID, next.ID)] = next.Clone()
	if next.ShortCode != "" {
		m.codeIndex[next.ShortCode] = pkgKey(next.BusinessID, next.ID)
	}
	return true, nil
}

func (d *Dynamo) CompareAndSwapPackage(ctx context.Context, prev, next Package) (bool, error) {
	// Compare against the bytes as stored, so the check does not depend on how
	// the record was encoded when it was written.
	it, err := d.getItemFresh(ctx, "BIZ#"+prev.BusinessID, "PKG#"+prev.ID)
	if err != nil {
		return false, err
	}
	stored, err := decodePackage(it.Data)
	if err != nil {
		return false, err
	}
	if !samePackage(stored, prev) {
		return false, nil
	}
	data, err := encodePackage(next)
	if err != nil {
		return false, err
	}
	ni := item{
		PK: "BIZ#" + next.BusinessID, SK: "PKG#" + next.ID,
		GSI2PK: "BIZ#" + next.BusinessID + "#STATUS#" + next.Status, GSI2SK: "UPDATED#" + next.UpdatedAt.UTC().Format(time.RFC3339Nano),
		Data: data, Type: "package",
	}
	av, err := attributevalue.MarshalMap(ni)
	if err != nil {
		return false, err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:                 aws.String(d.table),
		Item:                      av,
		ConditionExpression:       aws.String("attribute_exists(PK) AND #d = :data"),
		ExpressionAttributeNames:  map[string]string{"#d": "Data"},
		ExpressionAttributeValues: map[string]types.AttributeValue{":data": &types.AttributeValueMemberS{Value: it.Data}},
	})
	var ccf *types.ConditionalCheckFailedException
	if errors.As(err, &ccf) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if next.ShortCode != "" && next.ShortCode != prev.ShortCode {
		// The CODE# record only points a signing link at its package;
		// GetPackageByCode then reads the package itself. Rewriting it on every
		// save doubled the writes of each field save, so it is written only when
		// a link is first given or changes. Old CODE# records are left in place
		// on purpose: links sent earlier keep resolving to the package.
		if err := d.put(ctx, item{PK: "CODE#" + next.ShortCode, SK: "META", GSI3PK: "CODE#" + next.ShortCode, GSI3SK: "META", Data: data, Type: "package-code"}); err != nil {
			return false, err
		}
	}
	return true, nil
}
