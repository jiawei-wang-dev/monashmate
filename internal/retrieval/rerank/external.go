package rerank

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	"go.opentelemetry.io/otel/attribute"
)

const (
	externalProvider        = "external"
	maxExternalResponseSize = 4 << 20
	maxExternalErrorSize    = 16 << 10
)

type ExternalConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	Timeout time.Duration
}

type ExternalReranker struct {
	endpoint string
	apiKey   string
	model    string
	client   *http.Client
	statsMu  sync.Mutex
	stats    ExternalStats
}

type ExternalStats struct {
	Calls        int
	Successes    int
	Failures     int
	TotalLatency time.Duration
	LastLatency  time.Duration
	InputTokens  int
	OutputTokens int
	LastTraceID  string
}

type ProviderError struct {
	StatusCode int
	Code       string
	Message    string
	TraceID    string
}

func (e *ProviderError) Error() string {
	if e == nil {
		return "rerank provider error"
	}
	parts := []string{fmt.Sprintf("provider returned HTTP %d", e.StatusCode)}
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

func (e *ProviderError) Unwrap() error { return ErrUnavailable }

func NewExternal(config ExternalConfig) (*ExternalReranker, error) {
	parsed, err := url.Parse(strings.TrimSpace(config.BaseURL))
	if err != nil {
		return nil, fmt.Errorf("%w: parse external rerank URL", ErrInvalidArgument)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" ||
		parsed.User != nil {
		return nil, fmt.Errorf("%w: rerank base URL must be HTTP(S) without credentials", ErrInvalidArgument)
	}
	if strings.TrimSpace(config.APIKey) == "" ||
		strings.TrimSpace(config.Model) == "" ||
		config.Timeout <= 0 {
		return nil, fmt.Errorf("%w: rerank API key, model, and timeout are required", ErrInvalidArgument)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/rerank"
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return &ExternalReranker{
		endpoint: parsed.String(),
		apiKey:   strings.TrimSpace(config.APIKey),
		model:    strings.TrimSpace(config.Model),
		client:   &http.Client{Timeout: config.Timeout},
	}, nil
}

func (r *ExternalReranker) Rerank(
	ctx context.Context,
	query string,
	candidates []Candidate,
	topK int,
) ([]Result, error) {
	started := time.Now()
	attempted := false
	succeeded := false
	traceID := ""
	inputTokens := 0
	outputTokens := 0
	defer func() {
		if attempted {
			r.recordCall(time.Since(started), succeeded, inputTokens, outputTokens, traceID)
		}
	}()
	ctx, span := observability.StartSpan(
		ctx,
		"retrieval.rerank.external",
		attribute.Int("candidate_count", len(candidates)),
		attribute.Int("top_k", topK),
		attribute.String("provider", externalProvider),
	)
	defer span.End()

	query = strings.TrimSpace(query)
	if query == "" {
		observability.MarkError(span, "external rerank validation failed")
		return nil, fmt.Errorf("%w: query is required", ErrInvalidArgument)
	}
	limit, err := boundedTopK(topK, len(candidates))
	if err != nil {
		observability.MarkError(span, "external rerank validation failed")
		return nil, err
	}
	if len(candidates) == 0 {
		return []Result{}, nil
	}
	documents := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		documents = append(documents, strings.TrimSpace(candidate.Title+"\n"+candidate.Content))
	}
	body, err := json.Marshal(map[string]any{
		"model":            r.model,
		"query":            query,
		"documents":        documents,
		"top_n":            limit,
		"return_documents": false,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: encode request", ErrUnavailable)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: build request", ErrUnavailable)
	}
	request.Header.Set("Authorization", "Bearer "+r.apiKey)
	request.Header.Set("Content-Type", "application/json")
	attempted = true
	response, err := r.client.Do(request)
	if err != nil {
		observability.MarkError(span, "external rerank request failed")
		return nil, fmt.Errorf("%w: request failed: %w", ErrUnavailable, err)
	}
	defer response.Body.Close()
	traceID = sanitizeProviderField(response.Header.Get("x-siliconcloud-trace-id"), r.apiKey)
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		providerErr := decodeProviderError(response.StatusCode, traceID, response.Body, r.apiKey)
		observability.MarkError(span, "external rerank provider rejected request")
		return nil, providerErr
	}
	var payload struct {
		Results []struct {
			Index          int     `json:"index"`
			RelevanceScore float64 `json:"relevance_score"`
		} `json:"results"`
		Meta struct {
			Tokens struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"tokens"`
		} `json:"meta"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxExternalResponseSize)).Decode(&payload); err != nil {
		observability.MarkError(span, "external rerank response decode failed")
		return nil, fmt.Errorf("%w: decode response", ErrInvalidResponse)
	}
	inputTokens = payload.Meta.Tokens.InputTokens
	outputTokens = payload.Meta.Tokens.OutputTokens
	if len(payload.Results) != limit {
		return nil, fmt.Errorf("%w: provider returned %d results, want %d", ErrInvalidResponse, len(payload.Results), limit)
	}
	seen := make(map[int]struct{}, len(payload.Results))
	results := make([]Result, 0, len(payload.Results))
	for _, item := range payload.Results {
		if item.Index < 0 || item.Index >= len(candidates) ||
			math.IsNaN(item.RelevanceScore) ||
			math.IsInf(item.RelevanceScore, 0) {
			return nil, fmt.Errorf("%w: provider returned invalid index or score", ErrInvalidResponse)
		}
		if _, exists := seen[item.Index]; exists {
			return nil, fmt.Errorf("%w: provider returned duplicate index", ErrInvalidResponse)
		}
		seen[item.Index] = struct{}{}
		results = append(results, Result{
			Candidate: candidates[item.Index],
			Score:     item.RelevanceScore,
			Reason:    "external_relevance_score",
			Provider:  externalProvider,
		})
	}
	sort.SliceStable(results, func(left, right int) bool {
		return results[left].Score > results[right].Score
	})
	succeeded = true
	return results, nil
}

func (r *ExternalReranker) Snapshot() ExternalStats {
	r.statsMu.Lock()
	defer r.statsMu.Unlock()
	return r.stats
}

func (r *ExternalReranker) recordCall(latency time.Duration, succeeded bool, inputTokens, outputTokens int, traceID string) {
	r.statsMu.Lock()
	defer r.statsMu.Unlock()
	r.stats.Calls++
	r.stats.TotalLatency += latency
	r.stats.LastLatency = latency
	r.stats.InputTokens += inputTokens
	r.stats.OutputTokens += outputTokens
	r.stats.LastTraceID = traceID
	if succeeded {
		r.stats.Successes++
	} else {
		r.stats.Failures++
	}
}

func decodeProviderError(statusCode int, traceID string, body io.Reader, apiKey string) error {
	traceID = sanitizeProviderField(traceID, apiKey)
	limited, err := io.ReadAll(io.LimitReader(body, maxExternalErrorSize))
	if err != nil {
		return &ProviderError{StatusCode: statusCode, TraceID: traceID}
	}
	var payload struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(limited, &payload) == nil {
		code := ""
		switch value := payload.Code.(type) {
		case string:
			code = strings.TrimSpace(value)
		case float64:
			code = strconv.FormatFloat(value, 'f', -1, 64)
		}
		return &ProviderError{StatusCode: statusCode, Code: sanitizeProviderField(code, apiKey),
			Message: sanitizeProviderField(payload.Message, apiKey), TraceID: traceID}
	}
	var message string
	if json.Unmarshal(limited, &message) == nil {
		return &ProviderError{StatusCode: statusCode, Message: sanitizeProviderField(message, apiKey), TraceID: traceID}
	}
	return &ProviderError{StatusCode: statusCode, TraceID: traceID}
}

func sanitizeProviderField(value, apiKey string) string {
	if apiKey != "" {
		value = strings.ReplaceAll(value, apiKey, "[REDACTED]")
	}
	value = strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}
		return character
	}, value)
	value = strings.Join(strings.Fields(value), " ")
	characters := []rune(value)
	if len(characters) > 512 {
		value = string(characters[:512])
	}
	return value
}

var _ Reranker = (*ExternalReranker)(nil)
