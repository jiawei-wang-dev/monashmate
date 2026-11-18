package department

import (
	"context"
	"errors"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type refundReaderFunc func(context.Context, string) (string, error)

func (f refundReaderFunc) LatestRefundStatus(ctx context.Context, owner string) (string, error) {
	return f(ctx, owner)
}

func TestFinanceLookupUsesAuthenticatedOwnerAndNeverRunsInReplay(t *testing.T) {
	for _, tc := range []struct {
		name       string
		department fact.DepartmentID
		role       auth.Role
		mode       string
		want       string
		calls      int
	}{
		{"self", fact.DepartmentCWC, auth.RoleStudent, "online", "paid", 1},
		{"wrong department", fact.DepartmentJWC, auth.RoleStudent, "online", "denied", 0},
		{"administrator", fact.DepartmentCWC, auth.RoleSystemAdmin, "online", "denied", 0},
		{"replay", fact.DepartmentCWC, auth.RoleStudent, "replay", "denied", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			r := Runner{refunds: refundReaderFunc(func(_ context.Context, owner string) (string, error) {
				calls++
				if owner != "authenticated-student" {
					t.Fatal("lookup used untrusted identity")
				}
				return "paid", nil
			})}
			task := DepartmentTask{DepartmentID: tc.department, ExecutionMode: tc.mode, Principal: auth.Principal{UserID: "authenticated-student", Role: tc.role}, StructuredSlots: map[string]string{"user_id": "other-student"}}
			got := r.lookupRefund(context.Background(), task, DepartmentConfig{RefundStatusEnabled: true}, DepartmentResult{})
			if got.RefundStatus != tc.want || calls != tc.calls {
				t.Fatalf("status=%s calls=%d", got.RefundStatus, calls)
			}
		})
	}
}

func TestFinanceLookupDoesNotExposeBackendError(t *testing.T) {
	r := Runner{refunds: refundReaderFunc(func(context.Context, string) (string, error) { return "paid", errors.New("private backend detail") })}
	task := DepartmentTask{DepartmentID: fact.DepartmentCWC, ExecutionMode: "online", Principal: auth.Principal{UserID: "owner", Role: auth.RoleStudent}}
	result := r.lookupRefund(context.Background(), task, DepartmentConfig{RefundStatusEnabled: true}, DepartmentResult{})
	if result.Status != StatusPartial || result.RefundStatus != "unavailable" || result.Error != nil {
		t.Fatal("unverified or private backend result escaped")
	}
}
