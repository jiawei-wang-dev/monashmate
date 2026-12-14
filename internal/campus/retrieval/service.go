package retrieval

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/knowledge"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/rerank"
	"go.opentelemetry.io/otel/attribute"
)

type Service struct {
	store     CandidateStore
	validator FactValidator
	embedder  embedding.Provider
	reranker  rerank.Reranker
	config    Config
}

func NewService(store CandidateStore, validator FactValidator, embedder embedding.Provider, reranker rerank.Reranker, config Config) (*Service, error) {
	if store == nil || validator == nil {
		return nil, fmt.Errorf("%w: candidate store and fact validator are required", ErrInvalidArgument)
	}
	if config.Mode == "" {
		config.Mode = ModeHybrid
	}
	if !validMode(config.Mode) || config.BM25TopK <= 0 || config.DenseTopK <= 0 || config.FusionTopK <= 0 ||
		config.RerankTopK <= 0 || config.FinalTopN <= 0 || config.RRFK <= 0 || config.RerankTopK > config.FusionTopK {
		return nil, fmt.Errorf("%w: invalid retrieval mode or limits", ErrInvalidArgument)
	}
	if config.FinalTopN > config.RerankTopK {
		return nil, fmt.Errorf("%w: final top-n must not exceed rerank top-k", ErrInvalidArgument)
	}
	if config.Mode != ModeBM25 && embedder == nil {
		return nil, fmt.Errorf("%w: embedding provider is required for dense retrieval", ErrInvalidArgument)
	}
	if embedder != nil && config.EmbeddingDimension != embedder.Dimension() {
		return nil, fmt.Errorf("%w: query embedding dimension does not match the campus index", ErrInvalidArgument)
	}
	return &Service{store: store, validator: validator, embedder: embedder, reranker: reranker, config: config}, nil
}

func (s *Service) Retrieve(ctx context.Context, request Request) (response Response, resultErr error) {
	started := time.Now()
	mode := request.Mode
	if mode == "" {
		mode = s.config.Mode
	}
	query := strings.TrimSpace(request.Query)
	if query == "" || len(request.AllowedDepartments) == 0 || request.AsOf.IsZero() || !validMode(mode) {
		return Response{}, fmt.Errorf("%w: query, department scope, as-of time, and valid mode are required", ErrInvalidArgument)
	}
	if mode != ModeBM25 && s.embedder == nil {
		return Response{}, fmt.Errorf("%w: dense retrieval is not configured", ErrUnavailable)
	}
	ctx, span := observability.StartSpan(ctx, "campus.retrieval",
		attribute.String("retrieval.mode", string(mode)),
		attribute.Int("department_scope_count", len(request.AllowedDepartments)),
		attribute.Int("query_length", len(query)))
	defer func() {
		response.Stats.TotalTime = time.Since(started)
		metrics.ObserveCampusRetrieval(string(mode), response.Stats.BM25Count, response.Stats.DenseCount,
			response.Stats.FusionCount, response.Stats.RerankCount, response.Stats.PreValidationCount,
			response.Stats.PostValidationCount, response.Stats.FactValidationTime, response.Stats.TotalTime)
		span.SetAttributes(
			attribute.Int("bm25_count", response.Stats.BM25Count),
			attribute.Int("dense_count", response.Stats.DenseCount),
			attribute.Int("fusion_count", response.Stats.FusionCount),
			attribute.Int("post_validation_count", response.Stats.PostValidationCount))
		if resultErr != nil {
			observability.MarkError(span, "Campus retrieval failed")
		}
		span.End()
	}()

	// A provider may mask cancellation or return a fallback after the parent
	// deadline. Stop before starting the next stage or accepting a late result.
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	var bm25, dense []SearchCandidate
	var err error
	if mode == ModeBM25 || mode == ModeHybrid {
		bm25, err = s.store.SearchBM25(ctx, query, request.AllowedDepartments, s.config.BM25TopK)
		if err := ctx.Err(); err != nil {
			return Response{}, err
		}
		if err != nil {
			return Response{}, err
		}
	}
	if mode == ModeDense || mode == ModeHybrid {
		vectors, embedErr := s.embedder.Embed(ctx, []string{query})
		if err := ctx.Err(); err != nil {
			return Response{}, err
		}
		if embedErr != nil || len(vectors) != 1 || len(vectors[0]) != s.config.EmbeddingDimension {
			return Response{}, fmt.Errorf("%w: query embedding failed or returned an invalid dimension", ErrUnavailable)
		}
		dense, err = s.store.SearchDense(ctx, vectors[0], request.AllowedDepartments, s.config.DenseTopK)
		if err := ctx.Err(); err != nil {
			return Response{}, err
		}
		if err != nil {
			return Response{}, err
		}
	}
	response.Stats = Stats{Mode: mode, BM25Count: len(bm25), DenseCount: len(dense)}
	ranked := fuseCandidates(bm25, dense, s.config.RRFK, s.config.FusionTopK)
	response.Stats.FusionCount = len(ranked)
	span.SetAttributes(attribute.StringSlice("bm25_candidates", traceSearchCandidates(bm25)),
		attribute.StringSlice("dense_candidates", traceSearchCandidates(dense)),
		attribute.StringSlice("rrf_candidates", traceRankedCandidates(ranked)))
	response.Stats.PreValidationCount = len(ranked)
	ids := make([]string, 0, len(ranked))
	for _, candidate := range ranked {
		ids = append(ids, candidate.ChunkID)
	}
	validationStarted := time.Now()
	validated, err := s.validator.ValidateChunks(ctx, ids, fact.ValidationScope{
		AllowedDepartments: request.AllowedDepartments,
		AsOf:               request.AsOf,
	})
	response.Stats.FactValidationTime = time.Since(validationStarted)
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	if err != nil {
		return Response{}, err
	}
	rejectedIDs := make([]string, 0, len(ids)-len(validated))
	for _, candidate := range ranked {
		if _, ok := validated[candidate.ChunkID]; !ok {
			rejectedIDs = append(rejectedIDs, candidate.ChunkID)
		}
	}
	ranked = trustedCandidates(ranked, validated)
	if s.reranker != nil && len(ranked) > 0 {
		ranked, err = rerankCandidates(ctx, s.reranker, query, ranked, min(s.config.RerankTopK, len(ranked)))
		if err := ctx.Err(); err != nil {
			return Response{}, err
		}
		if err != nil {
			return Response{}, err
		}
	} else if len(ranked) > s.config.RerankTopK {
		ranked = ranked[:s.config.RerankTopK]
	}
	response.Stats.RerankCount = len(ranked)
	response.Stats.RerankProvider = "rrf"
	if len(ranked) > 0 && ranked[0].RerankProvider != "" {
		response.Stats.RerankProvider = ranked[0].RerankProvider
		response.Stats.RerankFallback = ranked[0].RerankFallback
		response.Stats.RerankApplied = ranked[0].RerankProvider == "external"
	}
	span.SetAttributes(attribute.String("rerank.provider", response.Stats.RerankProvider), attribute.String("rerank.fallback", response.Stats.RerankFallback), attribute.Bool("rerank.applied", response.Stats.RerankApplied))
	acceptedIDs := make([]string, 0, len(validated))
	for _, candidate := range ranked {
		value, ok := validated[candidate.ChunkID]
		if !ok {
			continue
		}
		acceptedIDs = append(acceptedIDs, candidate.ChunkID)
		response.Results = append(response.Results, hydrate(candidate, value, request.AsOf))
		if len(response.Results) == s.config.FinalTopN {
			break
		}
	}
	response.Stats.PostValidationCount = len(response.Results)
	span.SetAttributes(attribute.StringSlice("candidate_ids", ids),
		attribute.StringSlice("accepted_chunk_ids", acceptedIDs),
		attribute.StringSlice("rejected_chunk_ids", rejectedIDs))
	return response, nil
}

func trustedCandidates(values []RankedCandidate, validated map[string]fact.ValidatedChunk) []RankedCandidate {
	trusted := make([]RankedCandidate, 0, len(values))
	for _, candidate := range values {
		value, ok := validated[candidate.ChunkID]
		if !ok {
			continue
		}
		candidate.DocumentID = value.Document.ID
		candidate.VersionID = value.Version.ID
		candidate.DepartmentID = value.Chunk.DepartmentID
		candidate.Title = value.Chunk.Title
		candidate.Content = value.Chunk.Content
		candidate.SectionPath = append([]string(nil), value.Chunk.SectionPath...)
		candidate.Metadata = cloneMetadata(value.Chunk.Metadata)
		trusted = append(trusted, candidate)
	}
	return trusted
}

func validMode(mode Mode) bool {
	return mode == ModeBM25 || mode == ModeDense || mode == ModeHybrid
}

func fuseCandidates(bm25, dense []SearchCandidate, rrfK, limit int) []RankedCandidate {
	toKnowledge := func(values []SearchCandidate) []knowledge.SearchResult {
		results := make([]knowledge.SearchResult, 0, len(values))
		for _, value := range values {
			results = append(results, knowledge.SearchResult{ChunkID: value.ChunkID, DocumentID: value.DocumentID,
				Title: value.Title, Content: value.Content, Score: value.Score, Metadata: cloneMetadata(value.Metadata)})
		}
		return results
	}
	fused := knowledge.FuseRRF(toKnowledge(bm25), toKnowledge(dense), rrfK, limit)
	byID := make(map[string]SearchCandidate, len(bm25)+len(dense))
	bm25Ranks := make(map[string]int, len(bm25))
	denseRanks := make(map[string]int, len(dense))
	for index, candidate := range bm25 {
		byID[candidate.ChunkID] = candidate
		rank := index + 1
		bm25Ranks[candidate.ChunkID] = rank
	}
	for index, candidate := range dense {
		if _, exists := byID[candidate.ChunkID]; !exists {
			byID[candidate.ChunkID] = candidate
		}
		rank := index + 1
		denseRanks[candidate.ChunkID] = rank
	}
	results := make([]RankedCandidate, 0, len(fused))
	for _, item := range fused {
		candidate := RankedCandidate{SearchCandidate: byID[item.ChunkID], BM25Score: item.BM25Score,
			DenseScore: item.VectorScore, RRFScore: item.Score}
		if rank, ok := bm25Ranks[item.ChunkID]; ok {
			candidate.BM25Rank = &rank
		}
		if rank, ok := denseRanks[item.ChunkID]; ok {
			candidate.DenseRank = &rank
		}
		results = append(results, candidate)
	}
	return results
}

func rerankCandidates(ctx context.Context, provider rerank.Reranker, query string, values []RankedCandidate, topK int) ([]RankedCandidate, error) {
	candidates := make([]rerank.Candidate, 0, len(values))
	byID := make(map[string]RankedCandidate, len(values))
	for _, value := range values {
		candidate := rerank.Candidate{ID: value.ChunkID, ChunkID: value.ChunkID, DocumentID: value.DocumentID,
			Title: value.Title, Content: value.Content, Score: value.RRFScore, HybridScore: value.RRFScore,
			Metadata: cloneMetadata(value.Metadata)}
		if value.BM25Score != nil {
			candidate.BM25Score = *value.BM25Score
		}
		if value.DenseScore != nil {
			candidate.VectorScore = *value.DenseScore
		}
		candidates = append(candidates, candidate)
		byID[value.ChunkID] = value
	}
	results, err := provider.Rerank(ctx, query, candidates, topK)
	if err != nil {
		return nil, err
	}
	ranked := make([]RankedCandidate, 0, len(results))
	for _, result := range results {
		value, ok := byID[result.Candidate.ChunkID]
		if !ok {
			return nil, fmt.Errorf("%w: reranker returned an unknown chunk", ErrUnavailable)
		}
		score := result.Score
		value.RerankScore = &score
		if result.Provider == "rrf" {
			value.RerankScore = nil
		}
		value.RerankProvider = result.Provider
		value.RerankFallback = result.FallbackReason
		ranked = append(ranked, value)
	}
	return ranked, nil
}

func hydrate(candidate RankedCandidate, value fact.ValidatedChunk, validatedAt time.Time) Result {
	title := value.Document.Title
	if title == "" {
		title = value.Chunk.Title
	}
	return Result{ChunkID: value.Chunk.ID, DocumentID: value.Document.ID, VersionID: value.Version.ID,
		SourceFilename: value.Version.SourceFilename, DocumentType: value.Document.DocumentType,
		DocumentSourceType: value.Document.SourceType, VersionStatus: value.Version.Status,
		DepartmentID: value.Chunk.DepartmentID, Title: title, Content: value.Chunk.Content,
		SectionPath: append([]string(nil), value.Chunk.SectionPath...), ChunkIndex: value.Chunk.ChunkIndex,
		PageStart: value.Chunk.PageStart, PageEnd: value.Chunk.PageEnd, ContentHash: value.Chunk.ContentHash,
		EffectiveAt: value.Version.EffectiveAt, ExpiresAt: value.Version.ExpiresAt,
		Metadata: cloneMetadata(value.Chunk.Metadata), BM25Score: candidate.BM25Score, BM25Rank: candidate.BM25Rank,
		DenseScore: candidate.DenseScore, DenseRank: candidate.DenseRank, RRFScore: candidate.RRFScore,
		RerankScore: candidate.RerankScore, RerankProvider: candidate.RerankProvider,
		RerankFallback: candidate.RerankFallback,
		FactValidation: FactValidationProvenance{Validated: true, Validator: FactValidatorMySQLBatch, ValidatedAt: validatedAt}}
}

func cloneMetadata(source map[string]any) map[string]any {
	result := make(map[string]any, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func traceSearchCandidates(values []SearchCandidate) []string {
	result := make([]string, 0, len(values))
	for index, value := range values {
		result = append(result, fmt.Sprintf("%s:rank=%d:score=%.6f", value.ChunkID, index+1, value.Score))
	}
	return result
}

func traceRankedCandidates(values []RankedCandidate) []string {
	result := make([]string, 0, len(values))
	for index, value := range values {
		result = append(result, fmt.Sprintf("%s:rank=%d:rrf=%.6f", value.ChunkID, index+1, value.RRFScore))
	}
	return result
}
