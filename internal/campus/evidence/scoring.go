package evidence

import (
	"math"
	"strings"
	"time"
)

func (p *Processor) score(item RawEvidence, asOf time.Time) EvidenceScore {
	score := EvidenceScore{
		Relevance:  relevanceScore(item),
		Authority:  authorityScore(item),
		Freshness:  freshnessScore(item, asOf),
		Confidence: confidenceScore(item),
	}
	score.Final = round(score.Relevance*p.policy.RelevanceWeight +
		score.Authority*p.policy.AuthorityWeight +
		score.Freshness*p.policy.FreshnessWeight +
		score.Confidence*p.policy.ConfidenceWeight)
	return score
}

func relevanceScore(item RawEvidence) float64 {
	if item.RetrievalScores.RerankScore != nil {
		return clamp(*item.RetrievalScores.RerankScore)
	}
	if item.RetrievalScores.DenseScore != nil {
		return clamp(*item.RetrievalScores.DenseScore)
	}
	if item.RetrievalScores.BM25Score != nil && *item.RetrievalScores.BM25Score >= 0 {
		return clamp(*item.RetrievalScores.BM25Score / (*item.RetrievalScores.BM25Score + 1))
	}
	if item.RetrievalScores.RRFScore > 0 {
		return clamp(item.RetrievalScores.RRFScore * 30)
	}
	return .6
}

func authorityScore(item RawEvidence) float64 {
	documentType := strings.ToLower(item.DocumentType)
	sourceType := strings.ToLower(item.DocumentSourceType)
	switch {
	case item.SourceType == SourceSystemRule:
		return .9
	case item.SourceType == SourceTool:
		for _, value := range item.Provenance {
			if value.ResourceID != "" {
				return .85
			}
		}
		return .72
	case item.SourceType == SourceOrganizationMemory:
		return .55
	case strings.Contains(documentType, "policy") || strings.Contains(sourceType, "official"):
		return .95
	case strings.Contains(documentType, "notice") || strings.Contains(sourceType, "department"):
		return .85
	case strings.Contains(documentType, "faq"):
		return .72
	default:
		// Controlled samples are useful evidence but are not promoted to official authority.
		return .65
	}
}

func freshnessScore(item RawEvidence, asOf time.Time) float64 {
	if item.SourceType == SourceRetrieval {
		if item.ExpiresAt != nil && item.ExpiresAt.Sub(asOf) <= 30*24*time.Hour {
			return .75
		}
		return .9
	}
	for _, value := range item.Provenance {
		if !value.ObservedAt.IsZero() {
			age := asOf.Sub(value.ObservedAt)
			switch {
			case age < 0:
				return .6
			case age <= 24*time.Hour:
				return .9
			case age <= 30*24*time.Hour:
				return .75
			default:
				return .6
			}
		}
	}
	return .7
}

func confidenceScore(item RawEvidence) float64 {
	if item.SourceType == SourceRetrieval && trustedRetrieval(item) && validSHA256(item.ContentHash) {
		return .95
	}
	if item.SourceType == SourceTool {
		for _, value := range item.Provenance {
			if value.ResourceID != "" {
				return .85
			}
		}
		return .75
	}
	if len(item.Provenance) > 0 {
		return .7
	}
	return .4
}

func (p *Processor) level(final float64) EvidenceLevel {
	switch {
	case final >= p.policy.HighThreshold:
		return EvidenceLevelHigh
	case final >= p.policy.MediumThreshold:
		return EvidenceLevelMedium
	default:
		return EvidenceLevelLow
	}
}

func (p *Processor) citable(item RawEvidence, level EvidenceLevel) bool {
	return item.SourceType != SourceUserMemory && levelRank(level) >= levelRank(p.policy.MinimumCitable) &&
		item.ID != "" && item.Content != "" && len(item.Provenance) > 0
}

func validLevel(level EvidenceLevel) bool {
	return level == EvidenceLevelLow || level == EvidenceLevelMedium || level == EvidenceLevelHigh
}

func levelRank(level EvidenceLevel) int {
	switch level {
	case EvidenceLevelHigh:
		return 3
	case EvidenceLevelMedium:
		return 2
	case EvidenceLevelLow:
		return 1
	default:
		return 0
	}
}

func clamp(value float64) float64 {
	return math.Max(0, math.Min(1, value))
}

func round(value float64) float64 {
	return math.Round(clamp(value)*10000) / 10000
}
