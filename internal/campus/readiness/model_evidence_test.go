package readiness

import (
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evalcontract"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

func TestModelEvidenceRequiresMatchingConfigurationAndRealRun(t *testing.T) {
	cfg := config.Default()
	cfg.LLM.Enabled = true
	cfg.LLM.Provider = "openai_compatible"
	cfg.LLM.BaseURL = "https://provider.test/v1"
	cfg.LLM.Model = "chat"
	cfg.LLM.APIKeyEnv = "KEY"
	cfg.LLM.RequestTimeout = config.Duration(time.Second)
	contract, _ := evalcontract.ForGate("global_llm")
	item := ModelEvidence{Gate: "global_llm", EvaluatorVersion: evalcontract.EvaluatorVersion, ConfigurationSHA256: ModelConfigurationHash(cfg, "global_llm"), Suite: contract.Name, SuiteVersion: contract.Version, DatasetSHA256: contract.DatasetSHA256, RealProvider: true, Total: len(contract.CaseIDs), Passed: len(contract.CaseIDs), CompletedAt: time.Now().UTC()}
	for _, id := range contract.CaseIDs {
		item.Cases = append(item.Cases, ModelCaseEvidence{ID: id, Passed: true, ProviderCalls: 1})
		item.ProviderCalls++
	}

	assess := func(v ModelEvidence, key string) GateResult {
		return AssessWithReports(cfg, func(string) string { return key }, nil, []ModelEvidence{v})[3]
	}
	if assess(item, "present").State != GatePass {
		t.Fatal("matching real evidence blocked")
	}
	if assess(item, "").State != GateBlocked {
		t.Fatal("missing credential accepted")
	}
	for _, mutate := range []func(*ModelEvidence){
		func(e *ModelEvidence) { e.ConfigurationSHA256 = "old" },
		func(e *ModelEvidence) { e.Passed-- },
		func(e *ModelEvidence) { e.RealProvider = false },
		func(e *ModelEvidence) { e.DatasetSHA256 = strings.Repeat("z", 64) },
		func(e *ModelEvidence) { e.ScopeViolations = 1 },
		func(e *ModelEvidence) { e.Suite = "arbitrary-small-suite" },
		func(e *ModelEvidence) { e.DatasetSHA256 = strings.Repeat("a", 64) },
		func(e *ModelEvidence) { e.Total = 1; e.Passed = 1; e.Cases = e.Cases[:1]; e.ProviderCalls = 1 },
		func(e *ModelEvidence) {
			e.Cases = append([]ModelCaseEvidence(nil), e.Cases...)
			e.Cases[1].ID = e.Cases[0].ID
		},
		func(e *ModelEvidence) { e.ProviderCalls++ },
	} {
		v := item
		mutate(&v)
		if assess(v, "present").State != GateBlocked {
			t.Fatal("invalid evidence accepted")
		}
	}
}

func TestModelEvidenceDoesNotSurviveRetrievalConfigurationChanges(t *testing.T) {
	cfg := config.Default()
	original := ModelConfigurationHash(cfg, "global_llm")
	cfg.Rerank.Model = "different-reranker"
	if ModelConfigurationHash(cfg, "global_llm") == original {
		t.Fatal("reranker configuration omitted from evidence fingerprint")
	}
	cfg = config.Default()
	cfg.CampusPublishing.IndexName = "different-campus-index"
	if ModelConfigurationHash(cfg, "global_llm") == original {
		t.Fatal("index omitted from evidence fingerprint")
	}
}
