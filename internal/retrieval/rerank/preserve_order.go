package rerank

import "context"

type preserveOrderReranker struct{}

// NewPreserveOrder preserves the caller's validated candidate order on failure.
func NewPreserveOrder() Reranker { return preserveOrderReranker{} }
func (preserveOrderReranker) Rerank(ctx context.Context, _ string, candidates []Candidate, topK int) ([]Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limit, err := boundedTopK(topK, len(candidates))
	if err != nil {
		return nil, err
	}
	results := make([]Result, 0, limit)
	for _, candidate := range candidates[:limit] {
		results = append(results, Result{Candidate: candidate, Score: candidate.HybridScore, Provider: "rrf", Reason: "preserved_validated_candidate_order"})
	}
	return results, nil
}
