package store

import (
	"context"
	"encoding/json"
	"time"
)

func (d *Dynamo) PutSecuritySettings(ctx context.Context, s SecuritySettings) error {
	data, err := encode(s)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + s.BusinessID, SK: "SECURITY#SETTINGS", Data: data, Type: "security_settings"})
}

func (d *Dynamo) GetSecuritySettings(ctx context.Context, businessID string) (SecuritySettings, error) {
	var s SecuritySettings
	err := d.get(ctx, "BIZ#"+businessID, "SECURITY#SETTINGS", &s)
	if err == ErrNotFound {
		return SecuritySettings{BusinessID: businessID}, nil
	}
	return s, err
}

func (d *Dynamo) PutSecurityCheck(ctx context.Context, c SecurityCheck) error {
	data, err := encode(c)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + c.BusinessID, SK: "SECURITY#CHECK#" + c.ID, Data: data, Type: "security_check"})
}

func (d *Dynamo) GetSecurityCheck(ctx context.Context, businessID, id string) (SecurityCheck, error) {
	var c SecurityCheck
	err := d.get(ctx, "BIZ#"+businessID, "SECURITY#CHECK#"+id, &c)
	return c, err
}

func (d *Dynamo) ListSecurityChecks(ctx context.Context, businessID string) ([]SecurityCheck, error) {
	items, err := d.queryPKPrefix(ctx, "BIZ#"+businessID, "SECURITY#CHECK#")
	if err != nil {
		return nil, err
	}
	var out []SecurityCheck
	for _, it := range items {
		var c SecurityCheck
		if err := json.Unmarshal([]byte(it.Data), &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (d *Dynamo) DeleteSecurityCheck(ctx context.Context, businessID, id string) error {
	return d.deleteKey(ctx, "BIZ#"+businessID, "SECURITY#CHECK#"+id)
}

func (d *Dynamo) PutSecurityAlert(ctx context.Context, a SecurityAlert) error {
	data, err := encode(a)
	if err != nil {
		return err
	}
	if err := d.put(ctx, item{PK: "BIZ#" + a.BusinessID, SK: "SECURITY#ALERT#" + a.ID, Data: data, Type: "security_alert"}); err != nil {
		return err
	}
	return d.put(ctx, item{PK: "SECALERT#" + a.ID, SK: "META", Data: data, Type: "security_alert"})
}

func (d *Dynamo) GetSecurityAlert(ctx context.Context, id string) (SecurityAlert, error) {
	var a SecurityAlert
	err := d.get(ctx, "SECALERT#"+id, "META", &a)
	return a, err
}

func (d *Dynamo) ListSecurityAlerts(ctx context.Context, businessID string) ([]SecurityAlert, error) {
	items, err := d.queryPKPrefix(ctx, "BIZ#"+businessID, "SECURITY#ALERT#")
	if err != nil {
		return nil, err
	}
	var out []SecurityAlert
	for _, it := range items {
		var a SecurityAlert
		if err := json.Unmarshal([]byte(it.Data), &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (d *Dynamo) PutSecurityPause(ctx context.Context, p SecurityPause) error {
	data, err := encode(p)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: "BIZ#" + p.BusinessID, SK: "SECURITY#PAUSE#" + p.ID, Data: data, Type: "security_pause"})
}

func (d *Dynamo) ListSecurityPauses(ctx context.Context, businessID string) ([]SecurityPause, error) {
	items, err := d.queryPKPrefix(ctx, "BIZ#"+businessID, "SECURITY#PAUSE#")
	if err != nil {
		return nil, err
	}
	var out []SecurityPause
	for _, it := range items {
		var p SecurityPause
		if err := json.Unmarshal([]byte(it.Data), &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (d *Dynamo) DeleteSecurityPause(ctx context.Context, businessID, id string) error {
	return d.deleteKey(ctx, "BIZ#"+businessID, "SECURITY#PAUSE#"+id)
}

func (d *Dynamo) PutSecurityPing(ctx context.Context, p SecurityPing) error {
	data, err := encode(p)
	if err != nil {
		return err
	}
	it := item{PK: "WAPHONE#" + p.Phone, SK: "SECURITY#PING", Data: data, Type: "security_ping"}
	if !p.SentAt.IsZero() {
		it.TTL = p.SentAt.Add(48 * time.Hour).Unix()
	}
	return d.put(ctx, it)
}

func (d *Dynamo) GetSecurityPing(ctx context.Context, phone string) (SecurityPing, error) {
	var p SecurityPing
	err := d.get(ctx, "WAPHONE#"+phone, "SECURITY#PING", &p)
	return p, err
}

func (d *Dynamo) PutSecuritySnippetToken(ctx context.Context, t SecuritySnippetToken) error {
	data, err := encode(t)
	if err != nil {
		return err
	}
	it := item{PK: "SECSNIP#" + t.TokenHash, SK: "META", Data: data, Type: "security_snippet"}
	if !t.ExpiresAt.IsZero() {
		it.TTL = t.ExpiresAt.Unix()
	}
	return d.put(ctx, it)
}

func (d *Dynamo) GetSecuritySnippetToken(ctx context.Context, tokenHash string) (SecuritySnippetToken, error) {
	var t SecuritySnippetToken
	err := d.get(ctx, "SECSNIP#"+tokenHash, "META", &t)
	return t, err
}
