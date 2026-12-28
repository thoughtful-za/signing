package packages

import (
	"context"
	"fmt"

	"github.com/thoughtful-za/signing/internal/store"
)

func guardSecurityEdit(ctx context.Context, st store.Store, actor store.Member, templateIDs []string) error {
	pauses, err := st.ListSecurityPauses(ctx, actor.BusinessID)
	if err != nil {
		return err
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
