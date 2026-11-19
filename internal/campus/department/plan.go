package department

import "fmt"

// TaskPlan contains independently executable tasks. Each task carries its
// server-bound principal, department, question and required outputs.
type TaskPlan struct{ Tasks []DepartmentTask }

func (p TaskPlan) Validate() error {
	seen := map[string]bool{}
	for _, task := range p.Tasks {
		if task.TaskID == "" || seen[task.TaskID] {
			return fmt.Errorf("%w: duplicate or empty task ID", ErrInvalidTask)
		}
		seen[task.TaskID] = true
		if task.OperationID() != SearchPolicy && task.OperationID() != GetMyRefundStatus {
			return fmt.Errorf("%w: unknown operation", ErrInvalidTask)
		}
	}
	return nil
}
