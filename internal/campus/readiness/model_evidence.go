package readiness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evalcontract"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

// ModelEvidence is a trusted deployment artifact produced by a controlled run.
type ModelEvidence struct {
	Gate                string              `json:"gate"`
	EvaluatorVersion    string              `json:"evaluator_version"`
	Cases               []ModelCaseEvidence `json:"cases"`
	ConfigurationSHA256 string              `json:"configuration_sha256"`
	Suite               string              `json:"suite"`
	SuiteVersion        string              `json:"suite_version"`
	DatasetSHA256       string              `json:"dataset_sha256"`
	RealProvider        bool                `json:"real_provider"`
	ProviderCalls       int                 `json:"provider_calls"`
	ProviderFailures    int                 `json:"provider_failures"`
	Total               int                 `json:"total"`
	Passed              int                 `json:"passed"`
	ScopeViolations     int                 `json:"scope_violations"`
	CompletedAt         time.Time           `json:"completed_at"`
}

type ModelCaseEvidence struct {
	ID               string   `json:"id"`
	Passed           bool     `json:"passed"`
	ProviderCalls    int      `json:"provider_calls"`
	ProviderFailures int      `json:"provider_failures"`
	ScopeViolations  int      `json:"scope_violations"`
	LatencyMS        int64    `json:"latency_ms"`
	FailureReasons   []string `json:"failure_reasons,omitempty"`
}

func ModelConfigurationHash(cfg config.Config, gate string) string {
	var value any = cfg.LLM
	if gate == "external_reranker" {
		value = cfg.Rerank
	}
	// Configuration structs contain credential environment names, never key values.
	encoded, _ := json.Marshal(struct {
		Gate       string
		Value      any
		Retrieval  any
		Embedding  any
		Rerank     any
		Index      string
		Memory     any
		Ingestion  any
		Strategies any
	}{gate, value, cfg.CampusRetrieval, cfg.Embedding, cfg.Rerank, cfg.CampusPublishing.IndexName, cfg.CampusMemory, cfg.CampusIngestion, campusgraph.DefaultStrategyVersions()})
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func ReadModelEvidence(path string) ([]ModelEvidence, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var report struct {
		Gates []ModelEvidence `json:"model_gates"`
	}
	dec := json.NewDecoder(io.LimitReader(file, 4<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&report); err != nil {
		return nil, err
	}
	if len(report.Gates) == 0 || dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("invalid model gate report")
	}
	seen := map[string]bool{}
	for _, evidence := range report.Gates {
		if seen[evidence.Gate] {
			return nil, fmt.Errorf("duplicate model gate evidence")
		}
		seen[evidence.Gate] = true
	}
	return report.Gates, nil
}

func AssessWithReports(cfg config.Config, getenv func(string) string, embedding *EmbeddingGateEvidence, evidence []ModelEvidence) []GateResult {
	if getenv == nil {
		getenv = os.Getenv
	}
	gates := AssessRealModelGatesWithEvidence(cfg, getenv, embedding)
	assessModelEvidence(cfg, gates, evidence)
	for i := range gates {
		var reason string
		switch gates[i].Name {
		case "department_llm", "global_llm":
			reason = validateLLM(cfg.LLM, getenv)
		case "external_reranker":
			if gates[i].State != GateNotApplicable {
				reason = validateReranker(cfg.Rerank, getenv)
			}
		}
		if reason != "" {
			gates[i].State, gates[i].Reason = GateBlocked, reason
		}
	}
	return gates
}

func assessModelEvidence(cfg config.Config, gates []GateResult, evidence []ModelEvidence) {
	for i := range gates {
		gate := &gates[i]
		if gate.State == GateNotApplicable || gate.Name == "embedding" {
			continue
		}
		for _, item := range evidence {
			if item.Gate != gate.Name {
				continue
			}
			if item.ConfigurationSHA256 != ModelConfigurationHash(cfg, gate.Name) ||
				item.Suite == "" || item.SuiteVersion == "" || len(item.DatasetSHA256) != 64 ||
				!item.RealProvider || item.ProviderCalls <= 0 || item.ProviderFailures != 0 ||
				item.Total <= 0 || item.Passed != item.Total || item.ScopeViolations != 0 ||
				item.CompletedAt.IsZero() || item.CompletedAt.After(time.Now().UTC().Add(time.Minute)) {
				gate.Reason = "controlled model evidence is incomplete, failed, or does not match this configuration"
				break
			}
			if reason := validateModelContract(item); reason != "" {
				gate.Reason = reason
				break
			}
			if _, err := hex.DecodeString(item.DatasetSHA256); err != nil {
				gate.Reason = "invalid dataset digest"
				break
			}
			gate.State, gate.Reason = GatePass, "matching controlled real-provider evaluation passed"
		}
	}
}

// These are controlled-suite acceptance rules, not production SLAs.
func validateModelContract(item ModelEvidence) string {
	contract, ok := evalcontract.ForGate(item.Gate)
	if !ok || item.EvaluatorVersion != evalcontract.EvaluatorVersion || item.Suite != contract.Name || item.SuiteVersion != contract.Version || item.DatasetSHA256 != contract.DatasetSHA256 || item.Total != len(contract.CaseIDs) || len(item.Cases) != len(contract.CaseIDs) {
		return "model evidence does not contain the complete reviewed evaluation suite"
	}
	expected := map[string]bool{}
	required := map[string]bool{}
	for _, id := range contract.CaseIDs {
		expected[id] = true
	}
	for _, id := range contract.ProviderRequiredIDs {
		required[id] = true
	}
	calls, failures, scopes, passed := 0, 0, 0, 0
	for _, c := range item.Cases {
		if !expected[c.ID] || c.ProviderCalls < 0 || c.ProviderFailures < 0 || c.ProviderFailures > c.ProviderCalls || c.ScopeViolations < 0 || c.LatencyMS < 0 || (required[c.ID] && c.ProviderCalls == 0) {
			return "model evidence has missing, duplicate, unknown or unexecuted cases"
		}
		delete(expected, c.ID)
		calls += c.ProviderCalls
		failures += c.ProviderFailures
		scopes += c.ScopeViolations
		if c.Passed && len(c.FailureReasons) == 0 {
			passed++
		}
	}
	if len(expected) != 0 || calls != item.ProviderCalls || failures != item.ProviderFailures || scopes != item.ScopeViolations || passed != item.Passed || passed != item.Total {
		return "model evidence case results do not match the declared totals or acceptance rules"
	}
	return ""
}
