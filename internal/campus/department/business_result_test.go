package department

import (
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"testing"
	"time"
)

func TestBusinessVerificationRejectsForeignStaleAndUnlabelledData(t *testing.T) {
	now := time.Now().UTC()
	task := DepartmentTask{TaskID: "task", Operation: GetMyRefundStatus, DepartmentID: fact.DepartmentCWC, AllowedDepartments: []fact.DepartmentID{fact.DepartmentCWC}, ExecutionMode: "online", Principal: auth.Principal{UserID: "owner", Role: auth.RoleStudent, DepartmentScope: auth.NewDepartmentScope(true, nil)}}
	b := BusinessResult{TaskID: "task", Operation: GetMyRefundStatus, OwnerID: "owner", Source: "finance_projection", ObservedAt: now, Status: "paid"}
	r := DepartmentResult{TaskID: "task", DepartmentID: fact.DepartmentCWC, Status: StatusSuccess, Business: &b}
	if !ValidateBusinessResult(task, r, now) {
		t.Fatal("valid result rejected")
	}
	for _, mode := range []string{"owner", "time", "source", "status", "demo"} {
		t.Run(mode, func(t *testing.T) {
			copy := b
			result := r
			result.Business = &copy
			switch mode {
			case "owner":
				copy.OwnerID = "another"
			case "time":
				copy.ObservedAt = now.Add(-time.Hour)
			case "source":
				copy.Source = "model"
			case "status":
				copy.Status = "invented"
			case "demo":
				copy.Source = "local_demo"
			}
			if ValidateBusinessResult(task, result, now) {
				t.Fatal("unverified business result accepted")
			}
		})
	}
}
