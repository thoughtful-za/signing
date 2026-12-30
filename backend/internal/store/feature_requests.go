package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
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

// FeatureLogKey is the readable copy of all grouped feature requests, kept
// under the private ask-log/ prefix in the documents bucket so it can be read
// with the same access as the answers-box usage log. ask-report.py only lists
// ask-log/YYYY/MM/DD/, so this subfolder never changes its counts.
const FeatureLogKey = "ask-log/feature-requests/snapshot.json"

// FeatureLogSnapshot is the JSON written to FeatureLogKey.
type FeatureLogSnapshot struct {
	UpdatedAt string           `json:"updatedAt"`
	Requests  []FeatureRequest `json:"requests"`
}

// FeatureRequest is a short, grouped record of a product capability someone asked for.
type FeatureRequest struct {
	ID         string `json:"id"`
	Summary    string `json:"summary"`
	Surface    string `json:"surface"`
	Count      int    `json:"count"`
	FirstSeen  string `json:"firstSeen"`
	LastSeen   string `json:"lastSeen"`
	BusinessID string `json:"businessId,omitempty"`
	Limit      string `json:"limit,omitempty"`
	Answer     string `json:"answer,omitempty"`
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

func (m *Memory) RecordFeatureRequest(ctx context.Context, surface, summary string, at time.Time) error {
	saved, err := m.recordFeatureRequest(surface, summary, at)
	if err == nil && saved {
		m.writeFeatureSnapshot(ctx, at)
	}
	return err
}

func (m *Memory) recordFeatureRequest(surface, summary string, at time.Time) (bool, error) {
	summary = NormalizeFeatureSummary(summary)
	surface = strings.TrimSpace(surface)
	if summary == "" || surface == "" {
		return false, nil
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
		return true, nil
	}
	if len(m.featureReqs) >= featureMaxItems {
		return false, nil
	}
	m.featureReqs[id] = FeatureRequest{ID: id, Summary: summary, Surface: surface, Count: 1, FirstSeen: now, LastSeen: now}
	return true, nil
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
	saved, err := d.recordFeatureRequest(ctx, surface, summary, at)
	if err == nil && saved {
		d.writeFeatureSnapshot(ctx, at)
	}
	return err
}

func (d *Dynamo) recordFeatureRequest(ctx context.Context, surface, summary string, at time.Time) (bool, error) {
	summary = NormalizeFeatureSummary(summary)
	surface = strings.TrimSpace(surface)
	if summary == "" || surface == "" {
		return false, nil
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
			return false, nil
		}
		items, qerr := d.queryPK(ctx, featurePK)
		if qerr != nil {
			return false, qerr
		}
		if len(items) >= featureMaxItems {
			return false, nil
		}
		cur = FeatureRequest{ID: id, Summary: summary, Surface: surface, Count: 1, FirstSeen: now, LastSeen: now}
	} else {
		return false, err
	}
	data, err := encode(cur)
	if err != nil {
		return false, err
	}
	if err := d.put(ctx, item{PK: featurePK, SK: "CAP#" + id, Data: data, Type: "feature-request"}); err != nil {
		return false, err
	}
	return true, nil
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

// writeFeatureSnapshot copies the grouped feature requests to FeatureLogKey.
// A failure never affects the saved DynamoDB record or the user's answer.
func writeFeatureSnapshot(ctx context.Context, st Store, at time.Time) {
	list, err := st.ListFeatureRequests(ctx)
	if err != nil {
		return
	}
	sortFeatureRequests(list)
	body, err := json.MarshalIndent(FeatureLogSnapshot{UpdatedAt: at.UTC().Format(time.RFC3339), Requests: list}, "", "  ")
	if err != nil {
		return
	}
	_ = st.PutBlob(ctx, Blob{Key: FeatureLogKey, ContentType: "application/json", Bytes: append(body, '\n')})
}

func (m *Memory) writeFeatureSnapshot(ctx context.Context, at time.Time) {
	writeFeatureSnapshot(ctx, m, at)
}
func (d *Dynamo) writeFeatureSnapshot(ctx context.Context, at time.Time) {
	writeFeatureSnapshot(ctx, d, at)
}

func cleanLimitAnswer(s string) string {
	s = strings.TrimSpace(s)
	s = emailish.ReplaceAllString(s, "")
	s = phoneish.ReplaceAllString(s, "")
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 400 {
		s = string([]rune(s)[:400])
	}
	return s
}

func (m *Memory) RecordLimitAnswer(ctx context.Context, businessID, limit, answer string, at time.Time) error {
	answer = cleanLimitAnswer(answer)
	limit = strings.TrimSpace(limit)
	businessID = strings.TrimSpace(businessID)
	if answer == "" || !knownLimitAnswer(limit) || businessID == "" {
		return nil
	}
	idBytes := sha256.Sum256([]byte(businessID + "\n" + limit + "\n" + answer + "\n" + at.UTC().Format(time.RFC3339Nano)))
	id := hex.EncodeToString(idBytes[:8])
	now := at.UTC().Format(time.RFC3339)
	summary := "Limit answer for " + limit + ": " + answer
	if utf8.RuneCountInString(summary) > 400 {
		summary = string([]rune(summary)[:400])
	}
	m.mu.Lock()
	if m.featureReqs == nil {
		m.featureReqs = map[string]FeatureRequest{}
	}
	m.featureReqs[id] = FeatureRequest{
		ID: id, Summary: summary, Surface: "template-limit", Count: 1,
		FirstSeen: now, LastSeen: now, BusinessID: businessID, Limit: limit, Answer: answer,
	}
	m.mu.Unlock()
	m.writeFeatureSnapshot(ctx, at)
	return nil
}

func (d *Dynamo) RecordLimitAnswer(ctx context.Context, businessID, limit, answer string, at time.Time) error {
	answer = cleanLimitAnswer(answer)
	limit = strings.TrimSpace(limit)
	businessID = strings.TrimSpace(businessID)
	if answer == "" || !knownLimitAnswer(limit) || businessID == "" {
		return nil
	}
	idBytes := sha256.Sum256([]byte(businessID + "\n" + limit + "\n" + answer + "\n" + at.UTC().Format(time.RFC3339Nano)))
	id := hex.EncodeToString(idBytes[:8])
	now := at.UTC().Format(time.RFC3339)
	summary := "Limit answer for " + limit + ": " + answer
	if utf8.RuneCountInString(summary) > 400 {
		summary = string([]rune(summary)[:400])
	}
	cur := FeatureRequest{
		ID: id, Summary: summary, Surface: "template-limit", Count: 1,
		FirstSeen: now, LastSeen: now, BusinessID: businessID, Limit: limit, Answer: answer,
	}
	data, err := encode(cur)
	if err != nil {
		return err
	}
	if err := d.put(ctx, item{PK: featurePK, SK: "CAP#" + id, Data: data, Type: "feature-request"}); err != nil {
		return err
	}
	d.writeFeatureSnapshot(ctx, at)
	return nil
}

func knownLimitAnswer(limit string) bool {
	switch strings.TrimSpace(limit) {
	case "pages", "pictures", "templates", "members", "businesses", "api_keys", "package_templates", "ai":
		return true
	default:
		return false
	}
}

func sortFeatureRequests(list []FeatureRequest) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].LastSeen != list[j].LastSeen {
			return list[i].LastSeen > list[j].LastSeen
		}
		return list[i].ID < list[j].ID
	})
}


// TemplateRequestStore records visitor template requests alongside feature requests.
type TemplateRequestStore interface {
	RecordFeatureRequestWithNote(ctx context.Context, surface, summary, note string, at time.Time) error
}

func (m *Memory) RecordFeatureRequestWithNote(ctx context.Context, surface, summary, note string, at time.Time) error {
	summary = NormalizeFeatureSummary(summary)
	surface = strings.TrimSpace(surface)
	if summary == "" || surface == "" {
		return nil
	}
	m.mu.Lock()
	if m.featureReqs == nil {
		m.featureReqs = map[string]FeatureRequest{}
	}
	id := FeatureID(surface, summary)
	now := at.UTC().Format(time.RFC3339)
	if old, ok := m.featureReqs[id]; ok {
		old.Count++
		old.LastSeen = now
		if strings.TrimSpace(note) != "" {
			old.Answer = strings.TrimSpace(note)
		}
		m.featureReqs[id] = old
		m.mu.Unlock()
		m.writeFeatureSnapshot(ctx, at)
		return nil
	}
	if len(m.featureReqs) >= featureMaxItems {
		m.mu.Unlock()
		return nil
	}
	m.featureReqs[id] = FeatureRequest{
		ID:        id,
		Summary:   summary,
		Surface:   surface,
		Count:     1,
		FirstSeen: now,
		LastSeen:  now,
		Answer:    strings.TrimSpace(note),
	}
	m.mu.Unlock()
	m.writeFeatureSnapshot(ctx, at)
	return nil
}

func (d *Dynamo) RecordFeatureRequestWithNote(ctx context.Context, surface, summary, note string, at time.Time) error {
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
		if strings.TrimSpace(note) != "" {
			cur.Answer = strings.TrimSpace(note)
		}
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
		cur = FeatureRequest{
			ID:        id,
			Summary:   summary,
			Surface:   surface,
			Count:     1,
			FirstSeen: now,
			LastSeen:  now,
			Answer:    strings.TrimSpace(note),
		}
	} else {
		return err
	}
	data, err := encode(cur)
	if err != nil {
		return err
	}
	if err := d.put(ctx, item{PK: featurePK, SK: "CAP#" + id, Data: data, Type: "feature-request"}); err != nil {
		return err
	}
	d.writeFeatureSnapshot(ctx, at)
	return nil
}
