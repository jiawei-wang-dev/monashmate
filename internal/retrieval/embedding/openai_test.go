package embedding

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestOpenAICompatibleUsesVersionedEmbeddingsEndpointAndValidatesResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/v1/embeddings" {
			t.Fatalf("request = %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer test-secret" {
			t.Fatal("missing bearer authorization")
		}
		var body struct {
			Model      string   `json:"model"`
			Input      []string `json:"input"`
			Dimensions int      `json:"dimensions"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Model != "vendor/embedding-model" || body.Dimensions != 3 || len(body.Input) != 2 || body.Input[0] != "中文一" {
			t.Fatalf("request body = %#v", body)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"data":[{"index":1,"embedding":[0,1,0]},{"index":0,"embedding":[1,0,0]}]}`))
	}))
	defer server.Close()

	provider, err := NewOpenAICompatible(OpenAICompatibleConfig{BaseURL: server.URL + "/v1/", APIKey: "test-secret",
		Model: "vendor/embedding-model", Dimension: 3, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	vectors, err := provider.Embed(context.Background(), []string{"中文一", "中文二"})
	if err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 2 || len(vectors[0]) != 3 || vectors[0][0] != 1 || vectors[1][1] != 1 {
		t.Fatalf("vectors = %#v", vectors)
	}
}

func TestSiliconFlowBGEM3OmitsDimensionsAndKeepsBatch(t *testing.T) {
	vector := make([]float32, 1024)
	vector[0] = 1
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if _, exists := body["dimensions"]; exists {
			t.Fatalf("BGE-M3 request unexpectedly contains dimensions: %s", body["dimensions"])
		}
		var model string
		var inputs []string
		if err := json.Unmarshal(body["model"], &model); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(body["input"], &inputs); err != nil {
			t.Fatal(err)
		}
		if model != "BAAI/bge-m3" || len(inputs) != 2 {
			t.Fatalf("model=%q inputs=%#v", model, inputs)
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"data": []any{
			map[string]any{"index": 0, "embedding": vector},
			map[string]any{"index": 1, "embedding": vector},
		}})
	}))
	defer server.Close()

	provider := newSiliconFlowTestProvider(t, server, "BAAI/bge-m3", 1024)
	vectors, err := provider.Embed(context.Background(), []string{"文档一", "文档二"})
	if err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 2 || len(vectors[0]) != 1024 || len(vectors[1]) != 1024 {
		t.Fatalf("vector dimensions=%d/%d/%d", len(vectors), len(vectors[0]), len(vectors[1]))
	}
}

func TestSiliconFlowQwen3EmbeddingKeepsDimensions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body struct {
			Model      string   `json:"model"`
			Input      []string `json:"input"`
			Dimensions *int     `json:"dimensions"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Model != "Qwen/Qwen3-Embedding-0.6B" || body.Dimensions == nil || *body.Dimensions != 3 {
			t.Fatalf("request body=%#v", body)
		}
		_, _ = writer.Write([]byte(`{"data":[{"index":0,"embedding":[1,0,0]}]}`))
	}))
	defer server.Close()

	provider := newSiliconFlowTestProvider(t, server, "Qwen/Qwen3-Embedding-0.6B", 3)
	if _, err := provider.Embed(context.Background(), []string{"query"}); err != nil {
		t.Fatal(err)
	}
}

func TestOpenAICompatibleRejectsCountAndDimensionMismatch(t *testing.T) {
	for _, test := range []struct {
		name     string
		response string
	}{
		{name: "count", response: `{"data":[]}`},
		{name: "dimension", response: `{"data":[{"index":0,"embedding":[1,0]}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(test.response))
			}))
			defer server.Close()
			provider, err := NewOpenAICompatible(OpenAICompatibleConfig{BaseURL: server.URL, APIKey: "secret",
				Model: "BAAI/bge-m3", Dimension: 3, Timeout: time.Second})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := provider.Embed(context.Background(), []string{"input"}); err == nil {
				t.Fatal("invalid provider response was accepted")
			}
		})
	}
}

func TestOpenAICompatibleRejectsNonFiniteVectors(t *testing.T) {
	for name, vector := range map[string][]float32{
		"nan":          {1, float32(math.NaN())},
		"positive_inf": {1, float32(math.Inf(1))},
		"negative_inf": {1, float32(math.Inf(-1))},
	} {
		t.Run(name, func(t *testing.T) {
			if err := validateEmbeddingVector(vector, 2); err == nil {
				t.Fatal("non-finite vector was accepted")
			}
		})
	}
}

func TestOpenAICompatibleReturnsSafeStructuredHTTPError(t *testing.T) {
	const secret = "never-print-this-secret"
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				writer.Header().Set("X-Request-Id", "request-trace-123")
				writer.WriteHeader(status)
				_, _ = writer.Write([]byte(`{"error":{"code":"invalid_dimensions","message":"unsupported dimensions ` + secret + `"}}`))
			}))
			defer server.Close()
			provider, err := NewOpenAICompatible(OpenAICompatibleConfig{BaseURL: server.URL, APIKey: secret,
				Model: "vendor/model", Dimension: 3, Timeout: time.Second})
			if err != nil {
				t.Fatal(err)
			}
			_, err = provider.Embed(context.Background(), []string{"input"})
			var providerErr *ProviderHTTPError
			if !errors.As(err, &providerErr) {
				t.Fatalf("error=%T %v", err, err)
			}
			if providerErr.StatusCode != status || providerErr.Code != "invalid_dimensions" ||
				providerErr.TraceID != "request-trace-123" || !strings.Contains(providerErr.Message, "unsupported dimensions") {
				t.Fatalf("provider error=%#v", providerErr)
			}
			if strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "[REDACTED]") {
				t.Fatalf("unsafe error=%q", err.Error())
			}
		})
	}
}

func TestOpenAICompatibleHonorsTimeoutWithoutLeakingSecret(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
		_, _ = writer.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()
	provider, err := NewOpenAICompatible(OpenAICompatibleConfig{BaseURL: server.URL, APIKey: "never-print-this",
		Model: "BAAI/bge-m3", Dimension: 1024, Timeout: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Embed(context.Background(), []string{"input"})
	if err == nil || strings.Contains(err.Error(), "never-print-this") {
		t.Fatalf("timeout error = %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func newSiliconFlowTestProvider(t *testing.T, server *httptest.Server, model string, dimension int) *OpenAICompatible {
	t.Helper()
	provider, err := NewOpenAICompatible(OpenAICompatibleConfig{BaseURL: "https://api.siliconflow.cn/v1",
		APIKey: "test-secret", Model: model, Dimension: dimension, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	provider.httpClient.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		cloned := request.Clone(request.Context())
		cloned.URL.Scheme = target.Scheme
		cloned.URL.Host = target.Host
		cloned.Host = target.Host
		return http.DefaultTransport.RoundTrip(cloned)
	})
	return provider
}
