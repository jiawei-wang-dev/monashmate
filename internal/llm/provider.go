package llm

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	openai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	runtimemetrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
)

type Config struct {
	Provider    string
	BaseURL     string
	APIKey      string
	Model       string
	Temperature float64
	MaxTokens   int
	Timeout     time.Duration
	// DisableThinking sends SiliconFlow's documented enable_thinking=false
	// request field. Leave false for OpenAI-compatible providers that do not
	// implement that extension.
	DisableThinking bool
}

type Snapshot struct {
	Calls            int64
	Succeeded        int64
	Failed           int64
	PromptTokens     int64
	CompletionTokens int64
	TotalTokens      int64
	TotalLatency     time.Duration
}

type sharedStats struct {
	mu       sync.Mutex
	snapshot Snapshot
}

// Provider 在 Eino ToolCallingChatModel 边界集中处理校验、安全错误和用量统计。
type Provider struct {
	delegate model.ToolCallingChatModel
	provider string
	model    string
	apiKey   string
	stats    *sharedStats
}

var _ model.ToolCallingChatModel = (*Provider)(nil)

func NewOpenAICompatible(ctx context.Context, cfg Config) (*Provider, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	temperature := float32(cfg.Temperature)
	maxTokens := cfg.MaxTokens
	extraFields := map[string]any(nil)
	if cfg.DisableThinking {
		extraFields = map[string]any{"enable_thinking": false}
	}
	delegate, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
		APIKey:      cfg.APIKey,
		BaseURL:     strings.TrimRight(cfg.BaseURL, "/"),
		Model:       cfg.Model,
		Temperature: &temperature,
		MaxTokens:   &maxTokens,
		ExtraFields: extraFields,
		HTTPClient: &http.Client{
			Timeout:       cfg.Timeout,
			CheckRedirect: sameOriginRedirects,
		},
	})
	if err != nil {
		return nil, classifyError(err, cfg.APIKey)
	}
	return &Provider{
		delegate: delegate,
		provider: strings.ToLower(strings.TrimSpace(cfg.Provider)),
		model:    strings.TrimSpace(cfg.Model),
		apiKey:   cfg.APIKey,
		stats:    &sharedStats{},
	}, nil
}

func validateConfig(cfg Config) error {
	if !strings.EqualFold(strings.TrimSpace(cfg.Provider), "openai_compatible") {
		return invalidConfig("provider must be openai_compatible")
	}
	parsed, err := url.Parse(strings.TrimSpace(cfg.BaseURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return invalidConfig("base URL must be an absolute HTTP(S) URL without credentials")
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return invalidConfig("API key is required")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return invalidConfig("model is required")
	}
	if cfg.Temperature < 0 || cfg.Temperature > 2 {
		return invalidConfig("temperature must be between 0 and 2")
	}
	if cfg.MaxTokens <= 0 {
		return invalidConfig("max tokens must be greater than zero")
	}
	if cfg.Timeout <= 0 {
		return invalidConfig("timeout must be greater than zero")
	}
	return nil
}

func invalidConfig(message string) error {
	return &ProviderError{Category: ErrInvalidConfig, Message: message}
}

func sameOriginRedirects(req *http.Request, via []*http.Request) error {
	if len(via) == 0 {
		return nil
	}
	origin := via[0].URL
	if !strings.EqualFold(origin.Scheme, req.URL.Scheme) || !strings.EqualFold(origin.Host, req.URL.Host) {
		return errors.New("llm provider cross-origin redirect rejected")
	}
	if len(via) >= 10 {
		return errors.New("llm provider redirect limit exceeded")
	}
	return nil
}

func (p *Provider) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	started := time.Now()
	response, err := p.delegate.Generate(ctx, input, opts...)
	latency := time.Since(started)
	if err != nil {
		p.record(nil, latency, false)
		runtimemetrics.ObserveLLM(p.provider, p.model, metricStatus(err), latency, 0, 0)
		return nil, classifyError(err, p.apiKey)
	}
	if response == nil || responseEmpty(response) {
		p.record(nil, latency, false)
		runtimemetrics.ObserveLLM(p.provider, p.model, "invalid_response", latency, 0, 0)
		return nil, &ProviderError{Category: ErrInvalidResponse, Message: "assistant response has no content or tool calls"}
	}
	if response.Extra == nil {
		response.Extra = make(map[string]any, 2)
	}
	response.Extra["llm-provider"] = p.provider
	response.Extra["llm-model"] = p.model
	p.record(response, latency, true)
	promptTokens, completionTokens := responseTokens(response)
	runtimemetrics.ObserveLLM(p.provider, p.model, "success", latency, promptTokens, completionTokens)
	return response, nil
}

func responseTokens(response *schema.Message) (int, int) {
	if response == nil || response.ResponseMeta == nil || response.ResponseMeta.Usage == nil {
		return 0, 0
	}
	return response.ResponseMeta.Usage.PromptTokens, response.ResponseMeta.Usage.CompletionTokens
}

func metricStatus(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "error"
	}
}

func responseEmpty(response *schema.Message) bool {
	return strings.TrimSpace(response.Content) == "" &&
		len(response.ToolCalls) == 0 &&
		len(response.AssistantGenMultiContent) == 0
}

func (p *Provider) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	started := time.Now()
	stream, err := p.delegate.Stream(ctx, input, opts...)
	if err != nil {
		latency := time.Since(started)
		p.record(nil, latency, false)
		runtimemetrics.ObserveLLM(p.provider, p.model, metricStatus(err), latency, 0, 0)
		return nil, classifyError(err, p.apiKey)
	}
	// 流式用量只有在读完后才完整；调用方拥有 reader 生命周期，这里不提前消费或复制流。
	latency := time.Since(started)
	p.record(nil, latency, true)
	runtimemetrics.ObserveLLM(p.provider, p.model, "success", latency, 0, 0)
	return stream, nil
}

func (p *Provider) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	bound, err := p.delegate.WithTools(tools)
	if err != nil {
		return nil, classifyError(err, p.apiKey)
	}
	return &Provider{
		delegate: bound,
		provider: p.provider,
		model:    p.model,
		apiKey:   p.apiKey,
		stats:    p.stats,
	}, nil
}

func (p *Provider) Snapshot() Snapshot {
	p.stats.mu.Lock()
	defer p.stats.mu.Unlock()
	return p.stats.snapshot
}

func (p *Provider) record(response *schema.Message, latency time.Duration, succeeded bool) {
	p.stats.mu.Lock()
	defer p.stats.mu.Unlock()
	p.stats.snapshot.Calls++
	p.stats.snapshot.TotalLatency += latency
	if !succeeded {
		p.stats.snapshot.Failed++
		return
	}
	p.stats.snapshot.Succeeded++
	if response == nil || response.ResponseMeta == nil || response.ResponseMeta.Usage == nil {
		return
	}
	usage := response.ResponseMeta.Usage
	p.stats.snapshot.PromptTokens += int64(usage.PromptTokens)
	p.stats.snapshot.CompletionTokens += int64(usage.CompletionTokens)
	p.stats.snapshot.TotalTokens += int64(usage.TotalTokens)
}
