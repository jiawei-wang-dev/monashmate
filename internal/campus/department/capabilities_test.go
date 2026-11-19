package department

import (
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"testing"
)

func TestCapabilityRegistryRejectsUnauthorizedTasks(t *testing.T) {
	task := DepartmentTask{Operation: GetMyRefundStatus, DepartmentID: fact.DepartmentCWC, AllowedDepartments: []fact.DepartmentID{fact.DepartmentCWC}, ExecutionMode: "online", Principal: auth.Principal{UserID: "student", Role: auth.RoleStudent, DepartmentScope: auth.NewDepartmentScope(true, nil)}}
	if _, err := ValidateCapability(task); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"unknown", "department", "owner", "replay", "admin"} {
		t.Run(mode, func(t *testing.T) {
			c := task
			switch mode {
			case "unknown":
				c.Operation = "invented"
			case "department":
				c.DepartmentID = fact.DepartmentJWC
			case "owner":
				c.UserID = "other"
			case "replay":
				c.ExecutionMode = "replay"
			case "admin":
				c.Principal.Role = auth.RoleSystemAdmin
			}
			if _, err := ValidateCapability(c); err == nil {
				t.Fatal("unauthorized capability admitted")
			}
		})
	}
	legacy := task
	legacy.Operation = ""
	legacy.RefundStatusLookup = true
	if legacy.OperationID() != GetMyRefundStatus {
		t.Fatal("historical task changed")
	}
}

func TestTaskPlanRejectsDuplicateAndUnregisteredOperations(t *testing.T) {
	for _, tasks := range [][]DepartmentTask{
		{{TaskID: "same"}, {TaskID: "same"}},
		{{TaskID: "id", Operation: "invented"}},
		{{TaskID: ""}},
	} {
		if (TaskPlan{Tasks: tasks}).Validate() == nil {
			t.Fatal("invalid plan accepted")
		}
	}
	if err := (TaskPlan{Tasks: []DepartmentTask{{TaskID: "policy", Operation: SearchPolicy}, {TaskID: "refund", Operation: GetMyRefundStatus}}}).Validate(); err != nil {
		t.Fatal(err)
	}
}
