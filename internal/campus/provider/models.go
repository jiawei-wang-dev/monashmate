package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

var (
	ErrUnavailable   = errors.New("campus real model provider unavailable")
	ErrInvalidOutput = errors.New("campus model returned invalid structured output")
)

func NewOpenAICompatible(ctx context.Context, cfg config.LLMConfig, apiKey string) (model.ToolCallingChatModel, error) {
	if !cfg.Enabled || !strings.EqualFold(strings.TrimSpace(cfg.Provider), "openai_compatible") ||
		strings.TrimSpace(cfg.BaseURL) == "" || strings.TrimSpace(cfg.Model) == "" ||
		strings.TrimSpace(apiKey) == "" || cfg.RequestTimeout.Value() <= 0 {
		return nil, ErrUnavailable
	}
	temperature := float32(cfg.Temperature)
	chatModel, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{APIKey: apiKey, BaseURL: cfg.BaseURL,
		Model: cfg.Model, Temperature: &temperature, Timeout: cfg.RequestTimeout.Value()})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return chatModel, nil
}

// GlobalModels is a strict structured adapter for the Phase 9 graph. Prompts
// contain only the query and controlled business context; no secrets, hidden
// reasoning, authentication headers, or unrelated profile data are included.
type GlobalModels struct{ model model.ToolCallingChatModel }

func NewGlobalModels(chatModel model.ToolCallingChatModel) (*GlobalModels, error) {
	if chatModel == nil {
		return nil, ErrUnavailable
	}
	return &GlobalModels{model: chatModel}, nil
}

func (m *GlobalModels) Recognize(ctx context.Context, input graph.IntentModelInput) (graph.IntentProposal, error) {
	var output graph.IntentProposal
	err := m.generateJSON(ctx, "Return only JSON for campus intent. Allowed type: knowledge_query, multi_department_query, clarification_response, fallback. Do not include reasoning.", input, &output)
	if err != nil {
		return graph.IntentProposal{}, err
	}
	switch output.Type {
	case graph.IntentKnowledgeQuery, graph.IntentMultiDepartmentQuery, graph.IntentClarificationResponse, graph.IntentFallback:
	default:
		return graph.IntentProposal{}, ErrInvalidOutput
	}
	if output.Confidence < 0 || output.Confidence > 1 {
		return graph.IntentProposal{}, ErrInvalidOutput
	}
	return output, nil
}

func (m *GlobalModels) Plan(ctx context.Context, input graph.RouteModelInput) (graph.RouteProposal, error) {
	var output graph.RouteProposal
	err := m.generateJSON(ctx, "Return only JSON with departments, requirements, confidence, reasons. Use only supplied department IDs. Never change principal or permissions. Do not include reasoning.", input, &output)
	if err != nil {
		return graph.RouteProposal{}, err
	}
	allowed := map[fact.DepartmentID]struct{}{}
	for _, item := range input.Departments {
		allowed[item.ID] = struct{}{}
	}
	for _, id := range output.Departments {
		if _, ok := allowed[id]; !ok {
			return graph.RouteProposal{}, ErrInvalidOutput
		}
	}
	for _, requirement := range output.Requirements {
		if strings.TrimSpace(requirement.Key) == "" {
			return graph.RouteProposal{}, ErrInvalidOutput
		}
		if requirement.DepartmentID != "" {
			if _, ok := allowed[requirement.DepartmentID]; !ok {
				return graph.RouteProposal{}, ErrInvalidOutput
			}
		}
	}
	if output.Confidence < 0 || output.Confidence > 1 {
		return graph.RouteProposal{}, ErrInvalidOutput
	}
	return output, nil
}

func (m *GlobalModels) Generate(ctx context.Context, input graph.SynthesisInput) (graph.AnswerDraft, error) {
	var output graph.AnswerDraft
	err := m.generateJSON(ctx, "Return only JSON with answer_text, claims, used_evidence_ids, missing_requirements, confidence, warnings. Every factual claim must cite only an allowed stable Evidence ID. Do not include reasoning.", input, &output)
	if err != nil {
		return graph.AnswerDraft{}, err
	}
	allowed := map[evidence.EvidenceID]struct{}{}
	for _, id := range input.AllowedEvidenceIDs {
		allowed[id] = struct{}{}
	}
	for _, id := range output.UsedEvidenceIDs {
		if _, ok := allowed[id]; !ok {
			return graph.AnswerDraft{}, ErrInvalidOutput
		}
	}
	for _, claim := range output.Claims {
		if strings.TrimSpace(claim.Text) == "" {
			return graph.AnswerDraft{}, ErrInvalidOutput
		}
		for _, id := range claim.EvidenceIDs {
			if _, ok := allowed[id]; !ok {
				return graph.AnswerDraft{}, ErrInvalidOutput
			}
		}
	}
	if output.Confidence < 0 || output.Confidence > 1 {
		return graph.AnswerDraft{}, ErrInvalidOutput
	}
	return output, nil
}

func (m *GlobalModels) Judge(ctx context.Context, claim graph.Claim, governed []evidence.GovernedEvidence) (graph.SemanticSupport, error) {
	var output struct {
		Support graph.SemanticSupport `json:"support"`
	}
	err := m.generateJSON(ctx, "Return only JSON {\"support\":\"supported|unsupported|uncertain\"}. Judge only against supplied evidence. Do not include reasoning.", struct {
		Claim    graph.Claim                 `json:"claim"`
		Evidence []evidence.GovernedEvidence `json:"evidence"`
	}{claim, governed}, &output)
	if err != nil {
		return graph.SemanticUncertain, err
	}
	if output.Support != graph.SemanticSupported && output.Support != graph.SemanticUnsupported && output.Support != graph.SemanticUncertain {
		return graph.SemanticUncertain, ErrInvalidOutput
	}
	return output.Support, nil
}

func (m *GlobalModels) generateJSON(ctx context.Context, instruction string, input, output any) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return err
	}
	response, err := m.model.Generate(ctx, []*schema.Message{{Role: schema.System, Content: instruction}, {Role: schema.User, Content: string(payload)}})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	content := strings.TrimSpace(response.Content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(output); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidOutput, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return ErrInvalidOutput
	}
	return nil
}

var _ graph.IntentModel = (*GlobalModels)(nil)
var _ graph.RouteModel = (*GlobalModels)(nil)
var _ graph.SynthesisModel = (*GlobalModels)(nil)
var _ graph.SemanticFactJudge = (*GlobalModels)(nil)
