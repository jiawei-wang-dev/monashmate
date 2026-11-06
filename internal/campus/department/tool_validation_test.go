package department

import (
	"context"
	"strings"
	"testing"
	"time"

	campusevidence "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	toolruntime "github.com/jiawei-wang-dev/WatchOps-Lite/internal/tool/runtime"
)

func TestDecodeToolArgumentsIsStrictAndBounded(t *testing.T) {
	valid := `{"query":" policy ","department_id":"dept_zfxy","requirement_keys":["answer","answer"]}`
	arguments, err := decodeToolArguments(valid)
	if err != nil {
		t.Fatal(err)
	}
	if arguments.Query != "policy" || arguments.Limit != defaultToolResultLimit || len(arguments.RequirementKeys) != 1 {
		t.Fatalf("normalized arguments = %#v", arguments)
	}

	tests := []struct {
		name  string
		input string
	}{
		{name: "missing query", input: `{"department_id":"dept_zfxy"}`},
		{name: "unknown field", input: `{"query":"policy","department_id":"dept_zfxy","shell":"id"}`},
		{name: "trailing value", input: `{"query":"policy","department_id":"dept_zfxy"} {}`},
		{name: "missing department", input: `{"query":"policy"}`},
		{name: "invalid limit", input: `{"query":"policy","department_id":"dept_zfxy","limit":101}`},
		{name: "oversized query", input: `{"query":"` + strings.Repeat("问", maxToolQueryRunes+1) + `","department_id":"dept_zfxy"}`},
		{name: "oversized requirement", input: `{"query":"policy","department_id":"dept_zfxy","requirement_keys":["` + strings.Repeat("x", maxToolRequirementRunes+1) + `"]}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := decodeToolArguments(test.input); err == nil {
				t.Fatal("decodeToolArguments() error = nil")
			}
		})
	}
}

func TestScopedToolRejectsInvalidArgumentsBeforeExecution(t *testing.T) {
	tool := &deterministicTool{name: "campus_policy_read"}
	processor, err := campusevidence.NewProcessor(nil, campusevidence.ScoringPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	task := validTask(now)
	state := newExecutionState(task, nil, processor, nil, campusevidence.EvidenceReport{}, configFor([]string{tool.name}))
	adapter, err := newScopedEinoTool(tool, []string{tool.name}, ToolContext{
		PrincipalUserID: task.Principal.UserID,
		DepartmentID:    task.DepartmentID, AllowedDepartments: []fact.DepartmentID{task.DepartmentID},
		TaskID: task.TaskID,
	}, state)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := adapter.InvokableRun(context.Background(),
		`{"query":"","department_id":"dept_zfxy","limit":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if tool.calls != 0 || !strings.Contains(observation, toolruntime.ErrorCodeInvalidArgument) {
		t.Fatalf("invalid call executed: calls=%d observation=%s", tool.calls, observation)
	}
}
