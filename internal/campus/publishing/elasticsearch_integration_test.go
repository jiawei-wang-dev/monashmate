package publishing

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
)

func TestCampusElasticsearchRealIndexAndIdempotentUpsert(t *testing.T) {
	address := os.Getenv("WATCHOPS_CAMPUS_ES_TEST_URL")
	if address == "" {
		t.Skip("WATCHOPS_CAMPUS_ES_TEST_URL is not set; real Elasticsearch integration test not run")
	}
	client, err := elasticsearchplatform.New(elasticsearchplatform.Config{Addresses: []string{address}, RequestTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close(context.Background()) })
	indexName := fmt.Sprintf("monashmate-campus-chunks-test-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		response, deleteErr := client.Do(context.Background(), elasticsearchplatform.Request{Method: http.MethodDelete, Path: "/" + indexName})
		if deleteErr == nil {
			response.Body.Close()
		}
	})
	store, err := NewElasticsearchStoreWithVector(client, indexName, 3)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := store.EnsureIndex(ctx); err != nil {
		t.Fatalf("EnsureIndex() error = %v", err)
	}
	if err := store.EnsureIndex(ctx); err != nil {
		t.Fatalf("idempotent EnsureIndex() error = %v", err)
	}
	chunks := []IndexChunk{
		{ChunkID: "chunk_1", DocumentID: "doc_1", VersionID: "ver_1", Department: fact.DepartmentJWC, Title: "Policy", Content: "first", ContentHash: strings.Repeat("a", 64), Status: fact.VersionActive, Embedding: []float32{1, 0, 0}, EmbeddingModel: "integration", EmbeddingDimension: 3, EmbeddingInputVersion: EmbeddingInputVersionV1},
		{ChunkID: "chunk_2", DocumentID: "doc_1", VersionID: "ver_1", Department: fact.DepartmentJWC, Title: "Policy", Content: "second", ContentHash: strings.Repeat("b", 64), Status: fact.VersionActive, Embedding: []float32{0, 1, 0}, EmbeddingModel: "integration", EmbeddingDimension: 3, EmbeddingInputVersion: EmbeddingInputVersionV1},
	}
	if err := store.BulkUpsert(ctx, chunks, 1); err != nil {
		t.Fatalf("BulkUpsert() error = %v", err)
	}
	chunks[0].Content = "first updated"
	if err := store.BulkUpsert(ctx, chunks, 2); err != nil {
		t.Fatalf("idempotent BulkUpsert() error = %v", err)
	}
	count, err := store.CountByVersion(ctx, "ver_1")
	if err != nil || count != 2 {
		t.Fatalf("CountByVersion() = %d, error = %v", count, err)
	}
	if err := store.CheckChunkIDs(ctx, "ver_1", []string{"chunk_1", "chunk_2"}); err != nil {
		t.Fatalf("CheckChunkIDs() error = %v", err)
	}
	response, err := client.Do(ctx, elasticsearchplatform.Request{Method: http.MethodGet, Path: "/" + indexName + "/_mapping"})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	mapping, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(mapping), `"embedding"`) || !strings.Contains(string(mapping), `"dims":3`) {
		t.Fatalf("mapping status = %s, body = %s", response.Status, mapping)
	}
}
