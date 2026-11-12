package compat

import (
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
)

// CampusChatResult mirrors the frozen Phase 0 frontend DTO only at the
// transport boundary. Campus graph/domain state does not depend on it.
type CampusChatResult struct {
	SessionID      string                 `json:"session_id"`
	Answer         string                 `json:"answer"`
	Citations      []CampusChatCitation   `json:"citations"`
	DepartmentIDs  []string               `json:"dept_ids"`
	Confidence     float64                `json:"confidence"`
	IntentType     string                 `json:"intent_type"`
	Verification   CampusChatVerification `json:"verification"`
	RetrievedCount int                    `json:"retrieved_count"`
	Route          *CampusChatRoute       `json:"route,omitempty"`
}

type CampusChatCitation struct {
	DocumentID    string   `json:"doc_id"`
	DocumentTitle string   `json:"doc_title"`
	DepartmentID  string   `json:"dept_id"`
	ChunkIndex    int      `json:"chunk_index"`
	SectionPath   []string `json:"section_path"`
	Snippet       string   `json:"snippet"`
	SourceURL     string   `json:"source_url,omitempty"`
	ReviewedAt    string   `json:"reviewed_at,omitempty"`
	CampusScope   string   `json:"campus_scope,omitempty"`
	Authority     string   `json:"authority,omitempty"`
}

type CampusChatVerification struct {
	Passed bool     `json:"passed"`
	Score  float64  `json:"score"`
	Issues []string `json:"issues"`
}

type CampusChatRoute struct {
	DepartmentIDs   []string `json:"dept_ids"`
	DepartmentNames []string `json:"dept_names"`
	MatchedBy       string   `json:"matched_by"`
	Confidence      float64  `json:"confidence"`
	Reasons         []string `json:"reasons"`
}

func MapCampusChatResult(result campusgraph.CampusFinalResult) CampusChatResult {
	mapped := CampusChatResult{SessionID: result.SessionID, Answer: result.Answer,
		Citations:     make([]CampusChatCitation, 0, len(result.Citations)),
		DepartmentIDs: make([]string, 0, len(result.DepartmentIDs)), Confidence: result.Confidence,
		IntentType: string(result.IntentType), RetrievedCount: result.RetrievedCount,
		Verification: CampusChatVerification{Passed: result.Verification.Passed, Score: result.Verification.Score,
			Issues: make([]string, 0, len(result.Verification.Issues))}}
	for _, citation := range result.Citations {
		mapped.Citations = append(mapped.Citations, CampusChatCitation{DocumentID: citation.DocumentID,
			DocumentTitle: citation.DocumentTitle, DepartmentID: string(citation.DepartmentID),
			ChunkIndex: citation.ChunkIndex, SectionPath: append([]string(nil), citation.SectionPath...), Snippet: citation.Snippet,
			SourceURL: citation.SourceURL, ReviewedAt: citation.ReviewedAt, CampusScope: citation.CampusScope, Authority: citation.Authority})
	}
	for _, departmentID := range result.DepartmentIDs {
		mapped.DepartmentIDs = append(mapped.DepartmentIDs, string(departmentID))
	}
	for _, issue := range result.Verification.Issues {
		mapped.Verification.Issues = append(mapped.Verification.Issues, issue.Code)
	}
	if result.Route != nil {
		mapped.Route = &CampusChatRoute{DepartmentIDs: make([]string, 0, len(result.Route.DepartmentIDs)),
			DepartmentNames: append([]string(nil), result.Route.DepartmentNames...), MatchedBy: result.Route.MatchedBy,
			Confidence: result.Route.Confidence, Reasons: append([]string(nil), result.Route.Reasons...)}
		for _, departmentID := range result.Route.DepartmentIDs {
			mapped.Route.DepartmentIDs = append(mapped.Route.DepartmentIDs, string(departmentID))
		}
	}
	return mapped
}
