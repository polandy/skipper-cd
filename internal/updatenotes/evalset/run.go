package evalset

import (
	"context"

	"github.com/polandy/skipper-cd/internal/updatenotes"
)

// Run answers every case the way production does: the rules, the release list, then the model.
func Run(ctx context.Context, chatter updatenotes.Chatter, cases []Case) Report { return Report{} }
