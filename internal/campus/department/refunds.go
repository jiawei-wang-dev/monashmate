package department

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

// RefundStatusReader is a read-only projection populated by the finance system.
type RefundStatusReader interface {
	LatestRefundStatus(context.Context, string) (string, error)
}

type MySQLRefundStatusReader struct{ DB *sql.DB }

func (r MySQLRefundStatusReader) LatestRefundStatus(ctx context.Context, owner string) (string, error) {
	var status string
	err := r.DB.QueryRowContext(ctx, `SELECT r.status FROM campus_refund_status_projection r
JOIN campus_users u ON u.id = r.user_id
WHERE r.user_id = ? AND u.status = 'active' AND u.role = 'student'`, owner).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "not_found", nil
	}
	return status, err
}

func (r *Runner) lookupRefund(ctx context.Context, task DepartmentTask, config DepartmentConfig, result DepartmentResult) DepartmentResult {
	start := time.Now()
	outcome := "unavailable"
	if task.ExecutionMode != "online" || task.DepartmentID != fact.DepartmentCWC || task.Principal.Role != auth.RoleStudent {
		outcome = "denied"
	} else if config.RefundStatusEnabled && r.refunds != nil {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		status, err := r.refunds.LatestRefundStatus(ctx, task.Principal.UserID)
		if err == nil && ctx.Err() == nil {
			switch status {
			case "pending", "processing", "paid", "declined", "not_found":
				outcome = status
				if demo, ok := r.refunds.(*DemoRefundReader); ok {
					if record, exists := demo.Record(task.Principal.UserID); exists {
						result.RefundDemo = &record
					}
				}
			}
		}
	}
	source := "finance_projection"
	if result.RefundDemo != nil {
		source = "local_demo"
	}
	result.Business = &BusinessResult{Operation: GetMyRefundStatus, TaskID: task.TaskID, OwnerID: task.Principal.UserID, Source: source, ObservedAt: time.Now().UTC(), Status: outcome, Demo: result.RefundDemo}
	result.RefundStatus = outcome
	result.Status, result.StopReason = StatusSuccess, StopCompleted
	if outcome == "unavailable" || outcome == "not_found" || outcome == "denied" {
		result.Status, result.StopReason = StatusPartial, StopToolFailure
	}
	result.Latency = time.Since(start)
	result.Trace.Status, result.Trace.StopReason = result.Status, result.StopReason
	result.ToolRuns = []ToolRun{{Tool: "latest_refund_status", Status: string(result.Status), Duration: result.Latency}}
	result.Trace.ToolRuns = result.ToolRuns
	result.Usage.ToolCalls = 1
	return result
}
