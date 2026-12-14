package evidence

import (
	"fmt"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	sharedevidence "github.com/jiawei-wang-dev/WatchOps-Lite/internal/evidence"
)

func FromRetrieval(results []retrieval.Result, requirementKeys ...string) []RawEvidence {
	items := make([]RawEvidence, 0, len(results))
	for _, result := range results {
		items = append(items, RawEvidence{
			ID: RetrievalEvidenceID(result.VersionID, result.ChunkID), SourceType: SourceRetrieval,
			SourceID: result.ChunkID, DocumentID: result.DocumentID, VersionID: result.VersionID,
			VersionStatus: result.VersionStatus, ChunkID: result.ChunkID, DepartmentID: result.DepartmentID,
			DocumentType: result.DocumentType, DocumentSourceType: result.DocumentSourceType,
			Title: result.Title, Content: result.Content, SectionPath: append([]string(nil), result.SectionPath...),
			PageStart: result.PageStart, PageEnd: result.PageEnd, EffectiveAt: result.EffectiveAt,
			ExpiresAt: result.ExpiresAt, ContentHash: result.ContentHash,
			Provenance: []Provenance{{Method: "campus_retrieval", SourcePath: result.SourceFilename,
				Validator: result.FactValidation.Validator, Validated: result.FactValidation.Validated,
				ValidatedAt: result.FactValidation.ValidatedAt}},
			RetrievalScores: RetrievalScores{BM25Score: result.BM25Score, BM25Rank: result.BM25Rank,
				DenseScore: result.DenseScore, DenseRank: result.DenseRank, RRFScore: result.RRFScore,
				RerankScore: result.RerankScore},
			RequirementKeys: append([]string(nil), requirementKeys...), Metadata: retrievalMetadata(result.Metadata, result.ChunkIndex),
		})
	}
	return items
}

// The citation renderer reads chunk_index from metadata. The Fact Plane's
// typed index wins over optional document metadata, including for chunk zero.
func retrievalMetadata(metadata map[string]any, index int) map[string]any {
	result := cloneMetadata(metadata)
	result["chunk_index"] = index
	return result
}

func RetrievalEvidenceID(versionID, chunkID string) EvidenceID {
	return EvidenceID(sharedevidence.StableID("EV", string(SourceRetrieval), versionID, chunkID))
}

type ToolEvidenceInput struct {
	ToolName        string
	ToolRunID       string
	ResultItemID    string
	ResourceID      string
	DepartmentID    fact.DepartmentID
	Title           string
	Content         string
	ObservedAt      time.Time
	RequirementKeys []string
	Metadata        map[string]any
}

func FromTool(input ToolEvidenceInput) (RawEvidence, error) {
	toolName := strings.TrimSpace(input.ToolName)
	resourceID := strings.TrimSpace(input.ResourceID)
	resultItemID := strings.TrimSpace(input.ResultItemID)
	toolRunID := strings.TrimSpace(input.ToolRunID)
	if toolName == "" || strings.TrimSpace(input.Content) == "" ||
		(resourceID == "" && (toolRunID == "" || resultItemID == "")) {
		return RawEvidence{}, fmt.Errorf("%w: tool name, content, and stable resource or run/item identity are required", ErrInvalidArgument)
	}
	identity := resourceID
	if identity == "" {
		identity = toolRunID + ":" + resultItemID
	}
	id := EvidenceID(sharedevidence.StableID("EV", string(SourceTool), toolName, identity))
	return RawEvidence{ID: id, SourceType: SourceTool, SourceID: identity, DepartmentID: input.DepartmentID,
		Title: strings.TrimSpace(input.Title), Content: strings.TrimSpace(input.Content),
		Provenance: []Provenance{{Method: "tool_adapter", ToolName: toolName, ToolRunID: toolRunID,
			ResultItemID: resultItemID, ResourceID: resourceID, ObservedAt: input.ObservedAt}},
		RequirementKeys: append([]string(nil), input.RequirementKeys...), Metadata: cloneMetadata(input.Metadata)}, nil
}
