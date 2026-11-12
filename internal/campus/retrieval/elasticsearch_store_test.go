package retrieval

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

type executorFake struct {
	requests []elasticsearchplatform.Request
	bodies   []string
}

func (f *executorFake) Do(_ context.Context, request elasticsearchplatform.Request) (*http.Response, error) {
	if request.Body != nil {
		body, _ := io.ReadAll(request.Body)
		f.bodies = append(f.bodies, string(body))
		request.Body = bytes.NewReader(body)
	}
	f.requests = append(f.requests, request)
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader(
		`{"hits":{"hits":[{"_id":"chunk_1","_score":1.2,"_source":{"chunk_id":"chunk_1","document_id":"doc_1","version_id":"ver_1","department_id":"dept_jwc","title":"Policy"}}]}}`))}, nil
}

func TestElasticsearchBM25UsesCampusFieldsAndDepartmentFilter(t *testing.T) {
	executor := &executorFake{}
	store, _ := NewElasticsearchStore(executor, "campus-v2", "embed-v1", 3)
	results, err := store.SearchBM25(context.Background(), "deadline", []fact.DepartmentID{fact.DepartmentJWC}, 5)
	if err != nil || len(results) != 1 {
		t.Fatalf("SearchBM25() results=%#v error=%v", results, err)
	}
	body := executor.bodies[0]
	for _, expected := range []string{`title^3`, `section_path^2`, `content`, `department_id`, string(fact.DepartmentJWC)} {
		if !strings.Contains(body, expected) {
			t.Fatalf("BM25 body lacks %q: %s", expected, body)
		}
	}
}

func TestElasticsearchDenseChecksDimensionAndEmbeddingMetadata(t *testing.T) {
	executor := &executorFake{}
	store, _ := NewElasticsearchStore(executor, "campus-v2", "embed-v1", 3)
	if _, err := store.SearchDense(context.Background(), []float32{1, 0}, []fact.DepartmentID{fact.DepartmentJWC}, 5); err == nil {
		t.Fatal("SearchDense() dimension error = nil")
	}
	if _, err := store.SearchDense(context.Background(), []float32{1, 0, 0}, []fact.DepartmentID{fact.DepartmentJWC}, 5); err != nil {
		t.Fatal(err)
	}
	body := executor.bodies[0]
	for _, expected := range []string{`embedding_model`, `embed-v1`, `embedding_dimension`, `embedding_input_version`, `department_id`} {
		if !strings.Contains(body, expected) {
			t.Fatalf("dense body lacks %q: %s", expected, body)
		}
	}
}
