package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	openai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/schema"
)

func TestOpenAICompatibleGeneratePreservesMessagesConfigAndUsage(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-secret" {
			t.Errorf("authorization = %q", got)
		}
		var request struct {
			Model          string `json:"model"`
			MaxTokens      int    `json:"max_tokens"`
			EnableThinking *bool  `json:"enable_thinking"`
			Messages       []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if request.Model != "test-chat" || request.MaxTokens != 321 ||
			request.EnableThinking == nil || *request.EnableThinking {
			t.Errorf("request config = %#v", request)
		}
		if len(request.Messages) != 3 || request.Messages[0].Role != "system" ||
			request.Messages[1].Content != "first" || request.Messages[2].Content != "second" {
			t.Errorf("messages = %#v", request.Messages)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chat-1","object":"chat.completion","created":1,"model":"test-chat","choices":[{"index":0,"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}],"usage":{"prompt_tokens":8,"completion_tokens":2,"total_tokens":10}}`)
	}))
	defer server.Close()

	provider := newTestProvider(t, server.URL+"/v1")
	response, err := provider.Generate(context.Background(), []*schema.Message{
		schema.SystemMessage("rules"),
		schema.UserMessage("first"),
		schema.UserMessage("second"),
	})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if response.Content != "done" || response.ResponseMeta == nil || response.ResponseMeta.Usage.TotalTokens != 10 {
		t.Fatalf("response = %#v", response)
	}
	if response.Extra["llm-provider"] != "openai_compatible" || response.Extra["llm-model"] != "test-chat" {
		t.Fatalf("response metadata = %#v", response.Extra)
	}
	snapshot := provider.Snapshot()
	if calls.Load() != 1 || snapshot.Calls != 1 || snapshot.Succeeded != 1 || snapshot.TotalTokens != 10 {
		t.Fatalf("calls=%d snapshot=%#v", calls.Load(), snapshot)
	}
}

func TestOpenAICompatibleOmitsThinkingExtensionUnlessConfigured(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if _, exists := request["enable_thinking"]; exists {
			t.Fatalf("unexpected provider-specific field: %#v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chat-1","object":"chat.completion","created":1,"model":"test-chat","choices":[{"index":0,"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	cfg := testConfig(server.URL + "/v1")
	cfg.DisableThinking = false
	provider, err := NewOpenAICompatible(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
}

func TestOpenAICompatiblePreservesToolCalls(t *testing.T) {
	server := responseServer(t, http.StatusOK, `{"id":"chat-1","object":"chat.completion","created":1,"model":"test-chat","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call-1","type":"function","function":{"name":"lookup","arguments":"{\"id\":1}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":5,"completion_tokens":3,"total_tokens":8}}`)
	defer server.Close()
	provider := newTestProvider(t, server.URL+"/v1")
	response, err := provider.Generate(context.Background(), []*schema.Message{schema.UserMessage("lookup")})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if len(response.ToolCalls) != 1 || response.ToolCalls[0].Function.Name != "lookup" {
		t.Fatalf("tool calls = %#v", response.ToolCalls)
	}
}

func TestOpenAICompatibleRejectsEmptyAndMalformedResponses(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "empty", body: `{"id":"chat-1","object":"chat.completion","created":1,"model":"test-chat","choices":[{"index":0,"message":{"role":"assistant","content":""},"finish_reason":"stop"}]}`},
		{name: "incomplete", body: `{"id":"chat-1","object":"chat.completion","created":1,"model":"test-chat","choices":[]}`},
		{name: "malformed", body: `{not-json`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := responseServer(t, http.StatusOK, test.body)
			defer server.Close()
			provider := newTestProvider(t, server.URL+"/v1")
			_, err := provider.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")})
			if err == nil {
				t.Fatal("Generate() error = nil")
			}
			if test.name == "empty" && !errors.Is(err, ErrInvalidResponse) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestOpenAICompatibleAllowsMissingUsage(t *testing.T) {
	server := responseServer(t, http.StatusOK, `{"id":"chat-1","object":"chat.completion","created":1,"model":"test-chat","choices":[{"index":0,"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`)
	defer server.Close()
	provider := newTestProvider(t, server.URL+"/v1")
	response, err := provider.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")})
	if err != nil || response.Content != "done" {
		t.Fatalf("response=%#v error=%v", response, err)
	}
	if snapshot := provider.Snapshot(); snapshot.Succeeded != 1 || snapshot.TotalTokens != 0 {
		t.Fatalf("snapshot = %#v", snapshot)
	}
}

func TestOpenAICompatibleClassifiesHTTPFailuresWithoutLeakingKey(t *testing.T) {
	tests := []struct {
		status   int
		category error
	}{
		{status: 400, category: ErrInvalidRequest},
		{status: 401, category: ErrUnauthorized},
		{status: 429, category: ErrRateLimited},
		{status: 500, category: ErrUnavailable},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			server := responseServer(t, test.status, `{"error":{"message":"failure test-secret twice test-secret","type":"provider_error","code":"bad_request-test-secret"}}`)
			defer server.Close()
			provider := newTestProvider(t, server.URL+"/v1")
			_, err := provider.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")})
			if !errors.Is(err, test.category) {
				t.Fatalf("error = %v, want category %v", err, test.category)
			}
			wrapped := fmt.Errorf("generate failed: %w", err)
			if strings.Contains(err.Error(), "test-secret") || strings.Contains(wrapped.Error(), "test-secret") {
				t.Fatalf("error leaked API key: %v", err)
			}
			var providerErr *ProviderError
			if !errors.As(err, &providerErr) || providerErr.StatusCode != test.status ||
				strings.Contains(providerErr.Code, "test-secret") || strings.Contains(providerErr.Message, "test-secret") {
				t.Fatalf("provider error = %#v", providerErr)
			}
			var rawProviderErr *openai.APIError
			if errors.As(err, &rawProviderErr) {
				t.Fatal("classified error exposed the raw provider error chain")
			}
		})
	}
}

func TestOpenAICompatibleHonorsTimeoutAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		time.Sleep(100 * time.Millisecond)
	}))
	defer server.Close()

	cfg := testConfig(server.URL + "/v1")
	cfg.Timeout = 10 * time.Millisecond
	provider, err := NewOpenAICompatible(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewOpenAICompatible() error = %v", err)
	}
	_, err = provider.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")})
	if err == nil {
		t.Fatal("timeout error = nil")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = provider.Generate(ctx, []*schema.Message{schema.UserMessage("hello")})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error = %v", err)
	}
}

func TestOpenAICompatibleRejectsCrossOriginRedirect(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirected.Add(1)
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer source.Close()

	provider := newTestProvider(t, source.URL+"/v1")
	_, err := provider.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")})
	if !errors.Is(err, ErrUnavailable) || redirected.Load() != 0 {
		t.Fatalf("error=%v redirected=%d", err, redirected.Load())
	}
}

func TestOpenAICompatibleHandlesConnectionReset(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("test server does not support hijacking")
		}
		connection, _, err := hijacker.Hijack()
		if err != nil {
			t.Fatalf("hijack: %v", err)
		}
		_ = connection.Close()
	}))
	defer server.Close()
	provider := newTestProvider(t, server.URL+"/v1")
	_, err := provider.Generate(context.Background(), []*schema.Message{schema.UserMessage("hello")})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Generate() error = %v", err)
	}
}

func TestOpenAICompatibleValidatesConfig(t *testing.T) {
	tests := []Config{
		{},
		{Provider: "unsupported", BaseURL: "https://example.test", APIKey: "key", Model: "m", MaxTokens: 1, Timeout: time.Second},
		{Provider: "openai_compatible", BaseURL: "not-a-url", APIKey: "key", Model: "m", MaxTokens: 1, Timeout: time.Second},
		{Provider: "openai_compatible", BaseURL: "https://user:secret@example.test", APIKey: "key", Model: "m", MaxTokens: 1, Timeout: time.Second},
		{Provider: "openai_compatible", BaseURL: "https://example.test", Model: "m", MaxTokens: 1, Timeout: time.Second},
		{Provider: "openai_compatible", BaseURL: "https://example.test", APIKey: "key", MaxTokens: 1, Timeout: time.Second},
		{Provider: "openai_compatible", BaseURL: "https://example.test", APIKey: "key", Model: "m", Timeout: time.Second},
	}
	for i, cfg := range tests {
		if _, err := NewOpenAICompatible(context.Background(), cfg); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("case %d error = %v", i, err)
		}
	}
}

func TestMockSupportsCancellationAndTools(t *testing.T) {
	mock := &Mock{Response: schema.AssistantMessage("ok", nil), Delay: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := mock.Generate(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("Generate() error = %v", err)
	}
	bound, err := mock.WithTools([]*schema.ToolInfo{{Name: "lookup"}})
	if err != nil {
		t.Fatalf("WithTools() error = %v", err)
	}
	if got := bound.(*Mock).Tools; len(got) != 1 || got[0].Name != "lookup" {
		t.Fatalf("tools = %#v", got)
	}
}

func TestMockReturnsDeterministicResponseAndError(t *testing.T) {
	response := &schema.Message{
		Role:    schema.Assistant,
		Content: "ok",
		ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{
			PromptTokens: 2, CompletionTokens: 1, TotalTokens: 3,
		}},
	}
	mock := &Mock{Response: response}
	got, err := mock.Generate(context.Background(), []*schema.Message{
		schema.SystemMessage("rules"), schema.UserMessage("hello"),
	})
	if err != nil || got != response || mock.Calls != 1 {
		t.Fatalf("response=%#v calls=%d error=%v", got, mock.Calls, err)
	}
	wantErr := errors.New("provider failed")
	mock.Err = wantErr
	if _, err := mock.Generate(context.Background(), nil); !errors.Is(err, wantErr) {
		t.Fatalf("Generate() error = %v", err)
	}
}

func TestRealAgentLLMProvider(t *testing.T) {
	if os.Getenv("WATCHOPS_LLM_REAL_SMOKE") != "1" {
		t.Skip("real Agent LLM smoke test requires explicit opt-in and a selected model")
	}
	t.Skip("no Agent chat model is approved for Phase 11B.3")
}

func newTestProvider(t *testing.T, baseURL string) *Provider {
	t.Helper()
	provider, err := NewOpenAICompatible(context.Background(), testConfig(baseURL))
	if err != nil {
		t.Fatalf("NewOpenAICompatible() error = %v", err)
	}
	return provider
}

func testConfig(baseURL string) Config {
	return Config{
		Provider:        "openai_compatible",
		BaseURL:         baseURL,
		APIKey:          "test-secret",
		Model:           "test-chat",
		Temperature:     0.2,
		MaxTokens:       321,
		Timeout:         time.Second,
		DisableThinking: true,
	}
}

func responseServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
}
