package publishing

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	"go.opentelemetry.io/otel/attribute"
)

const maximumElasticsearchResponse = 8 << 20

type ElasticsearchStore struct {
	client          elasticsearchplatform.Executor
	index           string
	vectorDimension int
}

func NewElasticsearchStore(client elasticsearchplatform.Executor, index string) (*ElasticsearchStore, error) {
	return NewElasticsearchStoreWithVector(client, index, 0)
}

func NewElasticsearchStoreWithVector(client elasticsearchplatform.Executor, index string, vectorDimension int) (*ElasticsearchStore, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: Elasticsearch client is required", ErrInvalidArgument)
	}
	index = strings.TrimSpace(index)
	if index == "" {
		return nil, fmt.Errorf("%w: campus index name is required", ErrInvalidArgument)
	}
	if vectorDimension < 0 {
		return nil, fmt.Errorf("%w: vector dimension must not be negative", ErrInvalidArgument)
	}
	return &ElasticsearchStore{client: client, index: index, vectorDimension: vectorDimension}, nil
}

func (s *ElasticsearchStore) EnsureIndex(ctx context.Context) error {
	response, err := s.client.Do(ctx, elasticsearchplatform.Request{Method: http.MethodHead, Path: "/" + url.PathEscape(s.index)})
	if err != nil {
		return unavailable("check campus index", err)
	}
	if response.StatusCode == http.StatusOK {
		response.Body.Close()
		return s.putMapping(ctx)
	}
	if response.StatusCode != http.StatusNotFound {
		return elasticsearchResponseError(response, "check campus index")
	}
	response.Body.Close()

	body, err := json.Marshal(map[string]any{"mappings": map[string]any{"properties": s.campusIndexProperties()}})
	if err != nil {
		return fmt.Errorf("encode campus index mapping: %w", err)
	}
	response, err = s.client.Do(ctx, elasticsearchplatform.Request{
		Method: http.MethodPut, Path: "/" + url.PathEscape(s.index),
		Body: bytes.NewReader(body), ContentType: "application/json",
	})
	if err != nil {
		return unavailable("create campus index", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return elasticsearchResponseError(response, "create campus index")
	}
	return nil
}

func (s *ElasticsearchStore) putMapping(ctx context.Context) error {
	body, err := json.Marshal(map[string]any{"properties": s.campusIndexProperties()})
	if err != nil {
		return fmt.Errorf("encode campus index mapping: %w", err)
	}
	response, err := s.client.Do(ctx, elasticsearchplatform.Request{
		Method: http.MethodPut, Path: "/" + url.PathEscape(s.index) + "/_mapping",
		Body: bytes.NewReader(body), ContentType: "application/json",
	})
	if err != nil {
		return unavailable("update campus index mapping", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return elasticsearchResponseError(response, "update campus index mapping")
	}
	return nil
}

func (s *ElasticsearchStore) campusIndexProperties() map[string]any {
	properties := map[string]any{
		"chunk_id":                map[string]string{"type": "keyword"},
		"document_id":             map[string]string{"type": "keyword"},
		"version_id":              map[string]string{"type": "keyword"},
		"department_id":           map[string]string{"type": "keyword"},
		"title":                   map[string]string{"type": "text", "analyzer": "cjk"},
		"content":                 map[string]string{"type": "text", "analyzer": "cjk"},
		"section_path":            map[string]any{"type": "text", "analyzer": "cjk", "fields": map[string]any{"keyword": map[string]string{"type": "keyword"}}},
		"chunk_index":             map[string]string{"type": "integer"},
		"page_start":              map[string]string{"type": "integer"},
		"page_end":                map[string]string{"type": "integer"},
		"content_hash":            map[string]string{"type": "keyword"},
		"status":                  map[string]string{"type": "keyword"},
		"effective_at":            map[string]string{"type": "date"},
		"expires_at":              map[string]string{"type": "date"},
		"metadata":                map[string]any{"type": "object", "dynamic": true},
		"embedding_model":         map[string]string{"type": "keyword"},
		"embedding_dimension":     map[string]string{"type": "integer"},
		"embedding_input_version": map[string]string{"type": "keyword"},
	}
	if s.vectorDimension > 0 {
		properties["embedding"] = map[string]any{"type": "dense_vector", "dims": s.vectorDimension, "index": true, "similarity": "cosine"}
	}
	return properties
}

func (s *ElasticsearchStore) BulkUpsert(ctx context.Context, chunks []IndexChunk, bulkSize int) (resultErr error) {
	if bulkSize <= 0 {
		return fmt.Errorf("%w: bulk size must be positive", ErrInvalidArgument)
	}
	ctx, span := observability.StartSpan(ctx, "campus.elasticsearch.bulk_upsert",
		attribute.String("elasticsearch.index", s.index), attribute.Int("chunk_count", len(chunks)))
	started := time.Now()
	defer func() {
		metrics.ObserveCampusESBulk(resultErr == nil, len(chunks), time.Since(started))
		if resultErr != nil {
			observability.MarkError(span, "Campus Elasticsearch bulk upsert failed")
		}
		span.End()
	}()
	for start := 0; start < len(chunks); start += bulkSize {
		end := start + bulkSize
		if end > len(chunks) {
			end = len(chunks)
		}
		if err := s.bulk(ctx, chunks[start:end]); err != nil {
			return err
		}
	}
	return nil
}

func (s *ElasticsearchStore) bulk(ctx context.Context, chunks []IndexChunk) error {
	if len(chunks) == 0 {
		return nil
	}
	var body bytes.Buffer
	writer := bufio.NewWriter(&body)
	encoder := json.NewEncoder(writer)
	for _, chunk := range chunks {
		if chunk.ChunkID == "" {
			return fmt.Errorf("%w: chunk ID is required", ErrInvalidArgument)
		}
		if err := encoder.Encode(map[string]any{"index": map[string]string{"_index": s.index, "_id": chunk.ChunkID}}); err != nil {
			return fmt.Errorf("encode campus bulk action: %w", err)
		}
		if err := encoder.Encode(chunk); err != nil {
			return fmt.Errorf("encode campus bulk document: %w", err)
		}
	}
	if err := writer.Flush(); err != nil {
		return fmt.Errorf("flush campus bulk request: %w", err)
	}
	response, err := s.client.Do(ctx, elasticsearchplatform.Request{
		Method: http.MethodPost, Path: "/_bulk?refresh=wait_for",
		Body: &body, ContentType: "application/x-ndjson",
	})
	if err != nil {
		return unavailable("bulk upsert campus chunks", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return elasticsearchResponseError(response, "bulk upsert campus chunks")
	}
	var result struct {
		Errors bool `json:"errors"`
		Items  []map[string]struct {
			Status int             `json:"status"`
			Error  json.RawMessage `json:"error"`
		} `json:"items"`
	}
	if err := decodeElasticsearchJSON(response.Body, &result); err != nil {
		return fmt.Errorf("decode campus bulk response: %w", err)
	}
	if len(result.Items) != len(chunks) {
		return fmt.Errorf("%w: bulk returned %d items for %d chunks", ErrIndexValidation, len(result.Items), len(chunks))
	}
	for index, item := range result.Items {
		entry, ok := item["index"]
		if !ok || entry.Status < 200 || entry.Status >= 300 || len(entry.Error) > 0 && string(entry.Error) != "null" {
			return fmt.Errorf("%w: bulk item %d failed with status %d: %s", ErrUnavailable, index, entry.Status, entry.Error)
		}
	}
	if result.Errors {
		return fmt.Errorf("%w: Elasticsearch reported campus bulk errors", ErrUnavailable)
	}
	return nil
}

func (s *ElasticsearchStore) CountByVersion(ctx context.Context, versionID string) (int64, error) {
	body, err := json.Marshal(map[string]any{"query": map[string]any{"term": map[string]string{"version_id": versionID}}})
	if err != nil {
		return 0, fmt.Errorf("encode campus count query: %w", err)
	}
	response, err := s.client.Do(ctx, elasticsearchplatform.Request{
		Method: http.MethodPost, Path: "/" + url.PathEscape(s.index) + "/_count",
		Body: bytes.NewReader(body), ContentType: "application/json",
	})
	if err != nil {
		return 0, unavailable("count indexed campus chunks", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return 0, elasticsearchResponseError(response, "count indexed campus chunks")
	}
	var result struct {
		Count int64 `json:"count"`
	}
	if err := decodeElasticsearchJSON(response.Body, &result); err != nil {
		return 0, fmt.Errorf("decode campus count response: %w", err)
	}
	return result.Count, nil
}

func (s *ElasticsearchStore) CountAll(ctx context.Context) (int64, error) {
	return s.count(ctx, map[string]any{"match_all": map[string]any{}})
}

func (s *ElasticsearchStore) CountByEmbeddingMetadata(ctx context.Context, model string, dimension int, inputVersion string) (int64, error) {
	if strings.TrimSpace(model) == "" || dimension <= 0 || strings.TrimSpace(inputVersion) == "" {
		return 0, fmt.Errorf("%w: embedding model, dimension, and input version are required", ErrInvalidArgument)
	}
	return s.count(ctx, map[string]any{"bool": map[string]any{"filter": []any{
		map[string]any{"term": map[string]string{"embedding_model": model}},
		map[string]any{"term": map[string]int{"embedding_dimension": dimension}},
		map[string]any{"term": map[string]string{"embedding_input_version": inputVersion}},
		map[string]any{"exists": map[string]string{"field": "embedding"}},
	}}})
}

func (s *ElasticsearchStore) count(ctx context.Context, query map[string]any) (int64, error) {
	body, err := json.Marshal(map[string]any{"query": query})
	if err != nil {
		return 0, fmt.Errorf("encode campus count query: %w", err)
	}
	response, err := s.client.Do(ctx, elasticsearchplatform.Request{
		Method: http.MethodPost, Path: "/" + url.PathEscape(s.index) + "/_count",
		Body: bytes.NewReader(body), ContentType: "application/json",
	})
	if err != nil {
		return 0, unavailable("count indexed campus chunks", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return 0, elasticsearchResponseError(response, "count indexed campus chunks")
	}
	var result struct {
		Count int64 `json:"count"`
	}
	if err := decodeElasticsearchJSON(response.Body, &result); err != nil {
		return 0, fmt.Errorf("decode campus count response: %w", err)
	}
	return result.Count, nil
}

func (s *ElasticsearchStore) CheckChunkIDs(ctx context.Context, versionID string, chunkIDs []string) error {
	body, err := json.Marshal(map[string]any{"ids": chunkIDs})
	if err != nil {
		return fmt.Errorf("encode campus chunk identity query: %w", err)
	}
	response, err := s.client.Do(ctx, elasticsearchplatform.Request{
		Method: http.MethodPost, Path: "/" + url.PathEscape(s.index) + "/_mget",
		Body: bytes.NewReader(body), ContentType: "application/json",
	})
	if err != nil {
		return unavailable("validate indexed campus chunk identities", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return elasticsearchResponseError(response, "validate indexed campus chunk identities")
	}
	var result struct {
		Docs []struct {
			ID     string `json:"_id"`
			Found  bool   `json:"found"`
			Source struct {
				VersionID string `json:"version_id"`
			} `json:"_source"`
		} `json:"docs"`
	}
	if err := decodeElasticsearchJSON(response.Body, &result); err != nil {
		return fmt.Errorf("decode campus identity response: %w", err)
	}
	if len(result.Docs) != len(chunkIDs) {
		return fmt.Errorf("%w: Elasticsearch returned %d identities for %d chunks", ErrIndexValidation, len(result.Docs), len(chunkIDs))
	}
	for index, document := range result.Docs {
		if !document.Found || document.ID != chunkIDs[index] || document.Source.VersionID != versionID {
			return fmt.Errorf("%w: chunk %s is missing or belongs to another version", ErrIndexValidation, chunkIDs[index])
		}
	}
	return nil
}

func elasticsearchResponseError(response *http.Response, operation string) error {
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, maximumElasticsearchResponse))
	return fmt.Errorf("%w: %s returned %s: %s", ErrUnavailable, operation, response.Status, strings.TrimSpace(string(body)))
}

func decodeElasticsearchJSON(reader io.Reader, target any) error {
	return json.NewDecoder(io.LimitReader(reader, maximumElasticsearchResponse)).Decode(target)
}

var _ IndexStore = (*ElasticsearchStore)(nil)
