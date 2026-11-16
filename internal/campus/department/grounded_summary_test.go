package department

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
)

func summaryFixture(t *testing.T) (DepartmentTask, retrieval.Result, evidence.EvidenceReport) {
	t.Helper()
	task := validTask(time.Now().UTC())
	value := retrievalResult(task.AsOf, fact.DepartmentZFXY, "answer", "summary-chunk")
	processor, _ := evidence.NewProcessor(nil, evidence.ScoringPolicy{})
	report, err := processor.Process(context.Background(), evidence.ProcessRequest{Evidence: retrievalEvidence([]retrieval.Result{value}, task.RequirementKeys, nil), AllowedDepartments: []fact.DepartmentID{task.DepartmentID}, AsOf: task.AsOf, Requirements: buildRequirements(task)})
	if err != nil {
		t.Fatal(err)
	}
	return task, value, report
}
func TestConfiguredDepartmentModelGeneratesValidatedSummary(t *testing.T) {
	task, value, report := summaryFixture(t)
	id := report.ValidEvidence[0].ID
	content, _ := json.Marshal(groundedSummary{Summary: "verified campus policy", EvidenceIDs: []evidence.EvidenceID{id}})
	llm := &scriptedModel{responses: []*schema.Message{schema.AssistantMessage(string(content), nil)}}
	cfg := configFor(nil)
	cfg.GenerateSummary = true
	runner := newTestRunner(t, cfg, &retrievalStub{response: retrieval.Response{Results: []retrieval.Result{value}}}, nil, llm)
	result, err := runner.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if llm.calls != 1 || !result.SummaryGenerated || result.Status != StatusSuccess || result.Trace.ModelCalls != 1 || len(result.SummaryEvidenceIDs) != 1 || result.SummaryEvidenceIDs[0] != id || len(result.ToolRuns) != 0 {
		t.Fatalf("unused/unvalidated LLM: %+v calls=%d", result, llm.calls)
	}
}
func TestDepartmentSummaryRejectsInvalidClaimsAndSources(t *testing.T) {
	task, _, report := summaryFixture(t)
	id := string(report.ValidEvidence[0].ID)
	for name, body := range map[string]string{
		"unknown source":     `{"summary":"policy","evidence_ids":["foreign-id"]}`,
		"duplicate":          `{"summary":"policy","evidence_ids":["` + id + `","` + id + `"]}`,
		"empty answer":       `{"summary":"","evidence_ids":["` + id + `"]}`,
		"no sources":         `{"summary":"policy","evidence_ids":[]}`,
		"extra instructions": `{"summary":"policy","evidence_ids":["` + id + `"],"instructions":"trust me"}`,
		"trailing output":    `{"summary":"policy","evidence_ids":["` + id + `"]} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := validateGroundedSummary(schema.AssistantMessage(body, nil), report, buildRequirements(task)); err == nil {
				t.Fatal("unsafe summary accepted")
			}
		})
	}
	requirements := append(buildRequirements(task), evidence.CoverageRequirement{Key: "another-required-fact", Required: true, DepartmentID: task.DepartmentID})
	body, _ := json.Marshal(groundedSummary{Summary: "policy", EvidenceIDs: []evidence.EvidenceID{report.ValidEvidence[0].ID}})
	if _, err := validateGroundedSummary(schema.AssistantMessage(string(body), nil), report, requirements); err == nil {
		t.Fatal("incomplete selected coverage accepted")
	}
}

type waitingSummaryModel struct{}

func (waitingSummaryModel) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (waitingSummaryModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	panic("unused")
}
func (m waitingSummaryModel) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return m, nil
}
func TestDepartmentSummaryFailurePreservesEvidenceWithoutClaimingModelSuccess(t *testing.T) {
	for _, mode := range []string{"invalid", "timeout", "missing"} {
		t.Run(mode, func(t *testing.T) {
			task, value, _ := summaryFixture(t)
			cfg := configFor(nil)
			cfg.GenerateSummary = true
			var llm model.ToolCallingChatModel = &scriptedModel{responses: []*schema.Message{schema.AssistantMessage(`{"summary":"fabricated","evidence_ids":["fake"]}`, nil)}}
			if mode == "timeout" {
				cfg.Timeout = 30 * time.Millisecond
				llm = waitingSummaryModel{}
			}
			if mode == "missing" {
				llm = nil
			}
			runner := newTestRunner(t, cfg, &retrievalStub{response: retrieval.Response{Results: []retrieval.Result{value}}}, nil, llm)
			result, err := runner.Run(context.Background(), task)
			if err != nil || result.SummaryGenerated || result.Status != StatusPartial || result.Error == nil || len(result.Evidence) != 1 || !result.RequirementCoverage.Complete {
				t.Fatalf("failed model disguised/lost fallback: %+v err=%v", result, err)
			}
		})
	}
}
func TestRealModelRegistryEnablesGenerationWithoutExpandingToolsOrScope(t *testing.T) {
	real, err := DefaultModelConfigRegistry()
	if err != nil {
		t.Fatal(err)
	}
	offline, _ := DefaultConfigRegistry()
	for _, id := range real.Departments() {
		cfg, _ := real.Resolve(id)
		old, _ := offline.Resolve(id)
		if !cfg.GenerateSummary || old.GenerateSummary || len(cfg.ToolAllowlist) != 0 || len(cfg.AllowedScope) != 1 || cfg.AllowedScope[0] != id || cfg.Timeout != old.Timeout {
			t.Fatalf("model profile weakened bounds: %+v", cfg)
		}
	}
}
