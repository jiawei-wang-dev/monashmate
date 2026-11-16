package readiness

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

var ErrNotReady = errors.New("campus production runtime is not ready")

type GateState string

const (
	GatePass          GateState = "PASS"
	GateBlocked       GateState = "BLOCKED"
	GateNotApplicable GateState = "NOT_APPLICABLE"
)

type GateResult struct {
	Name      string    `json:"name"`
	State     GateState `json:"state"`
	Provider  string    `json:"provider,omitempty"`
	Model     string    `json:"model,omitempty"`
	Dimension int       `json:"dimension,omitempty"`
	Reason    string    `json:"reason,omitempty"`
}

type Report struct {
	Ready               bool          `json:"ready"`
	LegacyReady         bool          `json:"legacy_ready"`
	CampusReady         bool          `json:"campus_ready"`
	ServingMode         string        `json:"serving_mode"`
	KillSwitch          bool          `json:"kill_switch"`
	Checks              []CheckResult `json:"checks"`
	InfrastructureReady bool          `json:"infrastructure_ready"`
	ModelReleaseReady   bool          `json:"model_release_ready"`
	Gates               []GateResult  `json:"real_model_gates"`
}

type CheckResult struct {
	Name    string `json:"name"`
	Ready   bool   `json:"ready"`
	Message string `json:"message,omitempty"`
}

type Probe interface {
	Name() string
	Check(context.Context) error
}

type ProbeFunc struct {
	ProbeName string
	Run       func(context.Context) error
}

func (p ProbeFunc) Name() string { return p.ProbeName }
func (p ProbeFunc) Check(ctx context.Context) error {
	if p.Run == nil {
		return ErrNotReady
	}
	return p.Run(ctx)
}

type Validator struct {
	config            config.Config
	getenv            func(string) string
	probes            []Probe
	versions          graph.StrategyVersions
	embeddingEvidence *EmbeddingGateEvidence
	modelEvidence     []ModelEvidence
}

func New(cfg config.Config, versions graph.StrategyVersions, probes ...Probe) *Validator {
	return &Validator{config: cfg, getenv: os.Getenv, probes: append([]Probe(nil), probes...), versions: versions}
}

func (v *Validator) SetModelEvidence(evidence []ModelEvidence) { v.modelEvidence = evidence }

func (v *Validator) SetEmbeddingEvidence(evidence *EmbeddingGateEvidence) {
	v.embeddingEvidence = evidence
}

func (v *Validator) Check(ctx context.Context) Report {
	checks := v.staticChecks()
	for _, probe := range v.probes {
		started := time.Now()
		err := probe.Check(ctx)
		result := CheckResult{Name: probe.Name(), Ready: err == nil}
		if err != nil {
			result.Message = sanitizeError(err)
		} else {
			result.Message = fmt.Sprintf("ok (%s)", time.Since(started).Round(time.Millisecond))
		}
		checks = append(checks, result)
	}
	ready := true
	for _, item := range checks {
		ready = ready && item.Ready
	}
	legacyReady := checkReady(checks, "redis") && checkReady(checks, "redis_ping")
	gates := AssessWithReports(v.config, v.getenv, v.embeddingEvidence, v.modelEvidence)
	infrastructureReady := true
	for _, item := range checks {
		switch item.Name {
		case "embedding_provider", "department_llm", "global_llm":
		default:
			infrastructureReady = infrastructureReady && item.Ready
		}
	}

	modelReleaseReady := ready
	for _, gate := range gates {
		modelReleaseReady = modelReleaseReady && (gate.State == GatePass || gate.State == GateNotApplicable)
	}
	return Report{InfrastructureReady: infrastructureReady, ModelReleaseReady: modelReleaseReady, Ready: ready, CampusReady: ready, LegacyReady: legacyReady,
		ServingMode: strings.ToLower(strings.TrimSpace(v.config.CampusRelease.Mode)),
		KillSwitch:  v.config.CampusRelease.KillSwitch, Checks: checks, Gates: gates}
}

func checkReady(checks []CheckResult, name string) bool {
	for _, check := range checks {
		if check.Name == name {
			return check.Ready
		}
	}
	return false
}

func (v *Validator) staticChecks() []CheckResult {
	cfg := v.config
	values := []CheckResult{
		required("mysql", cfg.MySQL.Enabled && strings.TrimSpace(cfg.MySQL.DSN) != "", "MySQL must be enabled and configured"),
		required("redis", strings.TrimSpace(cfg.Redis.Address) != "", "Redis address is required"),
		required("elasticsearch", cfg.Elasticsearch.Enabled && len(cfg.Elasticsearch.Addresses) > 0, "Elasticsearch must be enabled"),
		required("campus_index", strings.TrimSpace(cfg.CampusPublishing.IndexName) != "", "Campus index is required"),
		required("stream_group", strings.TrimSpace(cfg.CampusPublishing.StreamKey) != "" && strings.TrimSpace(cfg.CampusPublishing.ConsumerGroup) != "", "Campus stream and consumer group are required"),
		required("auth", cfg.Auth.Enabled && len(cfg.Auth.HMACSecret) >= 32, "Campus auth requires a secret of at least 32 bytes"),
		required("parser", parserAvailable(cfg.CampusIngestion.PythonExecutable, cfg.CampusIngestion.PythonWorkerPath), "Parser executable/worker is unavailable"),
		required("strategy_versions", v.versions != (graph.StrategyVersions{}), "Strategy versions are required"),
	}
	embedding := validateEmbedding(cfg.Embedding, v.getenv)
	values = append(values, required("embedding_provider", embedding == "", embedding))
	llm := validateLLM(cfg.LLM, v.getenv)
	values = append(values, required("department_llm", llm == "", llm), required("global_llm", llm == "", llm))
	return values
}

func AssessRealModelGates(cfg config.Config, getenv func(string) string) []GateResult {
	return AssessRealModelGatesWithEvidence(cfg, getenv, nil)
}

func AssessRealModelGatesWithEvidence(cfg config.Config, getenv func(string) string, embeddingEvidence *EmbeddingGateEvidence) []GateResult {
	if getenv == nil {
		getenv = os.Getenv
	}
	embedding := GateResult{Name: "embedding", Provider: cfg.Embedding.Provider, Model: cfg.Embedding.Model, Dimension: cfg.Embedding.Dimension}
	if reason := validateEmbedding(cfg.Embedding, getenv); reason != "" {
		embedding.State, embedding.Reason = GateBlocked, reason
	} else if reason := validateEmbeddingEvidence(cfg, embeddingEvidence); reason != "" {
		embedding.State, embedding.Reason = GateBlocked, reason
	} else {
		embedding.State = GatePass
		embedding.Reason = "real provider, index rebuild, and controlled retrieval evaluation passed"
	}
	reranker := GateResult{Name: "external_reranker", Provider: cfg.Rerank.Provider, Model: cfg.Rerank.Model}
	if !cfg.Rerank.Enabled || !strings.EqualFold(cfg.Rerank.Provider, "external") {
		reranker.State, reranker.Reason = GateNotApplicable, "external reranking is not in use"
	} else if reason := validateReranker(cfg.Rerank, getenv); reason != "" {
		reranker.State, reranker.Reason = GateBlocked, reason
	} else {
		reranker.State, reranker.Reason = GateBlocked, "provider configured but real controlled evaluation has not been executed"
	}
	llmReason := validateLLM(cfg.LLM, getenv)
	department := GateResult{Name: "department_llm", Provider: cfg.LLM.Provider, Model: cfg.LLM.Model, State: GateBlocked}
	global := GateResult{Name: "global_llm", Provider: cfg.LLM.Provider, Model: cfg.LLM.Model, State: GateBlocked}
	if llmReason != "" {
		department.Reason, global.Reason = llmReason, llmReason
	} else {
		department.Reason = "provider configured but department real-model suite has not been executed"
		global.Reason = "provider configured but global 19-case suite has not been executed"
	}
	return []GateResult{embedding, reranker, department, global}
}

func validateEmbedding(cfg config.EmbeddingConfig, getenv func(string) string) string {
	if !cfg.Enabled {
		return "real embedding is disabled"
	}
	if !strings.EqualFold(cfg.Provider, "openai_compatible") {
		return "unsupported embedding provider"
	}
	if !validHTTPURL(cfg.BaseURL) || strings.TrimSpace(cfg.Model) == "" || cfg.Dimension <= 0 || cfg.RequestTimeout.Value() <= 0 {
		return "embedding URL, model, dimension, and timeout are required"
	}
	if strings.TrimSpace(cfg.APIKeyEnv) == "" || strings.TrimSpace(getenv(cfg.APIKeyEnv)) == "" {
		return "embedding credential is unavailable"
	}
	return ""
}

func validateReranker(cfg config.RerankConfig, getenv func(string) string) string {
	if !cfg.Enabled || !strings.EqualFold(cfg.Provider, "external") {
		return "external reranker is not enabled"
	}
	if !validHTTPURL(cfg.BaseURL) || strings.TrimSpace(cfg.Model) == "" || cfg.Timeout.Value() <= 0 {
		return "reranker URL, model, and timeout are required"
	}
	if strings.TrimSpace(cfg.APIKeyEnv) == "" || strings.TrimSpace(getenv(cfg.APIKeyEnv)) == "" {
		return "reranker credential is unavailable"
	}
	return ""
}

func validateLLM(cfg config.LLMConfig, getenv func(string) string) string {
	if !cfg.Enabled {
		return "real LLM is disabled"
	}
	if !strings.EqualFold(cfg.Provider, "openai_compatible") {
		return "unsupported LLM provider"
	}
	if !validHTTPURL(cfg.BaseURL) || strings.TrimSpace(cfg.Model) == "" || cfg.RequestTimeout.Value() <= 0 {
		return "LLM URL, model, and timeout are required"
	}
	if strings.TrimSpace(cfg.APIKeyEnv) == "" || strings.TrimSpace(getenv(cfg.APIKeyEnv)) == "" {
		return "LLM credential is unavailable"
	}
	return ""
}

func required(name string, ok bool, message string) CheckResult {
	if ok {
		return CheckResult{Name: name, Ready: true}
	}
	return CheckResult{Name: name, Message: message}
}

func validHTTPURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" && parsed.User == nil
}

func parserAvailable(executable, worker string) bool {
	if _, err := exec.LookPath(strings.TrimSpace(executable)); err != nil {
		return false
	}
	info, err := os.Stat(strings.TrimSpace(worker))
	return err == nil && !info.IsDir()
}

func sanitizeError(err error) string {
	value := strings.TrimSpace(err.Error())
	if len(value) > 256 {
		value = value[:256]
	}
	return value
}
