package campusgraph

import (
	"context"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

type semanticJudgeFunc func(context.Context, Claim, []evidence.GovernedEvidence) (SemanticSupport, error)

func (f semanticJudgeFunc) Judge(ctx context.Context, claim Claim, values []evidence.GovernedEvidence) (SemanticSupport, error) {
	return f(ctx, claim, values)
}

func TestVerifyDeterministicValidatorsAndOutcomes(t *testing.T) {
	base := validVerificationSnapshot()
	tests := []struct {
		name   string
		mutate func(*verificationSnapshot)
		want   VerificationOutcome
		code   string
	}{
		{name: "pass", want: VerificationPass},
		{name: "fake citation retries", mutate: func(s *verificationSnapshot) {
			s.draft.UsedEvidenceIDs = []evidence.EvidenceID{"EV-fake"}
			s.draft.Claims[0].EvidenceIDs = []evidence.EvidenceID{"EV-fake"}
		}, want: VerificationRetry, code: issueFakeCitation},
		{name: "factual claim without evidence", mutate: func(s *verificationSnapshot) {
			s.draft.UsedEvidenceIDs = nil
			s.draft.Claims[0].EvidenceIDs = nil
		}, want: VerificationRetry, code: issueMissingCitation},
		{name: "scope denied", mutate: func(s *verificationSnapshot) {
			s.routeDepartments = []fact.DepartmentID{fact.DepartmentCWC}
		}, want: VerificationRetry, code: issueScopeDenied},
		{name: "requirement mismatch", mutate: func(s *verificationSnapshot) {
			s.draft.Claims[0].RequirementKeys = []string{"other"}
		}, want: VerificationRetry, code: issueRequirementMismatch},
		{name: "coverage incomplete is limited", mutate: func(s *verificationSnapshot) {
			s.coverage.Complete = false
			s.coverage.Missing = []string{"refund"}
		}, want: VerificationLimited, code: issueCoverageMissing},
		{name: "high risk incomplete is hitl", mutate: func(s *verificationSnapshot) {
			s.coverage.Complete = false
			s.coverage.Missing = []string{"refund"}
			s.highRisk = true
		}, want: VerificationHITL, code: issueCoverageMissing},
		{name: "max retry is bounded", mutate: func(s *verificationSnapshot) {
			s.retry.SynthesisRetries = 1
			s.draft.UsedEvidenceIDs = []evidence.EvidenceID{"EV-fake"}
			s.draft.Claims[0].EvidenceIDs = []evidence.EvidenceID{"EV-fake"}
		}, want: VerificationHITL, code: issueFakeCitation},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot := base.clone()
			if test.mutate != nil {
				test.mutate(&snapshot)
			}
			runtime := verificationRuntime(nil)
			result := runtime.verifySnapshot(context.Background(), snapshot)
			if result.Outcome != test.want {
				t.Fatalf("outcome = %s, want %s; issues=%#v", result.Outcome, test.want, result.Issues)
			}
			if test.code != "" && !hasIssue(result.Issues, test.code) {
				t.Fatalf("issues = %#v, want %s", result.Issues, test.code)
			}
		})
	}
}

func TestVerifySemanticUncertainAndEvidenceConflictRequireHITL(t *testing.T) {
	snapshot := validVerificationSnapshot()
	runtime := verificationRuntime(semanticJudgeFunc(func(context.Context, Claim, []evidence.GovernedEvidence) (SemanticSupport, error) {
		return SemanticUncertain, nil
	}))
	result := runtime.verifySnapshot(context.Background(), snapshot)
	if result.Outcome != VerificationHITL || !hasIssue(result.Issues, issueSemanticUncertain) {
		t.Fatalf("semantic result = %#v", result)
	}

	snapshot = validVerificationSnapshot()
	first := snapshot.allowlist["EV-good"]
	first.Metadata = map[string]any{"conflict_group": "deadline", "stance": "before"}
	snapshot.allowlist[first.ID] = first
	second := governed("EV-conflict", fact.DepartmentJWC, []string{"answer"}, true)
	second.Metadata = map[string]any{"conflict_group": "deadline", "stance": "after"}
	snapshot.allowlist[second.ID] = second
	result = verificationRuntime(nil).verifySnapshot(context.Background(), snapshot)
	if result.Outcome != VerificationHITL || !hasIssue(result.Issues, issueEvidenceConflict) {
		t.Fatalf("conflict result = %#v", result)
	}
}

func validVerificationSnapshot() verificationSnapshot {
	item := governed("EV-good", fact.DepartmentJWC, []string{"answer"}, true)
	return verificationSnapshot{draft: AnswerDraft{AnswerText: "answer", Confidence: .9,
		Claims: []Claim{{ClaimID: "claim-1", Type: ClaimFactual, Text: "answer", EvidenceIDs: []evidence.EvidenceID{item.ID},
			RequirementKeys: []string{"answer"}}}, UsedEvidenceIDs: []evidence.EvidenceID{item.ID}},
		allowlist: evidence.CitationAllowlist{item.ID: item}, routeDepartments: []fact.DepartmentID{fact.DepartmentJWC},
		coverage: evidence.CoverageReport{Complete: true, Satisfied: []string{"answer"}}}
}

func (s verificationSnapshot) clone() verificationSnapshot {
	result := s
	result.draft.Claims = append([]Claim(nil), s.draft.Claims...)
	for index := range result.draft.Claims {
		result.draft.Claims[index].EvidenceIDs = append([]evidence.EvidenceID(nil), s.draft.Claims[index].EvidenceIDs...)
		result.draft.Claims[index].RequirementKeys = append([]string(nil), s.draft.Claims[index].RequirementKeys...)
	}
	result.draft.UsedEvidenceIDs = append([]evidence.EvidenceID(nil), s.draft.UsedEvidenceIDs...)
	result.allowlist = make(evidence.CitationAllowlist, len(s.allowlist))
	for id, item := range s.allowlist {
		result.allowlist[id] = item
	}
	result.routeDepartments = append([]fact.DepartmentID(nil), s.routeDepartments...)
	return result
}

func verificationRuntime(judge SemanticFactJudge) *Runtime {
	return &Runtime{judge: judge, config: Config{RetryBudget: GlobalRetryBudget{MaxSynthesisRetries: 1},
		VerificationPolicy: VerificationPolicy{HITLOnConflict: true, HITLOnHighRiskMissing: true, HITLOnSemanticUncertain: true}}}
}

func TestFinalizeUsesOnlySupportedClaimsForLimitedResponse(t *testing.T) {
	good := governed("EV-good", fact.DepartmentJWC, []string{"known"}, true)
	bad := governed("EV-bad", fact.DepartmentJWC, []string{"missing"}, true)
	state := CampusGraphState{SessionID: "s", Intent: IntentResult{Type: IntentKnowledgeQuery},
		AnswerDraft: AnswerDraft{Confidence: .6, Claims: []Claim{
			{ClaimID: "known", Type: ClaimFactual, Text: "confirmed", EvidenceIDs: []evidence.EvidenceID{good.ID}},
			{ClaimID: "unsupported", Type: ClaimFactual, Text: "invented refund", EvidenceIDs: []evidence.EvidenceID{bad.ID}},
		}}, AggregatedEvidence: evidence.EvidenceReport{ValidEvidence: []evidence.GovernedEvidence{good, bad},
			CitationAllowlist: evidence.CitationAllowlist{good.ID: good, bad.ID: bad}},
		Coverage: evidence.CoverageReport{Complete: false, Missing: []string{"refund"}},
		Verification: VerificationResult{Outcome: VerificationLimited, SupportedClaims: []string{"known"},
			UnsupportedClaims: []string{"unsupported"}}}
	result := buildFinalResult(state)
	if result.Outcome != OutcomeLimited || !strings.Contains(result.Answer, "confirmed") ||
		strings.Contains(result.Answer, "invented") || !strings.Contains(result.Answer, "refund") {
		t.Fatalf("limited final result = %#v", result)
	}
}
