package store

import "context"

// TemplatePreviewStore keeps the share-for-preview link of each template.
// It is separate from Store so existing Store implementations keep working.
//
// There is one record per template (the current link, on or off) and one
// lookup record per token ever issued. Turning a link off marks both
// inactive; turning it on again issues a new token, so an old token's
// lookup record stays inactive for good.
type TemplatePreviewStore interface {
	GetTemplatePreview(ctx context.Context, businessID, templateID string) (TemplatePreviewLink, error)
	PutTemplatePreview(ctx context.Context, l TemplatePreviewLink) error
	GetTemplatePreviewByTokenHash(ctx context.Context, tokenHash string) (TemplatePreviewLink, error)
}

func previewKey(businessID, templateID string) string { return businessID + "/" + templateID }

func (m *Memory) previewMaps() {
	if m.tplPreviews == nil {
		m.tplPreviews = map[string]TemplatePreviewLink{}
	}
	if m.tplPreviewTok == nil {
		m.tplPreviewTok = map[string]TemplatePreviewLink{}
	}
}

func (m *Memory) GetTemplatePreview(_ context.Context, businessID, templateID string) (TemplatePreviewLink, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	l, ok := m.tplPreviews[previewKey(businessID, templateID)]
	if !ok {
		return TemplatePreviewLink{}, ErrNotFound
	}
	return l, nil
}

func (m *Memory) PutTemplatePreview(_ context.Context, l TemplatePreviewLink) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.previewMaps()
	m.tplPreviews[previewKey(l.BusinessID, l.TemplateID)] = l
	if l.TokenHash != "" {
		m.tplPreviewTok[l.TokenHash] = l
	}
	return nil
}

func (m *Memory) GetTemplatePreviewByTokenHash(_ context.Context, tokenHash string) (TemplatePreviewLink, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	l, ok := m.tplPreviewTok[tokenHash]
	if !ok {
		return TemplatePreviewLink{}, ErrNotFound
	}
	return l, nil
}

func (d *Dynamo) GetTemplatePreview(ctx context.Context, businessID, templateID string) (TemplatePreviewLink, error) {
	var l TemplatePreviewLink
	err := d.get(ctx, "BIZ#"+businessID, "TPLPREVIEW#"+templateID, &l)
	return l, err
}

// PutTemplatePreview writes the token lookup record first, then the
// template's current-link record, so a link is never listed as on before
// its token can be found.
func (d *Dynamo) PutTemplatePreview(ctx context.Context, l TemplatePreviewLink) error {
	data, err := encode(l)
	if err != nil {
		return err
	}
	if l.TokenHash != "" {
		if err := d.put(ctx, item{PK: "TPLPREVIEW#" + l.TokenHash, SK: "META", Data: data, Type: "template-preview-token"}); err != nil {
			return err
		}
	}
	return d.put(ctx, item{PK: "BIZ#" + l.BusinessID, SK: "TPLPREVIEW#" + l.TemplateID, Data: data, Type: "template-preview"})
}

func (d *Dynamo) GetTemplatePreviewByTokenHash(ctx context.Context, tokenHash string) (TemplatePreviewLink, error) {
	var l TemplatePreviewLink
	err := d.get(ctx, "TPLPREVIEW#"+tokenHash, "META", &l)
	return l, err
}
