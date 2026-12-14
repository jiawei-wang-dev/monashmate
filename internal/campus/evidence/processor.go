package evidence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	sharedevidence "github.com/jiawei-wang-dev/WatchOps-Lite/internal/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	metrics "github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability/metrics"
	"go.opentelemetry.io/otel/attribute"
)

type Processor struct {
	validator FactValidator
	policy    ScoringPolicy
}

func NewProcessor(validator FactValidator, policy ScoringPolicy) (*Processor, error) {
	if policy == (ScoringPolicy{}) {
		policy = DefaultScoringPolicy()
	}
	weight := policy.RelevanceWeight + policy.AuthorityWeight + policy.FreshnessWeight + policy.ConfidenceWeight
	if math.Abs(weight-1) > .000001 || policy.HighThreshold <= policy.MediumThreshold ||
		policy.MediumThreshold < 0 || policy.HighThreshold > 1 || !validLevel(policy.MinimumCitable) {
		return nil, fmt.Errorf("%w: invalid evidence scoring policy", ErrInvalidArgument)
	}
	return &Processor{validator: validator, policy: policy}, nil
}

func (p *Processor) Process(ctx context.Context, request ProcessRequest) (report EvidenceReport, resultErr error) {
	started := time.Now()
	if request.AsOf.IsZero() || len(request.AllowedDepartments) == 0 {
		return EvidenceReport{}, fmt.Errorf("%w: allowed departments and as-of time are required", ErrInvalidArgument)
	}
	if err := validateRequirements(request.Requirements); err != nil {
		return EvidenceReport{}, err
	}
	ctx, span := observability.StartSpan(ctx, "campus.evidence.process",
		attribute.Int("evidence.raw_count", len(request.Evidence)),
		attribute.Int("coverage.requirement_count", len(request.Requirements)))
	defer func() {
		metrics.ObserveCampusEvidence(len(request.Evidence), len(report.ValidEvidence), len(report.RejectedEvidence),
			len(report.CitationAllowlist), report.Coverage.Complete, len(report.Coverage.Missing), time.Since(started))
		span.SetAttributes(attribute.Int("evidence.valid_count", len(report.ValidEvidence)),
			attribute.Int("evidence.rejected_count", len(report.RejectedEvidence)),
			attribute.Int("evidence.citation_allowlist_count", len(report.CitationAllowlist)),
			attribute.Bool("coverage.complete", report.Coverage.Complete),
			attribute.Int("coverage.missing_count", len(report.Coverage.Missing)))
		if resultErr != nil {
			observability.MarkError(span, "Campus evidence processing failed")
		}
		span.End()
	}()

	normalized := make([]RawEvidence, 0, len(request.Evidence))
	for _, item := range request.Evidence {
		normalized = append(normalized, normalize(item))
	}
	// Validate each copy before it can contribute provenance or satisfy a
	// requirement. Two hits for one chunk may have different trust levels.
	verified, rejected, err := p.hardValidate(ctx, normalized, request)
	if err != nil {
		return EvidenceReport{}, err
	}
	validated, duplicates := dedupe(verified)
	report.RejectedEvidence = append(rejected, duplicates...)
	report.ValidEvidence = make([]GovernedEvidence, 0, len(validated))
	for _, item := range validated {
		score := p.score(item, request.AsOf)
		level := p.level(score.Final)
		governed := GovernedEvidence{RawEvidence: item, Score: score, Level: level,
			Citable: p.citable(item, level)}
		report.ValidEvidence = append(report.ValidEvidence, governed)
	}
	sort.SliceStable(report.ValidEvidence, func(left, right int) bool {
		if report.ValidEvidence[left].Score.Final == report.ValidEvidence[right].Score.Final {
			return report.ValidEvidence[left].ID < report.ValidEvidence[right].ID
		}
		return report.ValidEvidence[left].Score.Final > report.ValidEvidence[right].Score.Final
	})
	report.CitationAllowlist = make(CitationAllowlist)
	stableIDs := make([]string, 0, len(report.ValidEvidence))
	for _, item := range report.ValidEvidence {
		if !item.Citable {
			continue
		}
		report.CitationAllowlist[item.ID] = item
		stableIDs = append(stableIDs, string(item.ID))
	}
	report.DisplayCitations = make(DisplayCitationMap)
	for display, stableID := range sharedevidence.DisplayCitationMap(stableIDs) {
		report.DisplayCitations[display] = EvidenceID(stableID)
	}
	report.Coverage = BuildCoverage(request.Requirements, report.ValidEvidence)
	ids := make([]string, 0, len(report.ValidEvidence))
	for _, item := range report.ValidEvidence {
		ids = append(ids, string(item.ID))
	}
	span.SetAttributes(attribute.StringSlice("evidence.stable_ids", ids))
	return report, nil
}

func normalize(item RawEvidence) RawEvidence {
	item.SourceID = strings.TrimSpace(item.SourceID)
	item.DocumentID = strings.TrimSpace(item.DocumentID)
	item.VersionID = strings.TrimSpace(item.VersionID)
	item.ChunkID = strings.TrimSpace(item.ChunkID)
	item.Title = strings.TrimSpace(item.Title)
	// Retrieval hashes cover the exact stored bytes, including whitespace.
	if item.SourceType != SourceRetrieval {
		item.Content = strings.TrimSpace(item.Content)
	}
	item.ContentHash = strings.ToLower(strings.TrimSpace(item.ContentHash))
	item.DocumentType = strings.TrimSpace(item.DocumentType)
	item.DocumentSourceType = strings.TrimSpace(item.DocumentSourceType)
	item.SectionPath = uniqueNonEmpty(item.SectionPath)
	item.RequirementKeys = uniqueNonEmpty(item.RequirementKeys)
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	if item.ID == "" {
		switch item.SourceType {
		case SourceRetrieval:
			item.ID = RetrievalEvidenceID(item.VersionID, item.ChunkID)
		default:
			item.ID = EvidenceID(sharedevidence.StableID("EV", string(item.SourceType), item.SourceID))
		}
	}
	return item
}

func dedupe(items []RawEvidence) ([]RawEvidence, []RejectedEvidence) {
	result := make([]RawEvidence, 0, len(items))
	rejected := make([]RejectedEvidence, 0)
	seen := make(map[string]int, len(items))
	for _, item := range items {
		key := string(item.ID)
		if item.VersionID != "" && item.ChunkID != "" {
			key = "chunk:" + item.VersionID + ":" + item.ChunkID
		}
		if index, exists := seen[key]; exists {
			result[index].Provenance = mergeProvenance(result[index].Provenance, item.Provenance)
			result[index].RequirementKeys = uniqueNonEmpty(append(result[index].RequirementKeys, item.RequirementKeys...))
			rejected = append(rejected, RejectedEvidence{Evidence: item, Reason: RejectDuplicate,
				Detail: "evidence identity already processed; provenance merged"})
			continue
		}
		seen[key] = len(result)
		result = append(result, item)
	}
	return result, rejected
}

func (p *Processor) hardValidate(ctx context.Context, items []RawEvidence, request ProcessRequest) ([]RawEvidence, []RejectedEvidence, error) {
	departments := make(map[fact.DepartmentID]struct{}, len(request.AllowedDepartments))
	for _, department := range request.AllowedDepartments {
		departments[department] = struct{}{}
	}
	untrustedIDs := make([]string, 0)
	for _, item := range items {
		if _, allowed := departments[item.DepartmentID]; allowed && item.SourceType == SourceRetrieval &&
			!trustedRetrieval(item, request.AsOf) && item.ChunkID != "" {
			untrustedIDs = append(untrustedIDs, item.ChunkID)
		}
	}
	validated := map[string]fact.ValidatedChunk{}
	if len(untrustedIDs) > 0 && p.validator != nil {
		var err error
		validated, err = p.validator.ValidateChunks(ctx, uniqueNonEmpty(untrustedIDs), fact.ValidationScope{
			AllowedDepartments: request.AllowedDepartments, AsOf: request.AsOf})
		if err != nil {
			return nil, nil, err
		}
	}
	valid := make([]RawEvidence, 0, len(items))
	rejected := make([]RejectedEvidence, 0)
	for _, item := range items {
		value, reason, detail := validateOne(item, departments, request.AsOf, validated)
		if reason != "" {
			rejected = append(rejected, RejectedEvidence{Evidence: item, Reason: reason, Detail: detail})
			continue
		}
		valid = append(valid, value)
	}
	return valid, rejected, nil
}

func validateOne(item RawEvidence, departments map[fact.DepartmentID]struct{}, asOf time.Time, validated map[string]fact.ValidatedChunk) (RawEvidence, RejectReason, string) {
	if item.SourceType == SourceUserMemory {
		return item, RejectInvalidSource, "user memory is context-only and cannot automatically become factual evidence"
	}
	switch item.SourceType {
	case SourceRetrieval, SourceTool, SourceOrganizationMemory, SourceSystemRule:
	default:
		return item, RejectInvalidSource, "unsupported evidence source"
	}
	if item.ID == "" || item.SourceID == "" || strings.TrimSpace(item.Content) == "" {
		return item, RejectMissingProvenance, "stable ID, source identity, and content are required"
	}
	if item.DepartmentID != "" {
		if _, ok := departments[item.DepartmentID]; !ok {
			return item, RejectScopeDenied, "evidence department is outside the allowed scope"
		}
	}
	if item.EffectiveAt != nil && item.EffectiveAt.After(asOf) {
		return item, RejectNotEffective, "evidence is not yet effective"
	}
	if item.ExpiresAt != nil && !item.ExpiresAt.After(asOf) {
		return item, RejectExpired, "evidence has expired"
	}
	if item.SourceType == SourceRetrieval {
		if item.DepartmentID == "" || item.DocumentID == "" || item.VersionID == "" || item.ChunkID == "" {
			return item, RejectMissingProvenance, "retrieval department, document, version, and chunk identities are required"
		}
		if item.VersionStatus != fact.VersionActive {
			return item, RejectInvalidVersion, "retrieval evidence version is not active"
		}
		digest := sha256.Sum256([]byte(item.Content))
		if item.ContentHash != hex.EncodeToString(digest[:]) {
			return item, RejectContentMismatch, "retrieval content does not match its SHA-256 digest"
		}
		if !trustedRetrieval(item, asOf) {
			authoritative, ok := validated[item.ChunkID]
			if !ok {
				return item, RejectInvalidVersion, "Fact Plane rejected the retrieval chunk"
			}
			if authoritative.Chunk.DocumentID != item.DocumentID || authoritative.Chunk.VersionID != item.VersionID ||
				authoritative.Chunk.DepartmentID != item.DepartmentID ||
				authoritative.Document.DepartmentID != item.DepartmentID ||
				authoritative.Chunk.ContentHash != item.ContentHash || authoritative.Chunk.Content != item.Content {
				return item, RejectContentMismatch, "retrieval content differs from the authoritative Fact Plane"
			}
			if !sameOptionalInt(authoritative.Chunk.PageStart, item.PageStart) ||
				!sameOptionalInt(authoritative.Chunk.PageEnd, item.PageEnd) {
				return item, RejectContentMismatch, "retrieval page provenance differs from the authoritative Fact Plane"
			}
			item.Title = authoritative.Document.Title
			if item.Title == "" {
				item.Title = authoritative.Chunk.Title
			}
			item.DocumentType, item.DocumentSourceType = authoritative.Document.DocumentType, authoritative.Document.SourceType
			item.EffectiveAt, item.ExpiresAt = authoritative.Version.EffectiveAt, authoritative.Version.ExpiresAt
			item.Metadata = retrievalMetadata(authoritative.Chunk.Metadata, authoritative.Chunk.ChunkIndex)
			item.Content = authoritative.Chunk.Content
			item.SectionPath = append([]string(nil), authoritative.Chunk.SectionPath...)
			item.PageStart, item.PageEnd = authoritative.Chunk.PageStart, authoritative.Chunk.PageEnd
			item.Provenance = append(item.Provenance, Provenance{Method: "evidence_batch_validation",
				Validator: retrieval.FactValidatorMySQLBatch, Validated: true, ValidatedAt: asOf})
		}
	}
	if item.SourceType == SourceTool && item.DepartmentID == "" {
		return item, RejectMissingProvenance, "tool evidence requires a department identity"
	}
	if item.SourceType == SourceTool && !completeToolProvenance(item.Provenance) {
		return item, RejectMissingProvenance, "tool evidence requires tool and stable resource or run/item identity"
	}
	if len(item.Provenance) == 0 {
		return item, RejectMissingProvenance, "evidence provenance is required"
	}
	return item, "", ""
}

func sameOptionalInt(left, right *int) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

// Retrieve stamps results with the request AsOf, not the wall-clock time.
// A different snapshot must go back through scoped, batched validation.
func trustedRetrieval(item RawEvidence, asOf time.Time) bool {
	for _, provenance := range item.Provenance {
		if provenance.Method == "campus_retrieval" && provenance.Validated &&
			provenance.Validator == retrieval.FactValidatorMySQLBatch && !provenance.ValidatedAt.IsZero() && provenance.ValidatedAt.Equal(asOf) {
			return true
		}
	}
	return false
}

func completeToolProvenance(values []Provenance) bool {
	for _, value := range values {
		if value.ToolName != "" && (value.ResourceID != "" || value.ToolRunID != "" && value.ResultItemID != "") {
			return true
		}
	}
	return false
}

func cloneMetadata(source map[string]any) map[string]any {
	result := make(map[string]any, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func uniqueNonEmpty(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func mergeProvenance(left, right []Provenance) []Provenance {
	result := append([]Provenance(nil), left...)
	seen := make(map[string]struct{}, len(result))
	for _, value := range result {
		seen[fmt.Sprintf("%#v", value)] = struct{}{}
	}
	for _, value := range right {
		key := fmt.Sprintf("%#v", value)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, value)
	}
	return result
}
