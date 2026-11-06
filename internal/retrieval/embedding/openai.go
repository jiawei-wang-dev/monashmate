package embedding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	maxEmbeddingResponseBytes = 8 << 20
	maxEmbeddingErrorBytes    = 16 << 10
)

type OpenAICompatibleConfig struct {
	BaseURL   string
	APIKey    string
	Model     string
	Dimension int
	Timeout   time.Duration
}

type OpenAICompatible struct {
	endpoint          string
	apiKey            string
	model             string
	dimension         int
	includeDimensions bool
	httpClient        *http.Client
}

// ProviderHTTPError contains the safe, structured parts of a non-successful
// embedding response. It deliberately excludes request headers and bodies.
type ProviderHTTPError struct {
	StatusCode int
	Code       string
	Message    string
	TraceID    string
}

func (e *ProviderHTTPError) Error() string {
	parts := []string{fmt.Sprintf("embedding provider returned HTTP %d", e.StatusCode)}
	if e.Code != "" {
		parts = append(parts, "code="+e.Code)
	}
	if e.Message != "" {
		parts = append(parts, "message="+e.Message)
	}
	if e.TraceID != "" {
		parts = append(parts, "trace_id="+e.TraceID)
	}
	return strings.Join(parts, " ")
}

func NewOpenAICompatible(config OpenAICompatibleConfig) (*OpenAICompatible, error) {
	parsed, err := url.Parse(strings.TrimSpace(config.BaseURL))
	if err != nil {
		return nil, fmt.Errorf("parse embedding base URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" ||
		parsed.User != nil {
		return nil, errors.New("embedding base URL must be an HTTP(S) URL without credentials")
	}
	if strings.TrimSpace(config.APIKey) == "" ||
		strings.TrimSpace(config.Model) == "" ||
		config.Dimension <= 0 ||
		config.Timeout <= 0 {
		return nil, errors.New("embedding API key, model, dimension, and timeout are required")
	}
	model := strings.TrimSpace(config.Model)
	includeDimensions := shouldIncludeDimensions(parsed, model)
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/embeddings"
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return &OpenAICompatible{
		endpoint:          parsed.String(),
		apiKey:            config.APIKey,
		model:             model,
		dimension:         config.Dimension,
		includeDimensions: includeDimensions,
		httpClient:        &http.Client{Timeout: config.Timeout},
	}, nil
}

func shouldIncludeDimensions(endpoint *url.URL, model string) bool {
	if !strings.EqualFold(endpoint.Hostname(), "api.siliconflow.cn") {
		return true
	}
	return strings.HasPrefix(model, "Qwen/Qwen3-Embedding-")
}

func (p *OpenAICompatible) Dimension() int {
	return p.dimension
}

func (p *OpenAICompatible) Embed(
	ctx context.Context,
	inputs []string,
) ([][]float32, error) {
	if len(inputs) == 0 {
		return [][]float32{}, nil
	}
	type embeddingRequest struct {
		Model      string   `json:"model"`
		Input      []string `json:"input"`
		Dimensions *int     `json:"dimensions,omitempty"`
	}
	requestPayload := embeddingRequest{Model: p.model, Input: inputs}
	if p.includeDimensions {
		requestPayload.Dimensions = &p.dimension
	}
	body, err := json.Marshal(requestPayload)
	if err != nil {
		return nil, fmt.Errorf("encode embedding request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build embedding request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+p.apiKey)
	request.Header.Set("Content-Type", "application/json")

	response, err := p.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("embedding request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, decodeProviderHTTPError(response, p.apiKey)
	}
	var payload struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxEmbeddingResponseBytes)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode embedding response: %w", err)
	}
	if len(payload.Data) != len(inputs) {
		return nil, errors.New("embedding provider returned an unexpected vector count")
	}
	sort.Slice(payload.Data, func(left int, right int) bool {
		return payload.Data[left].Index < payload.Data[right].Index
	})
	results := make([][]float32, len(payload.Data))
	for index, item := range payload.Data {
		if item.Index != index || validateEmbeddingVector(item.Embedding, p.dimension) != nil {
			return nil, errors.New("embedding provider returned an invalid vector")
		}
		results[index] = item.Embedding
	}
	return results, nil
}

func validateEmbeddingVector(vector []float32, expectedDimension int) error {
	if len(vector) != expectedDimension {
		return errors.New("embedding vector has an unexpected dimension")
	}
	for _, value := range vector {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return errors.New("embedding vector contains a non-finite value")
		}
	}
	return nil
}

func decodeProviderHTTPError(response *http.Response, apiKey string) error {
	body, readErr := io.ReadAll(io.LimitReader(response.Body, maxEmbeddingErrorBytes+1))
	if readErr != nil {
		return &ProviderHTTPError{StatusCode: response.StatusCode, TraceID: safeTraceID(response.Header, apiKey)}
	}
	if len(body) > maxEmbeddingErrorBytes {
		body = body[:maxEmbeddingErrorBytes]
	}
	var payload struct {
		Code      json.RawMessage `json:"code"`
		Message   string          `json:"message"`
		TraceID   string          `json:"trace_id"`
		RequestID string          `json:"request_id"`
		Error     struct {
			Code      json.RawMessage `json:"code"`
			Message   string          `json:"message"`
			TraceID   string          `json:"trace_id"`
			RequestID string          `json:"request_id"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &payload)
	code := rawErrorCode(payload.Error.Code)
	if code == "" {
		code = rawErrorCode(payload.Code)
	}
	message := payload.Error.Message
	if message == "" {
		message = payload.Message
	}
	traceID := safeTraceID(response.Header, apiKey)
	if traceID == "" {
		traceID = firstNonEmpty(payload.Error.TraceID, payload.Error.RequestID, payload.TraceID, payload.RequestID)
	}
	return &ProviderHTTPError{StatusCode: response.StatusCode,
		Code: safeProviderField(code, apiKey), Message: safeProviderField(message, apiKey),
		TraceID: safeProviderField(traceID, apiKey)}
}

func rawErrorCode(value json.RawMessage) string {
	if len(value) == 0 || string(value) == "null" {
		return ""
	}
	var text string
	if json.Unmarshal(value, &text) == nil {
		return text
	}
	var number json.Number
	if json.Unmarshal(value, &number) == nil {
		return number.String()
	}
	return ""
}

func safeTraceID(header http.Header, apiKey string) string {
	for _, name := range []string{
		"X-Siliconcloud-Trace-Id", "X-Siliconflow-Request-Id",
		"X-Trace-Id", "X-Request-Id", "Trace-Id", "Request-Id", "Traceparent", "Cf-Ray",
	} {
		if value := header.Get(name); value != "" {
			return safeProviderField(value, apiKey)
		}
	}
	return ""
}

func safeProviderField(value, apiKey string) string {
	value = strings.TrimSpace(strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}
		return character
	}, value))
	if apiKey != "" {
		value = strings.ReplaceAll(value, apiKey, "[REDACTED]")
	}
	characters := []rune(value)
	if len(characters) > 512 {
		value = string(characters[:512])
	}
	return value
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
