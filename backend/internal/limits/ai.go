package limits

import (
	"context"
	"errors"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

type rateStore interface {
	IncrRate(ctx context.Context, key string, window time.Duration, limit int) (int, error)
	PeekRate(ctx context.Context, key string) (int, error)
}

// AIRequestKey is the per-business daily counter for Helper and Clients AI.
func AIRequestKey(businessID string, now time.Time) string {
	return "biz-ai-req:" + businessID + ":" + now.UTC().Format("2006-01-02")
}

// PeekAIRequests reports how many user AI requests this business has used today.
func PeekAIRequests(ctx context.Context, rates rateStore, businessID string, now time.Time) (int, error) {
	if businessID == "" || rates == nil {
		return 0, nil
	}
	return rates.PeekRate(ctx, AIRequestKey(businessID, now))
}

// CheckAIRequests refuses a new Helper or Clients AI request when the business
// has already used today's allowance. It does not add to the count.
func CheckAIRequests(ctx context.Context, rates rateStore, biz store.Business, now time.Time) error {
	if businessID := biz.ID; businessID == "" || rates == nil {
		return nil
	}
	lim := ForBusiness(biz)
	n, err := PeekAIRequests(ctx, rates, biz.ID, now)
	if err != nil {
		return err
	}
	if n >= lim.MaxAIRequestsPerDay {
		return ErrAIRequests(lim.MaxAIRequestsPerDay)
	}
	return nil
}

// TakeAIRequest counts one Helper or Clients AI request for the business.
// Call this only when a user asked for AI, not for the automatic weekly tidy.
func TakeAIRequest(ctx context.Context, rates rateStore, biz store.Business, now time.Time) error {
	if biz.ID == "" || rates == nil {
		return nil
	}
	lim := ForBusiness(biz)
	_, err := rates.IncrRate(ctx, AIRequestKey(biz.ID, now), 48*time.Hour, lim.MaxAIRequestsPerDay)
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrConflict) {
		return ErrAIRequests(lim.MaxAIRequestsPerDay)
	}
	return err
}
