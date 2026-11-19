package department

import (
	"time"
)

type BusinessResult struct {
	Operation  Operation
	TaskID     string
	OwnerID    string
	Source     string
	ObservedAt time.Time
	Status     string
	Demo       *RefundDemo
}

func ValidateBusinessResult(task DepartmentTask, result DepartmentResult, now time.Time) bool {
	c, err := ValidateCapability(task)
	b := result.Business
	if err != nil || c.Execution != "fixed_tool" || b == nil || result.Status != StatusSuccess || result.TaskID != task.TaskID || result.DepartmentID != task.DepartmentID {
		return false
	}
	if b.Operation != c.Operation || b.TaskID != task.TaskID || b.OwnerID != task.Principal.UserID || b.ObservedAt.IsZero() || b.ObservedAt.After(now) || now.Sub(b.ObservedAt) > c.Timeout+time.Minute {
		return false
	}
	switch b.Status {
	case "pending", "processing", "paid", "declined":
	default:
		return false
	}
	if b.Source == "finance_projection" {
		return b.Demo == nil
	}
	if b.Source != "local_demo" || b.Demo == nil {
		return false
	}
	d := b.Demo
	return d.UserID == b.OwnerID && d.Status == b.Status && d.Currency == "AUD" && d.AmountMinor > 0 && len(d.Reference) > 5 && d.Reference[:5] == "DEMO-" && d.SourceURL == "https://www.monash.edu/students/admin/fees/refunds-remission-credit/apply-refund"
}
