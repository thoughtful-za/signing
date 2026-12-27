package store

import (
	"context"
	"encoding/json"
)

func importUploadKey(businessID, uploadID string) string {
	return businessID + "/" + uploadID
}

func (m *Memory) PutImportUpload(_ context.Context, u ImportUpload) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.importUploads == nil {
		m.importUploads = map[string]ImportUpload{}
	}
	cp := u
	if u.ResultWarnings != nil {
		cp.ResultWarnings = append([]string{}, u.ResultWarnings...)
	}
	m.importUploads[importUploadKey(u.BusinessID, u.ID)] = cp
	return nil
}

func (m *Memory) GetImportUpload(_ context.Context, businessID, uploadID string) (ImportUpload, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	u, ok := m.importUploads[importUploadKey(businessID, uploadID)]
	if !ok {
		return ImportUpload{}, ErrNotFound
	}
	return u, nil
}

func (m *Memory) ListImportUploads(_ context.Context, businessID string) ([]ImportUpload, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []ImportUpload
	prefix := businessID + "/"
	for k, u := range m.importUploads {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			out = append(out, u)
		}
	}
	return out, nil
}

func (m *Memory) DeleteImportUpload(_ context.Context, businessID, uploadID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.importUploads, importUploadKey(businessID, uploadID))
	return nil
}

func (d *Dynamo) PutImportUpload(ctx context.Context, u ImportUpload) error {
	data, err := encode(u)
	if err != nil {
		return err
	}
	return d.put(ctx, item{
		PK:   "IMPORT#" + u.BusinessID,
		SK:   "UPLOAD#" + u.ID,
		TTL:  ttlUnix(u.ExpiresAt.AddDate(0, 0, 7)),
		Data: data,
		Type: "import-upload",
	})
}

func (d *Dynamo) GetImportUpload(ctx context.Context, businessID, uploadID string) (ImportUpload, error) {
	var u ImportUpload
	if err := d.get(ctx, "IMPORT#"+businessID, "UPLOAD#"+uploadID, &u); err != nil {
		return ImportUpload{}, err
	}
	return u, nil
}

func (d *Dynamo) ListImportUploads(ctx context.Context, businessID string) ([]ImportUpload, error) {
	items, err := d.queryPK(ctx, "IMPORT#"+businessID)
	if err != nil {
		return nil, err
	}
	out := make([]ImportUpload, 0, len(items))
	for _, it := range items {
		if it.Type != "import-upload" {
			continue
		}
		var u ImportUpload
		if err := json.Unmarshal([]byte(it.Data), &u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

func (d *Dynamo) DeleteImportUpload(ctx context.Context, businessID, uploadID string) error {
	return d.deleteKey(ctx, "IMPORT#"+businessID, "UPLOAD#"+uploadID)
}
