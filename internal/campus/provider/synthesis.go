package provider

import (
	"context"
	"sort"
	"strings"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	graph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

// The wire format omits repeated answer text, claim IDs/types and citation
// unions. Those fields are losslessly derived for the unchanged graph verifier.
type synthesisResponse struct {
	Answers []struct {
		RequirementKey string                `json:"requirement_key"`
		Text           string                `json:"text"`
		EvidenceIDs    []evidence.EvidenceID `json:"evidence_ids"`
	} `json:"answers"`
	MissingRequirements []string `json:"missing_requirements"`
	Confidence          float64  `json:"confidence"`
}

func (m *GlobalModels) generateSynthesis(ctx context.Context, input graph.SynthesisInput) (graph.AnswerDraft, error) {
	var response synthesisResponse
	if err := m.generateJSON(ctx, "synthesis", synthesisSystemInstruction, input, &response); err != nil {
		return graph.AnswerDraft{}, err
	}
	if response.Confidence < 0 || response.Confidence > 1 {
		return graph.AnswerDraft{}, ErrInvalidOutput
	}
	keys, allowed := map[string]bool{}, map[evidence.EvidenceID]bool{}
	for _, requirement := range input.Requirements {
		keys[requirement.Key] = true
	}
	for _, id := range input.AllowedEvidenceIDs {
		allowed[id] = true
	}
	output := graph.AnswerDraft{Confidence: response.Confidence}
	seen, used := map[string]bool{}, map[evidence.EvidenceID]bool{}
	for _, answer := range response.Answers {
		key := answer.RequirementKey
		if !keys[key] || seen[key] || strings.TrimSpace(answer.Text) == "" || len(answer.EvidenceIDs) == 0 {
			return graph.AnswerDraft{}, ErrInvalidOutput
		}
		seen[key] = true
		refs := map[evidence.EvidenceID]bool{}
		for _, id := range answer.EvidenceIDs {
			if !allowed[id] || refs[id] {
				return graph.AnswerDraft{}, ErrInvalidOutput
			}
			refs[id], used[id] = true, true
		}
		output.Claims = append(output.Claims, graph.Claim{ClaimID: "claim-" + key,
			Type: graph.ClaimFactual, Text: strings.TrimSpace(answer.Text),
			EvidenceIDs: answer.EvidenceIDs, RequirementKeys: []string{key}})
	}
	for _, key := range response.MissingRequirements {
		if !keys[key] || seen[key] {
			return graph.AnswerDraft{}, ErrInvalidOutput
		}
		seen[key] = true
		output.MissingRequirements = append(output.MissingRequirements, key)
	}
	for _, requirement := range input.Requirements {
		if requirement.Required && !seen[requirement.Key] {
			return graph.AnswerDraft{}, ErrInvalidOutput
		}
	}
	for id := range used {
		output.UsedEvidenceIDs = append(output.UsedEvidenceIDs, id)
	}
	sort.Slice(output.UsedEvidenceIDs, func(i, j int) bool { return output.UsedEvidenceIDs[i] < output.UsedEvidenceIDs[j] })
	return output, nil
}
