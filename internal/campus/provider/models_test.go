package provider

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	llmprovider "github.com/jiawei-wang-dev/WatchOps-Lite/internal/llm"
)

type scriptedModel struct {
	response string
	messages []*schema.Message
	calls    int64
}

func (m *scriptedModel) Generate(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	m.messages = append([]*schema.Message(nil), messages...)
	m.calls++
	return &schema.Message{Role: schema.Assistant, Content: m.response}, nil
}

func (m *scriptedModel) Snapshot() llmprovider.Snapshot {
	return llmprovider.Snapshot{Calls: m.calls, Succeeded: m.calls, PromptTokens: m.calls * 3,
		CompletionTokens: m.calls * 2, TotalTokens: m.calls * 5}
}

func TestGlobalModelsRejectOversizedStructuredOutput(t *testing.T) {
	models, err := NewGlobalModels(&scriptedModel{response: strings.Repeat("x", maxStructuredModelResponseBytes+1)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := models.Recognize(context.Background(), graph.IntentModelInput{Query: "policy"}); !errors.Is(err, ErrInvalidOutput) {
		t.Fatalf("error=%v", err)
	}
}
func (m *scriptedModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("unused")
}
func (m *scriptedModel) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return m, nil
}

func TestGlobalModelsRejectHallucinatedEvidenceID(t *testing.T) {
	models, err := NewGlobalModels(&scriptedModel{response: `{"answers":[{"requirement_key":"answer","text":"wrong","evidence_ids":["EV-fake"]}],"confidence":0.9}`})
	if err != nil {
		t.Fatal(err)
	}
	_, err = models.Generate(context.Background(), graph.SynthesisInput{AllowedEvidenceIDs: []evidence.EvidenceID{"EV-real"}, Requirements: []evidence.CoverageRequirement{{Key: "answer", Required: true}}})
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

func TestIntentSystemInstructionDefinesClassificationBoundaries(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{name: "campus policy", want: "campus policies"},
		{name: "graduate training", want: "graduate training"},
		{name: "proposal document requirements", want: "document requirements"},
		{name: "scholarship", want: "scholarships"},
		{name: "administrative process", want: "procedures"},
		{name: "casual chat fallback", want: "casual conversation"},
		{name: "unintelligible fallback", want: "unintelligible input"},
		{name: "department is optional", want: "does not name a department"},
		{name: "single department example", want: "双学位硕士研究生的开题报告字数是多少"},
		{name: "multi department example", want: "教务处和研究生院分别负责什么"},
		{name: "entities do not decide intent", want: "do not by themselves make a request multi-department"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if !strings.Contains(intentSystemInstruction, test.want) {
				t.Fatalf("intent instruction does not define %s boundary", test.name)
			}
		})
	}
	if !strings.Contains(intentSystemInstruction, "never grants permission or authorization") {
		t.Fatal("intent instruction must keep classification separate from authorization")
	}
}

func TestSynthesisSystemInstructionDefinesStrictClaimContract(t *testing.T) {
	for _, expected := range []string{
		`"answers"`,
		`"requirement_key"`,
		`"evidence_ids"`,
		"one answer per covered requirement",
		"exact stable IDs from allowed_evidence_ids",
		"used_evidence_ids as the union",
		"Preserve authoritative policy wording",
		"Do not add fields",
	} {
		if !strings.Contains(synthesisSystemInstruction, expected) {
			t.Fatalf("synthesis instruction missing %q", expected)
		}
	}
}

func TestGlobalModelsRecognizeUsesProductionIntentInstruction(t *testing.T) {
	chatModel := &scriptedModel{response: `{"type":"knowledge_query","confidence":0.9}`}
	models, err := NewGlobalModels(chatModel)
	if err != nil {
		t.Fatal(err)
	}
	query := "双学位硕士研究生的开题报告字数要求是多少？"
	proposal, err := models.Recognize(context.Background(), graph.IntentModelInput{Query: query})
	if err != nil {
		t.Fatal(err)
	}
	if proposal.Type != graph.IntentKnowledgeQuery {
		t.Fatalf("intent=%q", proposal.Type)
	}
	if len(chatModel.messages) != 2 || chatModel.messages[0].Role != schema.System ||
		chatModel.messages[0].Content != intentSystemInstruction || chatModel.messages[1].Role != schema.User ||
		!strings.Contains(chatModel.messages[1].Content, query) {
		t.Fatalf("unexpected recognition messages: %#v", chatModel.messages)
	}
	stats := models.OperationStats()["intent"]
	if stats.Calls != 1 || stats.PromptTokens != 3 || stats.CompletionTokens != 2 || stats.TotalTokens != 5 {
		t.Fatalf("intent operation stats = %#v", stats)
	}
}

func TestGlobalModelsPlanPreservesExplicitRequestedDepartment(t *testing.T) {
	chatModel := &scriptedModel{response: `{"departments":["dept_zfxy"],"requirements":[{"key":"answer_dept_zfxy","required":true,"department_id":"dept_zfxy"}],"confidence":0.9}`}
	models, err := NewGlobalModels(chatModel)
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := models.Plan(context.Background(), graph.RouteModelInput{
		Query: "双学位硕士研究生的开题报告字数要求是多少？",
		Structured: graph.StructuredInput{
			RequestedDepartments: []fact.DepartmentID{fact.DepartmentZFXY},
		},
		Departments: fact.FrozenDepartments(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(proposal.Departments) != 1 || proposal.Departments[0] != fact.DepartmentZFXY {
		t.Fatalf("proposal=%#v", proposal)
	}
	if len(chatModel.messages) != 2 ||
		!strings.Contains(chatModel.messages[0].Content, "requested_departments are explicit routing constraints") ||
		!strings.Contains(chatModel.messages[1].Content, string(fact.DepartmentZFXY)) {
		t.Fatalf("unexpected route messages: %#v", chatModel.messages)
	}
}
