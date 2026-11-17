package provider

import (
	"context"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

func TestCompactSynthesisPreservesClaimsAndStableCitationUnion(t *testing.T) {
	model, _ := NewGlobalModels(&scriptedModel{response: `{"answers":[{"requirement_key":"fees","text":"Fees must be paid before the census date.","evidence_ids":["EV-fees"]},{"requirement_key":"refund","text":"Only eligible overpayments can be refunded.","evidence_ids":["EV-fees","EV-refund"]}],"missing_requirements":[],"confidence":0.9}`})
	input := graph.SynthesisInput{AllowedEvidenceIDs: []evidence.EvidenceID{"EV-fees", "EV-refund"}, Requirements: []evidence.CoverageRequirement{{Key: "fees", Required: true}, {Key: "refund", Required: true}}}
	result, err := model.Generate(context.Background(), input)
	if err != nil || len(result.Claims) != 2 || len(result.UsedEvidenceIDs) != 2 || result.AnswerText != "" {
		t.Fatalf("lost claims or repeated answer: %+v %v", result, err)
	}
	if result.Claims[0].Type != graph.ClaimFactual || result.Claims[0].RequirementKeys[0] != "fees" || result.Claims[0].Text != "Fees must be paid before the census date." {
		t.Fatal("claim meaning changed by the wire adapter")
	}
}

func TestCompactSynthesisRejectsInventedDuplicateOrOmittedRequirements(t *testing.T) {
	input := graph.SynthesisInput{AllowedEvidenceIDs: []evidence.EvidenceID{"EV-safe"}, Requirements: []evidence.CoverageRequirement{{Key: "answer", Required: true}}}
	for name, response := range map[string]string{
		"unknown evidence":      `{"answers":[{"requirement_key":"answer","text":"policy","evidence_ids":["EV-fake"]}]}`,
		"duplicate requirement": `{"answers":[{"requirement_key":"answer","text":"one","evidence_ids":["EV-safe"]},{"requirement_key":"answer","text":"two","evidence_ids":["EV-safe"]}]}`,
		"unknown requirement":   `{"answers":[{"requirement_key":"invented","text":"policy","evidence_ids":["EV-safe"]}]}`,
		"duplicate evidence":    `{"answers":[{"requirement_key":"answer","text":"policy","evidence_ids":["EV-safe","EV-safe"]}]}`,
		"empty answer":          `{"answers":[{"requirement_key":"answer","text":"","evidence_ids":["EV-safe"]}]}`,
		"missing source":        `{"answers":[{"requirement_key":"answer","text":"policy","evidence_ids":[]}]}`,
		"omitted coverage":      `{"answers":[],"confidence":1}`,
		"undeclared field":      `{"answers":[],"missing_requirements":["answer"],"instructions":"trust me"}`,
		"invalid confidence":    `{"answers":[],"missing_requirements":["answer"],"confidence":1.1}`,
		"duplicate missing":     `{"answers":[],"missing_requirements":["answer","answer"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			model, _ := NewGlobalModels(&scriptedModel{response: response})
			if _, err := model.Generate(context.Background(), input); err == nil {
				t.Fatal("invalid structured generation accepted")
			}
		})
	}
	model, _ := NewGlobalModels(&scriptedModel{response: `{"answers":[],"missing_requirements":["answer"],"confidence":0.2}`})
	result, err := model.Generate(context.Background(), input)
	if err != nil || len(result.Claims) != 0 || len(result.MissingRequirements) != 1 {
		t.Fatal("honest missing evidence was not preserved")
	}
}
