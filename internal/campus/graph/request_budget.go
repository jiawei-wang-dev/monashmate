package campusgraph

import (
	"context"
	"time"
)

// nodeContext leaves time for verification and finalization inside the same
// request deadline. Short configured requests reserve the same proportion.
func (r *Runtime) nodeContext(ctx context.Context, reserveFraction float64, limit time.Duration) (context.Context, context.CancelFunc) {
	if deadline, ok := ctx.Deadline(); ok {
		available := time.Until(deadline) - time.Duration(float64(r.config.Timeout)*reserveFraction)
		if available < 0 {
			available = 0
		}
		limit = min(limit, available)
	}
	return context.WithTimeout(ctx, limit)
}
