package embedding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
		if body.Model != "BAAI/bge-m3" || body.Dimensions != 3 || len(body.Input) != 2 || body.Input[0] != "中文一" {
			t.Fatalf("request body = %#v", body)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"data":[{"index":1,"embedding":[0,1,0]},{"index":0,"embedding":[1,0,0]}]}`))
	}))
	defer server.Close()

	provider, err := NewOpenAICompatible(OpenAICompatibleConfig{BaseURL: server.URL + "/v1/", APIKey: "test-secret",
		Model: "BAAI/bge-m3", Dimension: 3, Timeout: time.Second})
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
