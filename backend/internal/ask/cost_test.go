package ask

import (
	"testing"

	"github.com/thoughtful-za/signing/internal/store"
)

func TestWorstCaseReservation(t *testing.T) {
	s := New(Config{DailyBudgetUSD: 1}, store.NewMemory())
	w := s.worstCaseUnits()
	t.Logf("knowledge+rules bytes=%d worst_case_units=%d (USD %.4f) budget_units=%d answers_per_day=%d", len(Knowledge)+len(Rules), w, float64(w)*spendUnitUSD, s.budgetUnits(), s.budgetUnits()/w)
}
