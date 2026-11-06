package rerank

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestExternalRerankerUsesBoundedProviderResponse(t *testing.T) {
	transport := roundTripperFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/v1/rerank" {
			t.Errorf("path = %q, want /v1/rerank", request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("Authorization = %q", request.Header.Get("Authorization"))
		}
		var body struct {
			Model     string   `json:"model"`
			Query     string   `json:"query"`
			Documents []string `json:"documents"`
			TopN      int      `json:"top_n"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body.Model != "rerank-test" || body.Query != "checkout" ||
			len(body.Documents) != 2 || body.TopN != 2 {
			t.Errorf("body = %#v", body)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{
				"results":[
					{"index":1,"relevance_score":0.95},
					{"index":0,"relevance_score":0.40}
				]
			}`)),
		}, nil
	})

	reranker, err := NewExternal(ExternalConfig{
		BaseURL: "https://rerank.test/v1",
		APIKey:  "test-key",
		Model:   "rerank-test",
		Timeout: time.Second,
	})
	if err != nil {
		t.Fatalf("NewExternal() error = %v", err)
	}
	reranker.client.Transport = transport
	results, err := reranker.Rerank(
		context.Background(),
		"checkout",
		[]Candidate{
			{ID: "first", Title: "First", Content: "content"},
			{ID: "second", Title: "Second", Content: "content"},
		},
		2,
	)
	if err != nil {
		t.Fatalf("Rerank() error = %v", err)
	}
	if len(results) != 2 ||
		results[0].Candidate.ID != "second" ||
		results[0].Score != 0.95 ||
		results[0].Provider != externalProvider {
		t.Fatalf("results = %#v", results)
	}
	stats := reranker.Snapshot()
	if stats.Calls != 1 || stats.Successes != 1 || stats.Failures != 0 || stats.LastLatency <= 0 {
		t.Fatalf("stats = %#v", stats)
	}
}

func TestExternalRerankerSendsSiliconFlowRequestShapeAndUsage(t *testing.T) {
	transport := roundTripperFunc(func(request *http.Request) (*http.Response, error) {
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "BAAI/bge-reranker-v2-m3" || body["return_documents"] != false {
			t.Fatalf("body = %#v", body)
		}
		return response(http.StatusOK, `{"results":[{"index":0,"relevance_score":0.9}],"meta":{"tokens":{"input_tokens":12,"output_tokens":0}}}`, map[string]string{
			"x-siliconcloud-trace-id": "trace-safe",
		}), nil
	})
	ranker := newTestExternal(t, transport)
	results, err := ranker.Rerank(context.Background(), "query", []Candidate{{ID: "one", Content: "document"}}, 1)
	if err != nil || len(results) != 1 {
		t.Fatalf("results=%#v err=%v", results, err)
	}
	stats := ranker.Snapshot()
	if stats.InputTokens != 12 || stats.LastTraceID != "trace-safe" {
		t.Fatalf("stats = %#v", stats)
	}
}

func TestExternalRerankerRejectsInvalidResponses(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "invalid json", body: `{`},
		{name: "missing result", body: `{"results":[{"index":0,"relevance_score":0.9}]}`},
		{name: "invalid index", body: `{"results":[{"index":0,"relevance_score":0.9},{"index":3,"relevance_score":0.8}]}`},
		{name: "duplicate index", body: `{"results":[{"index":0,"relevance_score":0.9},{"index":0,"relevance_score":0.8}]}`},
		{name: "invalid score", body: `{"results":[{"index":0,"relevance_score":0.9},{"index":1,"relevance_score":1e999}]}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ranker := newTestExternal(t, roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return response(http.StatusOK, test.body, nil), nil
			}))
			_, err := ranker.Rerank(context.Background(), "query", []Candidate{{ID: "one"}, {ID: "two"}}, 2)
			if err == nil || (!errors.Is(err, ErrInvalidResponse) && !errors.Is(err, ErrEmptyResult)) {
				t.Fatalf("error = %v", err)
			}
			if stats := ranker.Snapshot(); stats.Calls != 1 || stats.Failures != 1 {
				t.Fatalf("stats = %#v", stats)
			}
		})
	}
}

func TestExternalRerankerReturnsSafeProviderErrors(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			ranker := newTestExternal(t, roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return response(status, `{"code":20012,"message":"invalid parameter"}`, map[string]string{
					"x-siliconcloud-trace-id": "trace-id",
				}), nil
			}))
			_, err := ranker.Rerank(context.Background(), "query", []Candidate{{ID: "one"}}, 1)
			var providerErr *ProviderError
			if !errors.As(err, &providerErr) || providerErr.StatusCode != status ||
				providerErr.Code != "20012" || providerErr.Message != "invalid parameter" || providerErr.TraceID != "trace-id" {
				t.Fatalf("error = %#v", err)
			}
			if strings.Contains(err.Error(), "test-key") {
				t.Fatalf("error leaked credential: %v", err)
			}
		})
	}
}

func TestExternalRerankerReadsJSONErrorStringAndDoesNotCountLocalValidation(t *testing.T) {
	ranker := newTestExternal(t, roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusUnauthorized, `"Invalid token"`, nil), nil
	}))
	if _, err := ranker.Rerank(context.Background(), "", []Candidate{{ID: "one"}}, 1); err == nil {
		t.Fatal("empty query error = nil")
	}
	if stats := ranker.Snapshot(); stats.Calls != 0 {
		t.Fatalf("local validation was counted as a provider call: %#v", stats)
	}
	_, err := ranker.Rerank(context.Background(), "query", []Candidate{{ID: "one"}}, 1)
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.Message != "Invalid token" {
		t.Fatalf("error = %#v", err)
	}
}

func TestExternalRerankerHandlesConnectionAndTimeout(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
	}{
		{name: "connection", err: errors.New("connection refused")},
		{name: "timeout", err: context.DeadlineExceeded},
	} {
		t.Run(test.name, func(t *testing.T) {
			ranker := newTestExternal(t, roundTripperFunc(func(*http.Request) (*http.Response, error) { return nil, test.err }))
			_, err := ranker.Rerank(context.Background(), "query", []Candidate{{ID: "one"}}, 1)
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestExternalRerankerHonorsContextCancellation(t *testing.T) {
	ranker := newTestExternal(t, roundTripperFunc(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := ranker.Rerank(ctx, "query", []Candidate{{ID: "one", Content: "document"}}, 1)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error = %v, want context.Canceled and ErrUnavailable", err)
	}
	if stats := ranker.Snapshot(); stats.Calls != 1 || stats.Failures != 1 {
		t.Fatalf("stats = %#v", stats)
	}
}

func TestExternalRerankerSkipsProviderForEmptyCandidates(t *testing.T) {
	ranker := newTestExternal(t, roundTripperFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("provider request must not be sent for an empty candidate list")
		return nil, nil
	}))

	results, err := ranker.Rerank(context.Background(), "query", nil, 1)
	if err != nil || len(results) != 0 {
		t.Fatalf("results=%#v error=%v", results, err)
	}
	if stats := ranker.Snapshot(); stats.Calls != 0 {
		t.Fatalf("stats = %#v", stats)
	}
}

func newTestExternal(t *testing.T, transport http.RoundTripper) *ExternalReranker {
	t.Helper()
	ranker, err := NewExternal(ExternalConfig{BaseURL: "https://api.siliconflow.cn/v1", APIKey: "test-key",
		Model: "BAAI/bge-reranker-v2-m3", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ranker.client.Transport = transport
	return ranker
}

func response(status int, body string, headers map[string]string) *http.Response {
	header := make(http.Header, len(headers)+1)
	header.Set("Content-Type", "application/json")
	for key, value := range headers {
		header.Set(key, value)
	}
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (function roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}
