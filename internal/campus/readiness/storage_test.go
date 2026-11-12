package readiness

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	es "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
)

type countExecutor func(context.Context, es.Request) (*http.Response, error)

func (f countExecutor) Do(ctx context.Context, request es.Request) (*http.Response, error) {
	return f(ctx, request)
}

func TestCheckIndexKeys(t *testing.T) {
	for _, tt := range []struct {
		name, response string
		ready          bool
	}{
		{"current", `{"count":0,"_shards":{"failed":0}}`, true},
		{"legacy", `{"count":12,"_shards":{"failed":0}}`, false},
		{"partial", `{"count":0,"_shards":{"failed":1}}`, false},
		{"missing_count", `{}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			executor := countExecutor(func(_ context.Context, request es.Request) (*http.Response, error) {
				body, err := io.ReadAll(request.Body)
				if err != nil || request.Path != "/campus-test/_count" ||
					!strings.Contains(string(body), `"dept_zfxy"`) {
					t.Fatalf("unexpected index request %s %s: %v", request.Path, body, err)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tt.response))}, nil
			})
			if err := CheckIndexKeys(context.Background(), executor, "campus-test"); (err == nil) != tt.ready {
				t.Fatalf("CheckIndexKeys() = %v, want ready=%v", err, tt.ready)
			}
		})
	}
}

func TestReconcileActiveChunkIdentity(t *testing.T) {
	chunk := activeChunk{ID: "chunk", Department: "academic-affairs", Document: "doc", Version: "v2", Hash: "hash"}
	for _, tt := range []struct {
		name, result string
		pass         bool
	}{
		{"matching", `{"docs":[{"_id":"chunk","found":true,"_source":{"chunk_id":"chunk","department_id":"academic-affairs","document_id":"doc","version_id":"v2","content_hash":"hash"}}]}`, true},
		{"wrong-hash", `{"docs":[{"_id":"chunk","found":true,"_source":{"chunk_id":"chunk","department_id":"academic-affairs","document_id":"doc","version_id":"v2","content_hash":"old"}}]}`, false},
		{"missing", `{"docs":[{"_id":"chunk","found":false}]}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			executor := countExecutor(func(_ context.Context, req es.Request) (*http.Response, error) {
				if req.Method != http.MethodPost || !strings.HasPrefix(req.Path, "/campus-test/_mget?realtime=false") {
					t.Fatalf("unexpected request: %s %s", req.Method, req.Path)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tt.result))}, nil
			})
			if err := matchActiveChunks(context.Background(), executor, "campus-test", []activeChunk{chunk}); (err == nil) != tt.pass {
				t.Fatalf("got %v", err)
			}
		})
	}
}
