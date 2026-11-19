package campusgraph

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cloudwego/eino/compose"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"go.opentelemetry.io/otel/attribute"
)

func (r *Runtime) synthesisNode(ctx context.Context, _ nodeSignal) (nodeSignal, error) {
	started := time.Now()
	outcome := "error"
	ctx, span := observability.StartSpan(ctx, "campus.global.synthesis")
	defer func() {
		metrics.ObserveCampusGlobalNode("synthesis", outcome, time.Since(started))
		span.SetAttributes(attribute.String("outcome", outcome))
		span.End()
	}()
	var lookupOnly bool
	if err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		lookupOnly = refundLookupOnly(*state)
		return nil
	}); err != nil || lookupOnly {
		return nodeSignal{}, err
	}
	input, err := synthesisInput(ctx)
	if err != nil {
		return nodeSignal{}, err
	}
	modelCtx, cancelModel := r.nodeContext(ctx, 0.16, 7*time.Second)
	generator, err := r.replaySynthesisModel(ctx)
	if err != nil {
		cancelModel()
		return nodeSignal{}, err
	}
	draft, generateErr := generator.Generate(modelCtx, input)
	timedOut := errors.Is(generateErr, context.DeadlineExceeded) || modelCtx.Err() == context.DeadlineExceeded
	cancelModel()
	if timedOut && ctx.Err() == nil {
		fallback, err := (DeterministicModels{}).Generate(ctx, input)
		if err == nil && len(fallback.Claims) > 0 {
			draft, generateErr = fallback, nil
			draft.Warnings = append(draft.Warnings, "Answer generation timed out; showing policy excerpts.")
		}
	}
	failure := ""
	if generateErr != nil {
		if ctx.Err() != nil {
			return nodeSignal{}, ctx.Err()
		}
		failure = "synthesis_provider_failure"
		draft = AnswerDraft{MissingRequirements: append([]string(nil), input.Context.Coverage.Missing...),
			Warnings: []string{"answer generation was unavailable"}}
	} else {
		outcome = "success"
		draft = normalizeDraft(draft, input.Context.Coverage.Missing)
	}
	return nodeSignal{}, compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		state.AnswerDraft = draft
		state.SynthesisFailure = failure
		state.TraceMetadata.SynthesisCalls++
		state.TraceMetadata.Events = append(state.TraceMetadata.Events,
			TraceEvent{Node: "synthesis", Outcome: outcome, Duration: time.Since(started),
				Attributes: map[string]string{"claim_count": fmt.Sprint(len(draft.Claims))}})
		r.recordBusinessEvent(ctx, state, BusinessTraceEvent{Type: EventSynthesisCompleted, Timestamp: r.now(), Outcome: outcome,
			Payload: synthesisEventPayload(draft, failure != "")})
		return nil
	})
}

func (r *Runtime) replaySynthesisModel(ctx context.Context) (SynthesisModel, error) {
	generator := r.synthesis
	err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		if state.ExecutionMode == ExecutionModeReplay && state.Replay != nil && state.Replay.UseEvidenceExcerpts {
			generator = DeterministicModels{}
		}
		return nil
	})
	return generator, err
}

func synthesisEventPayload(draft AnswerDraft, failed bool) SynthesisEventPayload {
	claims := make([]string, 0, len(draft.Claims))
	for _, claim := range draft.Claims {
		claims = append(claims, claim.ClaimID)
	}
	return SynthesisEventPayload{ClaimIDs: claims, EvidenceIDs: append([]evidence.EvidenceID(nil), draft.UsedEvidenceIDs...),
		Missing: append([]string(nil), draft.MissingRequirements...), Confidence: draft.Confidence, ProviderFailed: failed}
}

func synthesisInput(ctx context.Context) (SynthesisInput, error) {
	var input SynthesisInput
	err := compose.ProcessState[*CampusGraphState](ctx, func(_ context.Context, state *CampusGraphState) error {
		input = SynthesisInput{Question: state.RawQuery, Intent: state.Intent, Context: state.ContextBundle,
			Requirements: append([]evidence.CoverageRequirement(nil), state.CoverageRequirements...)}
		for _, task := range state.DepartmentTasks {
			if task.OperationID() == department.GetMyRefundStatus {
				var questions []string
				for _, policyTask := range state.DepartmentTasks {
					if policyTask.OperationID() != department.GetMyRefundStatus {
						questions = append(questions, policyTask.Query)
					}
				}
				input.Question = strings.Join(questions, "; ")
				input.Context.Query.Content = input.Question
				break
			}
		}
		input.DepartmentSummaries = validatedDepartmentSummaries(state.DepartmentResults, state.AggregatedEvidence.CitationAllowlist)
		for id := range state.AggregatedEvidence.CitationAllowlist {
			input.AllowedEvidenceIDs = append(input.AllowedEvidenceIDs, id)
		}
		sort.Slice(input.AllowedEvidenceIDs, func(i, j int) bool { return input.AllowedEvidenceIDs[i] < input.AllowedEvidenceIDs[j] })
		return nil
	})
	return input, err
}

func normalizeDraft(draft AnswerDraft, missing []string) AnswerDraft {
	draft.AnswerText = strings.TrimSpace(draft.AnswerText)
	draft.Confidence = clampConfidence(draft.Confidence)
	for index := range draft.Claims {
		draft.Claims[index].ClaimID = strings.TrimSpace(draft.Claims[index].ClaimID)
		if draft.Claims[index].ClaimID == "" {
			draft.Claims[index].ClaimID = fmt.Sprintf("claim-%d", index+1)
		}
		draft.Claims[index].Text = strings.TrimSpace(draft.Claims[index].Text)
		draft.Claims[index].RequirementKeys = uniqueStrings(draft.Claims[index].RequirementKeys)
		if draft.Claims[index].Type == "" {
			draft.Claims[index].Type = ClaimFactual
		}
	}
	draft.MissingRequirements = uniqueStrings(append(draft.MissingRequirements, missing...))
	draft.Warnings = uniqueStrings(draft.Warnings)
	return draft
}
