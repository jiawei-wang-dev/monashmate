package retrieval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
)

const maxElasticsearchResponse = 8 << 20

type ElasticsearchStore struct {
	client          elasticsearchplatform.Executor
	index           string
	vectorDimension int
	embeddingModel  string
}

func NewElasticsearchStore(client elasticsearchplatform.Executor, index, embeddingModel string, vectorDimension int) (*ElasticsearchStore, error) {
	if client == nil || strings.TrimSpace(index) == "" || strings.TrimSpace(embeddingModel) == "" || vectorDimension <= 0 {
		return nil, fmt.Errorf("%w: Elasticsearch client, index, embedding model, and dimension are required", ErrInvalidArgument)
	}
	return &ElasticsearchStore{client: client, index: strings.TrimSpace(index), embeddingModel: strings.TrimSpace(embeddingModel), vectorDimension: vectorDimension}, nil
}

func (s *ElasticsearchStore) SearchBM25(ctx context.Context, query string, departments []fact.DepartmentID, limit int) ([]SearchCandidate, error) {
	body := map[string]any{
		"size": limit,
		"query": map[string]any{"bool": map[string]any{
			"must": []any{map[string]any{"multi_match": map[string]any{
				"query": query, "fields": []string{"title^3", "section_path^2", "content"}, "type": "best_fields",
			}}},
			"filter": []any{departmentFilter(departments)},
		}},
		"_source": map[string]any{"excludes": []string{"embedding"}},
	}
	return s.search(ctx, body, "BM25")
}

func (s *ElasticsearchStore) SearchDense(ctx context.Context, vector []float32, departments []fact.DepartmentID, limit int) ([]SearchCandidate, error) {
	if len(vector) != s.vectorDimension {
		return nil, fmt.Errorf("%w: query vector dimension %d does not match %d", ErrInvalidArgument, len(vector), s.vectorDimension)
	}
	body := map[string]any{
		"size": limit,
		"knn": map[string]any{
			"field": "embedding", "query_vector": vector, "k": limit, "num_candidates": max(limit*5, 100),
			"filter": map[string]any{"bool": map[string]any{"filter": []any{
				departmentFilter(departments),
				map[string]any{"term": map[string]any{"embedding_model": s.embeddingModel}},
				map[string]any{"term": map[string]any{"embedding_dimension": s.vectorDimension}},
				map[string]any{"term": map[string]any{"embedding_input_version": publishing.EmbeddingInputVersionV1}},
			}}},
		},
		"_source": map[string]any{"excludes": []string{"embedding"}},
	}
	return s.search(ctx, body, "dense")
}

func departmentFilter(departments []fact.DepartmentID) map[string]any {
	values := make([]string, 0, len(departments))
	for _, department := range departments {
		values = append(values, string(department))
	}
	return map[string]any{"terms": map[string]any{"department_id": values}}
}

func (s *ElasticsearchStore) search(ctx context.Context, body map[string]any, operation string) ([]SearchCandidate, error) {
	if size, ok := body["size"].(int); !ok || size <= 0 {
		return nil, fmt.Errorf("%w: search limit must be positive", ErrInvalidArgument)
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode campus %s search: %w", operation, err)
	}
	response, err := s.client.Do(ctx, elasticsearchplatform.Request{Method: http.MethodPost,
		Path: "/" + url.PathEscape(s.index) + "/_search", Body: bytes.NewReader(encoded), ContentType: "application/json"})
	if err != nil {
		return nil, fmt.Errorf("%w: campus %s search: %v", ErrUnavailable, operation, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("%w: campus %s search returned %s: %s", ErrUnavailable, operation, response.Status, strings.TrimSpace(string(message)))
	}
	var payload struct {
		Hits struct {
			Hits []struct {
				ID     string                `json:"_id"`
				Score  float64               `json:"_score"`
				Source publishing.IndexChunk `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxElasticsearchResponse)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("%w: decode campus %s search: %v", ErrUnavailable, operation, err)
	}
	results := make([]SearchCandidate, 0, len(payload.Hits.Hits))
	for _, hit := range payload.Hits.Hits {
		chunkID := hit.Source.ChunkID
		if chunkID == "" {
			chunkID = hit.ID
		}
		results = append(results, SearchCandidate{ChunkID: chunkID, DocumentID: hit.Source.DocumentID,
			VersionID: hit.Source.VersionID, DepartmentID: hit.Source.Department, Title: hit.Source.Title,
			Content: hit.Source.Content, SectionPath: append([]string(nil), hit.Source.SectionPath...),
			Score: hit.Score, Metadata: cloneMetadata(hit.Source.Metadata)})
	}
	return results, nil
}

var _ CandidateStore = (*ElasticsearchStore)(nil)
