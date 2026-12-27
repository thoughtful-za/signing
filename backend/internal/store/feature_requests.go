package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	featurePK          = "FEATURE#REQ"
	featureMaxItems    = 400
	featureDailyNewCap = 40
	featureMaxSum      = 120
)

// FeatureRequest is a short, grouped record of a product capability someone asked for.
type FeatureRequest struct {
	ID        string `json:"id"`
	Summary   string `json:"summary"`
	Surface   string `json:"surface"`
	Count     int    `json:"count"`
	FirstSeen string `json:"firstSeen"`
	LastSeen  string `json:"lastSeen"`
}

var (
	emailish = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
	phoneish = regexp.MustCompile(`\+?\d[\d\s\-()]{7,}\d`)
	longNum  = regexp.MustCompile(`\d{6,}`)
)

func NormalizeFeatureSummary(s string) string {
	s = strings.TrimSpace(s)
	s = emailish.ReplaceAllString(s, "")
	s = phoneish.ReplaceAllString(s, "")
	s = longNum.ReplaceAllString(s, "")
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimRight(s, "?.!,;:")
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > featureMaxSum {
		s = string([]rune(s)[:featureMaxSum])
	}
	return s
}

func FeatureID(surface, summary string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(surface) + "\n" + strings.ToLower(summary)))
	return hex.EncodeToString(sum[:8])
}

func (m *Memory) RecordFeatureRequest(_ context.Context, surface, summary string, at time.Time) error {
	summary = NormalizeFeatureSummary(summary)
	surface = strings.TrimSpace(surface)
	if summary == "" || surface == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.featureReqs == nil {
		m.featureReqs = map[string]FeatureRequest{}
	}
	id := FeatureID(surface, summary)
	now := at.UTC().Format(time.RFC3339)
	if old, ok := m.featureReqs[id]; ok {
		old.Count++
		old.LastSeen = now
		m.featureReqs[id] = old
		return nil
	}
	if len(m.featureReqs) >= featureMaxItems {
		return nil
	}
	m.featureReqs[id] = FeatureRequest{ID: id, Summary: summary, Surface: surface, Count: 1, FirstSeen: now, LastSeen: now}
	return nil
}

func (m *Memory) ListFeatureRequests(_ context.Context) ([]FeatureRequest, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]FeatureRequest, 0, len(m.featureReqs))
	for _, r := range m.featureReqs {
		out = append(out, r)
	}
	return out, nil
}

func (d *Dynamo) RecordFeatureRequest(ctx context.Context, surface, summary string, at time.Time) error {
	summary = NormalizeFeatureSummary(summary)
	surface = strings.TrimSpace(surface)
	if summary == "" || surface == "" {
		return nil
	}
	id := FeatureID(surface, summary)
	now := at.UTC().Format(time.RFC3339)
	var cur FeatureRequest
	err := d.get(ctx, featurePK, "CAP#"+id, &cur)
	if err == nil {
		cur.Count++
		cur.LastSeen = now
	} else if errors.Is(err, ErrNotFound) {
		n, rerr := d.IncrRate(ctx, "featnew:"+at.UTC().Format("2006-01-02"), 24*time.Hour, 1)
		if rerr == nil && n > featureDailyNewCap {
			return nil
		}
		items, qerr := d.queryPK(ctx, featurePK)
		if qerr != nil {
			return qerr
		}
		if len(items) >= featureMaxItems {
			return nil
		}
		cur = FeatureRequest{ID: id, Summary: summary, Surface: surface, Count: 1, FirstSeen: now, LastSeen: now}
	} else {
		return err
	}
	data, err := encode(cur)
	if err != nil {
		return err
	}
	return d.put(ctx, item{PK: featurePK, SK: "CAP#" + id, Data: data, Type: "feature-request"})
}

func (d *Dynamo) ListFeatureRequests(ctx context.Context) ([]FeatureRequest, error) {
	items, err := d.queryPK(ctx, featurePK)
	if err != nil {
		return nil, err
	}
	out := make([]FeatureRequest, 0, len(items))
	for _, it := range items {
		var r FeatureRequest
		if json.Unmarshal([]byte(it.Data), &r) == nil {
			out = append(out, r)
		}
	}
	return out, nil
}
