package campusgraph

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type frozenQACase struct {
	ID            string            `json:"id"`
	DepartmentID  fact.DepartmentID `json:"dept_id"`
	Query         string            `json:"query"`
	RelevantFiles []string          `json:"relevant_files"`
}

func TestRequirementsForAcceptedRoute(t *testing.T) {
	requirements := []evidence.CoverageRequirement{
		{Key: "global", Required: true},
		{Key: "zfxy", Required: true, DepartmentID: fact.DepartmentZFXY},
		{Key: "hqaq", Required: true, DepartmentID: fact.DepartmentHQAQ},
		{Key: "yjsy", Required: true, DepartmentID: fact.DepartmentYJSY},
	}
	filtered := requirementsForAcceptedRoute(requirements, []fact.DepartmentID{fact.DepartmentZFXY, fact.DepartmentHQAQ})
	if len(filtered) != 3 || filtered[0].Key != "global" || filtered[1].Key != "zfxy" || filtered[2].Key != "hqaq" {
		t.Fatalf("filtered requirements = %#v", filtered)
	}
}

func TestMissingEvidenceForAcceptedDepartmentRemainsLimited(t *testing.T) {
	models := DeterministicModels{}
	runtime := newTestRuntime(t, models, models, nil, fanoutFunc(func(_ context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
		if len(tasks) != 2 {
			t.Fatalf("tasks = %#v, want two accepted departments", tasks)
		}
		return successfulFanout(tasks[:1]), nil
	}), models, &testSessionService{}, GlobalRetryBudget{MaxSynthesisRetries: 1})
	principal := auth.Principal{UserID: "missing-evidence", Role: auth.RoleDepartmentAdmin,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY, fact.DepartmentHQAQ})}
	result, err := runtime.Run(context.Background(), Request{
		RequestID: "missing-evidence", SessionID: "missing-evidence", Principal: principal,
		RawQuery: "中法开题，同时查询后勤安全要求",
		StructuredInput: StructuredInput{RequestedDepartments: []fact.DepartmentID{
			fact.DepartmentZFXY, fact.DepartmentHQAQ,
		}},
		AsOf: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != OutcomeLimited || result.Verification.Outcome != VerificationLimited {
		t.Fatalf("outcome/verification = %q/%#v", result.Outcome, result.Verification)
	}
	if len(result.Trace.Coverage.Missing) != 1 || result.Trace.Coverage.Missing[0] != "answer_"+string(fact.DepartmentZFXY) &&
		result.Trace.Coverage.Missing[0] != "answer_"+string(fact.DepartmentHQAQ) {
		t.Fatalf("missing coverage = %#v", result.Trace.Coverage.Missing)
	}
}

func TestFrozenQAMockRuntimeE2E(t *testing.T) {
	fixturePath := filepath.Join("..", "..", "..", "testdata", "eval", "real_document_qa.json")
	content, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	var cases []frozenQACase
	if err := json.Unmarshal(content, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 10 {
		t.Fatalf("frozen QA count = %d, want 10", len(cases))
	}
	filesByQuery := make(map[string][]string, len(cases))
	for _, item := range cases {
		filesByQuery[item.Query] = append([]string(nil), item.RelevantFiles...)
	}

	models := DeterministicModels{}
	runtime := newTestRuntime(t, models, models, nil, fanoutFunc(func(_ context.Context, tasks []department.DepartmentTask) (department.FanoutResult, error) {
		results := make([]department.DepartmentResult, 0, len(tasks))
		for _, task := range tasks {
			files := filesByQuery[task.Query]
			if len(files) == 0 {
				t.Fatalf("no frozen source for task query %q", task.Query)
			}
			item := governed(evidence.EvidenceID("EV-"+string(task.DepartmentID)), task.DepartmentID,
				task.RequirementKeys, true)
			item.DocumentID = "doc-" + task.TaskID
			item.VersionID = "ver-" + task.TaskID
			item.ChunkID = "chunk-" + task.TaskID
			item.SourceID = item.ChunkID
			item.Title = files[0]
			item.SectionPath = []string{files[0]}
			item.Metadata["chunk_index"] = 0
			if strings.HasSuffix(strings.ToLower(files[0]), ".pdf") {
				item.Metadata["page_start"] = 1
				item.Metadata["page_end"] = 1
			}
			assertFrozenEvidence(t, item, task.DepartmentID)
			coverage := evidence.BuildCoverage(requirementsForTask(task), []evidence.GovernedEvidence{item})
			results = append(results, department.DepartmentResult{DepartmentID: task.DepartmentID, TaskID: task.TaskID,
				Status: department.StatusSuccess, Evidence: []evidence.GovernedEvidence{item},
				CitationAllowlist: evidence.CitationAllowlist{item.ID: item}, RequirementCoverage: coverage,
				StopReason: department.StopCoverageSatisfied})
		}
		return department.FanoutResult{Status: department.FanoutSuccess, Results: results}, nil
	}), models, &testSessionService{}, GlobalRetryBudget{MaxSynthesisRetries: 1})
	principal := auth.Principal{UserID: "frozen-qa-mock", Role: auth.RoleDepartmentAdmin,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY, fact.DepartmentHQAQ})}
	seenDepartments := map[fact.DepartmentID]int{}

	for index, item := range cases {
		t.Run(item.ID, func(t *testing.T) {
			if strings.TrimSpace(item.Query) == "" || len(item.RelevantFiles) == 0 {
				t.Fatalf("invalid frozen QA fixture: %#v", item)
			}
			result, runErr := runtime.Run(context.Background(), Request{
				RequestID: "frozen-qa-" + item.ID,
				SessionID: "frozen-qa-session-" + item.ID,
				Principal: principal,
				RawQuery:  item.Query,
				StructuredInput: StructuredInput{
					RequestedDepartments: []fact.DepartmentID{item.DepartmentID},
				},
				AsOf: time.Date(2026, 11, 5, 0, index, 0, 0, time.UTC),
			})
			if runErr != nil {
				t.Fatalf("Run() error = %v", runErr)
			}
			if result.Outcome != OutcomeAnswered || !result.Verification.Passed {
				t.Fatalf("outcome/verification = %q/%#v", result.Outcome, result.Verification)
			}
			if len(result.DepartmentIDs) != 1 || result.DepartmentIDs[0] != item.DepartmentID {
				t.Fatalf("departments = %#v, want %q", result.DepartmentIDs, item.DepartmentID)
			}
			if result.Route == nil || len(result.Route.Rejected) != 0 ||
				len(result.Route.DepartmentIDs) != 1 || result.Route.DepartmentIDs[0] != item.DepartmentID {
				t.Fatalf("route = %#v", result.Route)
			}
			if len(result.Citations) != 1 || len(result.Trace.EvidenceIDs) != 1 ||
				result.Citations[0].EvidenceID != result.Trace.EvidenceIDs[0] ||
				result.Citations[0].DepartmentID != item.DepartmentID || result.Citations[0].DocumentID == "" ||
				result.Citations[0].DocumentTitle != item.RelevantFiles[0] || len(result.Citations[0].SectionPath) == 0 ||
				strings.TrimSpace(result.Citations[0].Snippet) == "" || !strings.Contains(result.Answer, "[E1]") {
				t.Fatalf("answer/citations = %q / %#v", result.Answer, result.Citations)
			}
			if !principal.DepartmentScope.Contains(result.Citations[0].DepartmentID) {
				t.Fatalf("citation escaped principal scope: %#v", result.Citations[0])
			}
			seenDepartments[item.DepartmentID]++
		})
	}

	if seenDepartments[fact.DepartmentZFXY] != 6 || seenDepartments[fact.DepartmentHQAQ] != 4 {
		t.Fatalf("department coverage = %#v, want dept_zfxy=6 and dept_hqaq=4", seenDepartments)
	}
}

func assertFrozenEvidence(t *testing.T, item evidence.GovernedEvidence, departmentID fact.DepartmentID) {
	t.Helper()
	if item.SourceType != evidence.SourceRetrieval || item.DepartmentID != departmentID || item.DocumentID == "" ||
		item.VersionID == "" || item.ChunkID == "" || item.SourceID != item.ChunkID || item.Title == "" ||
		strings.TrimSpace(item.Content) == "" || len(item.SectionPath) == 0 || item.Metadata["chunk_index"] != 0 {
		t.Fatalf("incomplete or cross-department evidence: %#v", item)
	}
	if strings.HasSuffix(strings.ToLower(item.Title), ".pdf") &&
		(item.Metadata["page_start"] != 1 || item.Metadata["page_end"] != 1) {
		t.Fatalf("invalid PDF page metadata: %#v", item.Metadata)
	}
}
