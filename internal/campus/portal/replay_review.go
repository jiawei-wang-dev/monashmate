package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
)

type replayDocument struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Department string `json:"department"`
}

func (s *Service) reviewReplay(ctx context.Context, store *learning.MySQLStore, input WorkbenchAction) (any, error) {
	cases, err := store.ListReplayCases(ctx, "admin-feedback", learning.ReplayCandidate)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(cases, func(item learning.ReplayCase) bool { return item.ID == input.ID })
	if index < 0 {
		return nil, learning.ErrNotFound
	}
	item := cases[index]
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT d.id,d.title,d.department_id
		FROM campus_documents d JOIN campus_document_versions v ON d.id=v.document_id
		WHERE v.status='active' AND (v.effective_at IS NULL OR v.effective_at<=UTC_TIMESTAMP(6))
		AND (v.expires_at IS NULL OR v.expires_at>UTC_TIMESTAMP(6))
		ORDER BY d.title,d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	documents := []replayDocument{}
	for rows.Next() {
		var doc replayDocument
		if err := rows.Scan(&doc.ID, &doc.Title, &doc.Department); err != nil {
			return nil, err
		}
		for _, department := range item.Expectations.Departments {
			if string(department) == doc.Department && item.Principal.DepartmentScope.Contains(department) {
				documents = append(documents, doc)
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if input.Action == "inspect_replay" {
		return map[string]any{"id": item.ID, "query": item.Query, "expectations": item.Expectations, "documents": documents}, nil
	}
	outcome := campusgraph.FinalOutcome(input.Outcome)
	if outcome != campusgraph.OutcomeAnswered && outcome != campusgraph.OutcomeHITL {
		return nil, learning.ErrInvalidArgument
	}
	if len(input.DocumentIDs) > 10 || (outcome == campusgraph.OutcomeAnswered && len(input.DocumentIDs) == 0) ||
		(outcome == campusgraph.OutcomeHITL && len(input.DocumentIDs) != 0) {
		return nil, learning.ErrInvalidArgument
	}
	for _, id := range input.DocumentIDs {
		if !slices.ContainsFunc(documents, func(doc replayDocument) bool { return doc.ID == id }) {
			return nil, fmt.Errorf("%w: source document is outside the replay scope or inactive", learning.ErrInvalidArgument)
		}
	}
	for _, phrases := range [][]string{input.RequiredFacts, input.ForbiddenClaims} {
		if len(phrases) > 20 {
			return nil, learning.ErrInvalidArgument
		}
		for _, phrase := range phrases {
			if strings.TrimSpace(phrase) == "" || len(phrase) > 300 {
				return nil, learning.ErrInvalidArgument
			}
		}
	}
	expectations := learning.ReplayExpectations{RequiredFacts: input.RequiredFacts, ForbiddenClaims: input.ForbiddenClaims, Departments: item.Expectations.Departments, Outcome: outcome,
		DocumentIDs: input.DocumentIDs}
	if outcome == campusgraph.OutcomeAnswered {
		expectations.Verification = campusgraph.VerificationPass
	}
	encoded, err := json.Marshal(expectations)
	if err != nil {
		return nil, err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE campus_replay_cases SET expectations=?, status='approved', updated_at=UTC_TIMESTAMP(6)
		WHERE id=? AND suite_name='admin-feedback' AND status='candidate'`, encoded, item.ID)
	if err != nil {
		return nil, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected != 1 {
		return nil, learning.ErrReviewConflict
	}
	return map[string]any{"id": item.ID, "expectations": expectations}, nil
}
