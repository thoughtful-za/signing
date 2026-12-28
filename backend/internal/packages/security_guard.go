package packages

import (
	"context"
	"fmt"
	"time"

	"github.com/thoughtful-za/signing/internal/store"
)

func guardSecurityEdit(ctx context.Context, st store.Store, actor store.Member, templateIDs []string) error {
	pauses, err := st.ListSecurityPauses(ctx, actor.BusinessID)
	if err != nil {
		// A storage problem reading Security pauses must not stop normal work.
		return nil
	}
	for _, p := range pauses {
		if p.Kind == store.SecurityPauseMember && p.TargetID == actor.UserID {
			return fmt.Errorf("Security has paused editing for you until an Admin or Manager clears the alert")
		}
		if p.Kind == store.SecurityPauseTemplate {
			for _, id := range templateIDs {
				if p.TargetID == id {
					return fmt.Errorf("Security has paused editing on this template until an Admin or Manager clears the alert")
				}
			}
		}
	}
	return nil
}

// securityPendingHoldExpired reports a hold that was set while the check was
// still running and never finished. A hold tied to an alert stays until an
// Admin or Manager clears that alert.
func securityPendingHoldExpired(p store.Package, now time.Time) bool {
	if !p.SecurityHold || p.SecurityHoldAlertID != "" || p.SecurityCheck != store.SecurityCheckPending {
		return false
	}
	return now.Sub(p.UpdatedAt) > 2*time.Minute
}
