package audit

import (
	"errors"
	"context"
	"fmt"
	"time"

	"github.com/thoughtful-za/signing/internal/crypto"
	"github.com/thoughtful-za/signing/internal/store"
)

type Logger struct {
	Store store.Store
}

type Entry struct {
	PackageID  string
	BusinessID string
	Action     string
	State      string
	ActorType  string
	UserID     string
	Name       string
	Title      string
	Role       string
	IP         string
	UserAgent  string
	Detail     string
	ViaAPI     bool
}

type viaAPIKey struct{}

// WithViaAPISlot attaches a mutable flag to ctx so auth middleware can mark
// requests authenticated with an API key for downstream audit writes.
func WithViaAPISlot(ctx context.Context) context.Context {
	return context.WithValue(ctx, viaAPIKey{}, new(bool))
}

// MarkViaAPI marks the request context as authenticated via an API key.
func MarkViaAPI(ctx context.Context) {
	if p, ok := ctx.Value(viaAPIKey{}).(*bool); ok && p != nil {
		*p = true
	}
}

// IsViaAPI reports whether the request was authenticated via an API key.
func IsViaAPI(ctx context.Context) bool {
	p, ok := ctx.Value(viaAPIKey{}).(*bool)
	return ok && p != nil && *p
}

func (l *Logger) Append(ctx context.Context, e Entry) (store.AuditEvent, error) {
	id, err := crypto.RandomHex(8)
	if err != nil {
		return store.AuditEvent{}, err
	}
	prev := ""
	last, err := l.Store.LastAudit(ctx, e.PackageID)
	if err == nil {
		prev = last.Hash
	} else if !errors.Is(err, store.ErrNotFound) {
		// Starting a new chain because the last event could not be read would
		// break the tamper-evident record.
		return store.AuditEvent{}, err
	}
	now := time.Now().UTC()
	viaAPI := e.ViaAPI || (e.ActorType == "member" && IsViaAPI(ctx))
	payload := fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s|%s|%s", prev, e.PackageID, e.Action, e.State, e.Name, e.Title, e.UserID, e.Detail, now.Format(time.RFC3339Nano), id)
	ev := store.AuditEvent{
		ID:         id,
		PackageID:  e.PackageID,
		BusinessID: e.BusinessID,
		Action:     e.Action,
		State:      e.State,
		ActorType:  e.ActorType,
		UserID:     e.UserID,
		Name:       e.Name,
		Title:      e.Title,
		Role:       e.Role,
		IP:         e.IP,
		UserAgent:  e.UserAgent,
		Detail:     e.Detail,
		ViaAPI:     viaAPI,
		PrevHash:   prev,
		Hash:       crypto.SHA256Hex(payload),
		CreatedAt:  now,
	}
	if err := l.Store.AppendAudit(ctx, ev); err != nil {
		return store.AuditEvent{}, err
	}
	return ev, nil
}

func VerifyChain(events []store.AuditEvent) error {
	prev := ""
	for i, e := range events {
		if e.PrevHash != prev {
			return fmt.Errorf("audit chain break at %d", i)
		}
		prev = e.Hash
	}
	return nil
}
