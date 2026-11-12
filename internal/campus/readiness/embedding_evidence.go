package readiness

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

// EmbeddingGateEvidence is emitted only by the controlled real-provider
// rebuild/evaluation command. It contains no credentials or document text.
type EmbeddingGateEvidence struct {
	State            GateState                      `json:"state"`
	Reason           string                         `json:"reason,omitempty"`
	Provider         string                         `json:"provider"`
	Model            string                         `json:"model"`
	Dimension        int                            `json:"dimension"`
	Index            string                         `json:"index"`
	InputVersion     string                         `json:"input_version"`
	RealProvider     bool                           `json:"real_provider"`
	ProviderCalls    int                            `json:"provider_calls"`
	ProviderFailures int                            `json:"provider_failures"`
	DocumentCount    int                            `json:"document_count"`
	VersionCount     int                            `json:"version_count"`
	ChunkCount       int                            `json:"chunk_count"`
	EvaluationCases  int                            `json:"evaluation_cases"`
	CompletedAt      time.Time                      `json:"completed_at"`
	RetrievalMetrics map[string]EmbeddingGateMetric `json:"retrieval_metrics"`
}

type EmbeddingGateMetric struct {
	RecallAt5 float64  `json:"recall_at_5"`
	MRR       float64  `json:"mrr"`
	NDCGAt5   *float64 `json:"ndcg_at_5,omitempty"`
}

// ReadEmbeddingGateReport reads the controlled evaluation artifact, not a
// provider credential. The caller chooses the trusted deployment artifact.
func ReadEmbeddingGateReport(path string) (*EmbeddingGateEvidence, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var report struct {
		EmbeddingGate *EmbeddingGateEvidence `json:"embedding_gate"`
	}
	dec := json.NewDecoder(io.LimitReader(file, 4<<20))
	if err := dec.Decode(&report); err != nil {
		return nil, err
	}
	if report.EmbeddingGate == nil || dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("expected a controlled embedding evaluation report")
	}
	return report.EmbeddingGate, nil
}

func validateEmbeddingEvidence(cfg config.Config, evidence *EmbeddingGateEvidence) string {
	if evidence == nil {
		return "provider configured but real controlled evaluation has not been executed"
	}
	if evidence.State != GatePass || !evidence.RealProvider {
		if strings.TrimSpace(evidence.Reason) != "" {
			return evidence.Reason
		}
		return "real embedding evaluation did not pass"
	}
	if !strings.EqualFold(strings.TrimSpace(evidence.Provider), strings.TrimSpace(cfg.Embedding.Provider)) ||
		strings.TrimSpace(evidence.Model) != strings.TrimSpace(cfg.Embedding.Model) ||
		evidence.Dimension != cfg.Embedding.Dimension ||
		strings.TrimSpace(evidence.Index) != strings.TrimSpace(cfg.CampusPublishing.IndexName) ||
		evidence.InputVersion != publishing.EmbeddingInputVersionV1 {
		return "real embedding evidence does not match the configured provider, model, dimension, index, or input version"
	}
	if evidence.ProviderCalls <= 0 || evidence.ProviderFailures != 0 {
		return "real embedding evidence contains no provider calls or records provider failures"
	}
	if evidence.DocumentCount <= 0 || evidence.VersionCount <= 0 || evidence.ChunkCount <= 0 || evidence.EvaluationCases <= 0 {
		return "real embedding evidence has incomplete corpus or evaluation counts"
	}
	if evidence.CompletedAt.IsZero() {
		return "real embedding evidence has no completion time"
	}
	for _, name := range []string{"bm25", "dense", "hybrid_pre_rerank", "hybrid_rerank"} {
		metric, ok := evidence.RetrievalMetrics[name]
		if !ok {
			return fmt.Sprintf("real embedding evidence is missing %s metrics", name)
		}
		if metric.RecallAt5 < 0 || metric.RecallAt5 > 1 || metric.MRR < 0 || metric.MRR > 1 ||
			(metric.NDCGAt5 != nil && (*metric.NDCGAt5 < 0 || *metric.NDCGAt5 > 1)) {
			return fmt.Sprintf("real embedding evidence has invalid %s metrics", name)
		}
	}
	return ""
}
