package department

import (
	"fmt"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"time"
)

type Operation string

const (
	SearchPolicy      Operation = "search_policy"
	GetMyRefundStatus Operation = "get_my_refund_status"
)

type Capability struct {
	Operation     Operation
	DepartmentID  fact.DepartmentID
	Execution     string
	Timeout       time.Duration
	ReplayAllowed bool
	OwnerOnly     bool
}

// ResolveCapability is the server-owned catalogue. Model output cannot register operations.
func ResolveCapability(id fact.DepartmentID, op Operation) (Capability, error) {
	if op == "" {
		op = SearchPolicy
	}
	known := false
	for _, d := range fact.FrozenDepartments() {
		if d.ID == id {
			known = true
		}
	}
	if !known {
		return Capability{}, ErrScopeDenied
	}
	switch op {
	case SearchPolicy:
		return Capability{op, id, "retrieval", 15 * time.Second, true, false}, nil
	case GetMyRefundStatus:
		if id == fact.DepartmentCWC {
			return Capability{op, id, "fixed_tool", 2 * time.Second, false, true}, nil
		}
	}
	return Capability{}, fmt.Errorf("%w: unsupported department capability", ErrInvalidTask)
}
func (t DepartmentTask) OperationID() Operation {
	if t.Operation != "" {
		return t.Operation
	}
	if t.RefundStatusLookup {
		return GetMyRefundStatus
	}
	return SearchPolicy
}
func ValidateCapability(task DepartmentTask) (Capability, error) {
	c, err := ResolveCapability(task.DepartmentID, task.OperationID())
	if err != nil {
		return Capability{}, err
	}
	if task.RefundStatusLookup && task.Operation != "" && task.Operation != GetMyRefundStatus {
		return Capability{}, ErrInvalidTask
	}
	if !task.Principal.DepartmentScope.Contains(task.DepartmentID) || !containsDepartment(task.AllowedDepartments, task.DepartmentID) || task.Principal.UserID == "" || (task.UserID != "" && task.UserID != task.Principal.UserID) {
		return Capability{}, ErrScopeDenied
	}
	if !c.ReplayAllowed && task.ExecutionMode != "online" {
		return Capability{}, ErrScopeDenied
	}
	if c.OwnerOnly && task.Principal.Role != auth.RoleStudent {
		return Capability{}, ErrScopeDenied
	}
	return c, nil
}
