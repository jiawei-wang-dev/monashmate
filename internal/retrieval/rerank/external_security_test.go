package rerank

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestExternalRerankerRedactsCredentialFromProviderErrors(t *testing.T) {
	const credential = "test-secret-api-key-123456"
	tests := []struct {
		name    string
		body    string
		traceID string
	}{
		{name: "message equals credential", body: `{"code":"invalid","message":"test-secret-api-key-123456"}`},
		{name: "message contains credential", body: `{"code":"invalid","message":"token test-secret-api-key-123456 rejected"}`},
		{name: "message repeats credential", body: `{"code":"invalid","message":"test-secret-api-key-123456 then test-secret-api-key-123456"}`},
		{name: "code contains credential", body: `{"code":"invalid-test-secret-api-key-123456","message":"invalid parameter"}`},
		{name: "trace equals credential", body: `{"code":"invalid","message":"invalid parameter"}`, traceID: credential},
		{name: "trace contains credential", body: `{"code":"invalid","message":"invalid parameter"}`, traceID: "trace-" + credential + "-suffix"},
		{name: "safe diagnostics remain", body: `{"code":"invalid_argument","message":"invalid parameter"}`, traceID: "trace-safe"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				if request.Header.Get("Authorization") != "Bearer "+credential {
					t.Error("provider request did not contain the configured bearer credential")
				}
				if test.traceID != "" {
					response.Header().Set("x-siliconcloud-trace-id", test.traceID)
				}
				response.WriteHeader(http.StatusBadRequest)
				_, _ = response.Write([]byte(test.body))
			}))
			defer server.Close()

			ranker, err := NewExternal(ExternalConfig{
				BaseURL: server.URL,
				APIKey:  credential,
				Model:   "test-reranker",
				Timeout: time.Second,
			})
			if err != nil {
				t.Fatalf("NewExternal() error = %v", err)
			}
			_, err = ranker.Rerank(context.Background(), "query", []Candidate{{ID: "one", Content: "document"}}, 1)
			assertProviderErrorDoesNotContain(t, err, credential)

			stats := ranker.Snapshot()
			if strings.Contains(stats.LastTraceID, credential) {
				t.Fatal("reranker statistics leaked the configured credential")
			}
			if test.name == "safe diagnostics remain" {
				var providerErr *ProviderError
				if !errors.As(err, &providerErr) || providerErr.Code != "invalid_argument" ||
					providerErr.Message != "invalid parameter" || providerErr.TraceID != "trace-safe" {
					t.Fatalf("safe diagnostics were not preserved: %#v", providerErr)
				}
			}
		})
	}
}

func TestDecodeProviderErrorHandlesEmptyCredential(t *testing.T) {
	err := decodeProviderError(
		http.StatusBadRequest,
		"trace-safe",
		strings.NewReader(`{"code":"invalid_argument","message":"invalid parameter"}`),
		"",
	)
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) || providerErr.Code != "invalid_argument" ||
		providerErr.Message != "invalid parameter" || providerErr.TraceID != "trace-safe" {
		t.Fatalf("error = %#v", err)
	}
}

func assertProviderErrorDoesNotContain(t *testing.T, err error, credential string) {
	t.Helper()
	var providerErr *ProviderError
	if !errors.As(err, &providerErr) {
		t.Fatalf("error type = %T, want *ProviderError", err)
	}
	visibleValues := []string{
		err.Error(),
		fmt.Errorf("rerank failed: %w", err).Error(),
		providerErr.Code,
		providerErr.Message,
		providerErr.TraceID,
	}
	for _, value := range visibleValues {
		if strings.Contains(value, credential) {
			t.Fatal("provider error exposed the configured credential")
		}
	}
}
