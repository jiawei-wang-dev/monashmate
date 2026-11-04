package publishing

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
)

type elasticsearchStub struct {
	requests  []elasticsearchplatform.Request
	responses []*http.Response
	err       error
}

func (s *elasticsearchStub) Do(_ context.Context, request elasticsearchplatform.Request) (*http.Response, error) {
	if request.Body != nil {
		body, _ := io.ReadAll(request.Body)
		request.Body = bytes.NewReader(body)
	}
	s.requests = append(s.requests, request)
	if s.err != nil {
		return nil, s.err
	}
	response := s.responses[0]
	s.responses = s.responses[1:]
	return response, nil
}

func TestCampusElasticsearchStoreCreatesMappingAndUsesStableChunkIDs(t *testing.T) {
	executor := &elasticsearchStub{responses: []*http.Response{
		esResponse(http.StatusNotFound, `{}`),
		esResponse(http.StatusOK, `{"acknowledged":true}`),
		esResponse(http.StatusOK, `{"errors":false,"items":[{"index":{"status":201}}]}`),
	}}
	store, err := NewElasticsearchStoreWithVector(executor, "monashmate-campus-chunks-test", 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureIndex(context.Background()); err != nil {
		t.Fatalf("EnsureIndex() error = %v", err)
	}
	if err := store.BulkUpsert(context.Background(), []IndexChunk{{
		ChunkID: "chunk_1", DocumentID: "doc_1", VersionID: "ver_1", Department: fact.DepartmentJWC,
		Title: "Policy", Content: "content", ContentHash: strings.Repeat("a", 64), Status: fact.VersionActive,
	}}, 100); err != nil {
		t.Fatalf("BulkUpsert() error = %v", err)
	}
	mapping, _ := io.ReadAll(executor.requests[1].Body)
	for _, field := range []string{"department_id", "version_id", "section_path", "effective_at", "embedding"} {
		if !strings.Contains(string(mapping), `"`+field+`"`) {
			t.Fatalf("mapping is missing %s: %s", field, mapping)
		}
	}
	if !strings.Contains(string(mapping), `"dims":3`) || !strings.Contains(string(mapping), `"analyzer":"cjk"`) {
		t.Fatalf("mapping lacks explicit vector dimension or CJK analyzer: %s", mapping)
	}
	bulk, _ := io.ReadAll(executor.requests[2].Body)
	if !strings.Contains(string(bulk), `"_id":"chunk_1"`) || strings.Contains(string(bulk), `"embedding"`) {
		t.Fatalf("bulk body = %s", bulk)
	}
}

func TestCampusElasticsearchStoreRejectsPartialBulkFailure(t *testing.T) {
	executor := &elasticsearchStub{responses: []*http.Response{esResponse(http.StatusOK,
		`{"errors":true,"items":[{"index":{"status":429,"error":{"type":"rejected"}}}]}`)}}
	store, _ := NewElasticsearchStore(executor, "campus-test")
	err := store.BulkUpsert(context.Background(), []IndexChunk{{ChunkID: "chunk_1"}}, 10)
	if err == nil || !strings.Contains(err.Error(), "bulk item") {
		t.Fatalf("BulkUpsert() error = %v", err)
	}
}

func TestCampusElasticsearchStoreValidatesCountAndChunkIdentity(t *testing.T) {
	executor := &elasticsearchStub{responses: []*http.Response{
		esResponse(http.StatusOK, `{"count":2}`),
		esResponse(http.StatusOK, `{"docs":[{"_id":"chunk_1","found":true,"_source":{"version_id":"ver_1"}},{"_id":"chunk_2","found":true,"_source":{"version_id":"ver_1"}}]}`),
		esResponse(http.StatusOK, `{"count":2}`),
		esResponse(http.StatusOK, `{"count":2}`),
	}}
	store, _ := NewElasticsearchStore(executor, "campus-test")
	count, err := store.CountByVersion(context.Background(), "ver_1")
	if err != nil || count != 2 {
		t.Fatalf("CountByVersion() count = %d, error = %v", count, err)
	}
	if err := store.CheckChunkIDs(context.Background(), "ver_1", []string{"chunk_1", "chunk_2"}); err != nil {
		t.Fatalf("CheckChunkIDs() error = %v", err)
	}
	if count, err = store.CountAll(context.Background()); err != nil || count != 2 {
		t.Fatalf("CountAll() count = %d, error = %v", count, err)
	}
	if count, err = store.CountByEmbeddingMetadata(context.Background(), "BAAI/bge-m3", 1024, EmbeddingInputVersionV1); err != nil || count != 2 {
		t.Fatalf("CountByEmbeddingMetadata() count = %d, error = %v", count, err)
	}
	metadataQuery, _ := io.ReadAll(executor.requests[3].Body)
	for _, value := range []string{`"embedding_model":"BAAI/bge-m3"`, `"embedding_dimension":1024`, `"embedding_input_version":"campus-title-section-content-v1"`} {
		if !strings.Contains(string(metadataQuery), value) {
			t.Fatalf("metadata count query missing %s: %s", value, metadataQuery)
		}
	}
}

func TestCampusV3MappingUsesBGEM3DimensionAndPreservesSearchFields(t *testing.T) {
	executor := &elasticsearchStub{responses: []*http.Response{
		esResponse(http.StatusNotFound, `{}`), esResponse(http.StatusOK, `{"acknowledged":true}`),
	}}
	store, err := NewElasticsearchStoreWithVector(executor, "monashmate-campus-chunks-v3", 1024)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureIndex(context.Background()); err != nil {
		t.Fatal(err)
	}
	mapping, _ := io.ReadAll(executor.requests[1].Body)
	for _, value := range []string{`"dims":1024`, `"similarity":"cosine"`, `"analyzer":"cjk"`, `"title"`, `"section_path"`, `"content"`, `"department_id"`, `"metadata"`} {
		if !strings.Contains(string(mapping), value) {
			t.Fatalf("v3 mapping missing %s: %s", value, mapping)
		}
	}
}

func esResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body))}
}
