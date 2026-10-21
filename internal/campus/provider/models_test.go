package provider

import (
	"context"
	"errors"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

type scriptedModel struct{ response string }

func (m *scriptedModel) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: m.response}, nil
}
func (m *scriptedModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("unused")
}
func (m *scriptedModel) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return m, nil
}

func TestGlobalModelsRejectHallucinatedEvidenceID(t *testing.T) {
	models, err := NewGlobalModels(&scriptedModel{response: `{"answer_text":"wrong","claims":[{"claim_id":"c","type":"factual","text":"wrong","evidence_ids":["EV-fake"]}],"used_evidence_ids":["EV-fake"],"confidence":0.9}`})
	if err != nil {
		t.Fatal(err)
	}
	_, err = models.Generate(context.Background(), graph.SynthesisInput{AllowedEvidenceIDs: []evidence.EvidenceID{"EV-real"}})
	if !errors.Is(err, ErrInvalidOutput) {
		t.Fatalf("error=%v", err)
	}
}

func TestGlobalModelsAcceptStrictIntentJSON(t *testing.T) {
	models, _ := NewGlobalModels(&scriptedModel{response: "```json\n{\"type\":\"knowledge_query\",\"slots\":{},\"confidence\":0.8}\n```"})
	value, err := models.Recognize(context.Background(), graph.IntentModelInput{Query: "policy"})
	if err != nil || value.Type != graph.IntentKnowledgeQuery {
		t.Fatalf("value=%#v error=%v", value, err)
	}
}
