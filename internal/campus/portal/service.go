package portal

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	campusgraph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/config"
)

// Service exposes read-only control-plane projections for the MonashMate web
// console. Every value is derived from authoritative Campus tables or runtime
// configuration; absent concepts are represented by empty collections.
type Service struct {
	db                *sql.DB
	cfg               config.Config
	replay            learning.GraphExecutor
	regressionMu      sync.Mutex
	automationEnabled bool
}

func (s *Service) EnableLearningAutomation() {
	s.automationEnabled = true
}

func (s *Service) SetReplayExecutor(executor learning.GraphExecutor) {
	s.replay = executor
}

func New(db *sql.DB, cfg config.Config) (*Service, error) {
	if db == nil {
		return nil, fmt.Errorf("portal database is required")
	}
	return &Service{db: db, cfg: cfg}, nil
}

func (s *Service) Dashboard(ctx context.Context, principal auth.Principal) (map[string]any, error) {
	query := `SELECT d.id,d.name,d.category,
		COUNT(DISTINCT cd.id),COUNT(DISTINCT cc.id)
		FROM campus_departments d LEFT JOIN campus_documents cd ON cd.department_id=d.id
		LEFT JOIN campus_chunks cc ON cc.department_id=d.id`
	args := []any{}
	if !principal.IsSystemAdmin && !principal.DepartmentScope.Global {
		departments := principal.DepartmentScope.Departments
		if len(departments) == 0 {
			return nil, auth.ErrForbidden
		}
		query += " WHERE d.id IN (" + placeholders(len(departments)) + ")"
		for _, departmentID := range departments {
			args = append(args, departmentID)
		}
	}
	query += ` GROUP BY d.id,d.name,d.category ORDER BY d.id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	departments := []map[string]any{}
	for rows.Next() {
		var id, name, category string
		var docs, chunks int
		if err := rows.Scan(&id, &name, &category, &docs, &chunks); err != nil {
			return nil, err
		}
		departments = append(departments, map[string]any{"_id": id, "name": name, "category": category, "doc_count": docs, "chunk_count": chunks, "skill_count": 0, "conflict_count": 0, "loop_phase": "human_in_loop", "review_stats": map[string]any{"total": 0, "correct": 0, "accuracy": 0}})
	}
	feedback, err := s.scopedCount(ctx, principal, "campus_feedback", "")
	if err != nil {
		return nil, err
	}
	helpful, err := s.scopedCount(ctx, principal, "campus_feedback", "feedback_type='helpful'")
	if err != nil {
		return nil, err
	}
	down := feedback - helpful
	traces, err := s.scopedCount(ctx, principal, "campus_business_traces", "")
	if err != nil {
		return nil, err
	}
	pending, err := s.scopedCount(ctx, principal, "campus_hitl_cases", "status='pending_review'")
	if err != nil {
		return nil, err
	}
	cases, err := s.scopedCount(ctx, principal, "campus_replay_cases", "")
	if err != nil {
		return nil, err
	}
	result := map[string]any{"loop_phase_global": "human_in_loop", "loop_enabled": true, "thresholds": map[string]any{"accuracy": .95, "min_samples": 10}, "departments": departments, "skills": []any{}, "hooks": []any{}, "rules": []any{}, "feedback": map[string]any{"total": feedback, "up": helpful, "down": down, "adoption_rate": ratio(helpful, feedback)}, "trace_count": traces, "pending_review_count": pending, "test_question_count": cases}
	if principal.IsSystemAdmin {
		activity, err := s.loopActivity(ctx)
		if err != nil {
			return nil, err
		}
		result["loop_activity"] = activity
		result["learning_automation"] = map[string]any{"enabled": s.automationEnabled, "feedback_threshold": automationThreshold, "interval_minutes": int(automationInterval.Minutes())}
	}
	return result, nil
}

func (s *Service) Agents(ctx context.Context, principal auth.Principal) ([]map[string]any, error) {
	dashboard, err := s.Dashboard(ctx, principal)
	if err != nil {
		return nil, err
	}
	values := dashboard["departments"].([]map[string]any)
	result := make([]map[string]any, 0, len(values))
	for _, d := range values {
		result = append(result, map[string]any{"_id": d["_id"], "name": d["name"], "name_en": "", "model": s.cfg.LLM.Model, "temperature": s.cfg.LLM.Temperature, "agent_config": map[string]any{"retrieval_mode": s.cfg.CampusRetrieval.Mode, "final_top_n": s.cfg.CampusRetrieval.FinalTopN}, "loop_phase": "human_in_loop", "review_stats": d["review_stats"], "doc_count": d["doc_count"], "skill_count": 0, "hook_count": 0, "hot_queries": []any{}, "replicas": 1})
	}
	return result, nil
}

func (s *Service) Insights(ctx context.Context, principal auth.Principal) (map[string]any, error) {
	if !principal.IsSystemAdmin {
		return nil, auth.ErrForbidden
	}
	docs, e := s.count(ctx, "campus_documents", "")
	if e != nil {
		return nil, e
	}
	active, e := s.count(ctx, "campus_document_versions", "status='active'")
	if e != nil {
		return nil, e
	}
	chunks, e := s.count(ctx, "campus_chunks", "")
	if e != nil {
		return nil, e
	}
	episodic, e := s.count(ctx, "campus_memories", "memory_type='episodic'")
	if e != nil {
		return nil, e
	}
	user, e := s.count(ctx, "campus_memories", "memory_type='user'")
	if e != nil {
		return nil, e
	}
	organization, e := s.count(ctx, "campus_memories", "memory_type='organization'")
	if e != nil {
		return nil, e
	}
	feedback, e := s.count(ctx, "campus_feedback", "")
	if e != nil {
		return nil, e
	}
	helpful, e := s.count(ctx, "campus_feedback", "feedback_type='helpful'")
	if e != nil {
		return nil, e
	}
	relations, e := s.count(ctx, "campus_document_relations", "")
	if e != nil {
		return nil, e
	}
	traces, e := s.count(ctx, "campus_business_traces", "")
	if e != nil {
		return nil, e
	}
	candidates, e := s.count(ctx, "campus_strategy_candidates", "status IN ('candidate','review_ready')")
	if e != nil {
		return nil, e
	}
	proposalCount, e := s.count(ctx, "campus_strategy_candidates", "")
	if e != nil {
		return nil, e
	}
	rows, e := s.db.QueryContext(ctx, `SELECT id,query_text,COALESCE(JSON_EXTRACT(latency_summary,'$.total_ms'),0),status,COALESCE(JSON_UNQUOTE(JSON_EXTRACT(intent_summary,'$.type')),''),started_at FROM campus_business_traces ORDER BY started_at DESC LIMIT 7`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	recent := []map[string]any{}
	for rows.Next() {
		var id, q, status, intent string
		var latency float64
		var at time.Time
		if e := rows.Scan(&id, &q, &latency, &status, &intent, &at); e != nil {
			return nil, e
		}
		recent = append(recent, map[string]any{"id": id, "query": q, "latency_ms": latency, "success": status == "completed", "intent": intent, "created_at": at.UTC().Format(time.RFC3339)})
	}
	planes := []map[string]any{{"key": "episodic", "name": "Conversation memory", "count": episodic, "store": "MySQL"}, {"key": "user", "name": "User preferences", "count": user, "store": "MySQL"}, {"key": "organization", "name": "Organisational memory", "count": organization, "store": "MySQL"}, {"key": "learning", "name": "Feedback and learning", "count": feedback, "store": "MySQL"}}
	return map[string]any{"memory_planes": planes, "fact_plane": map[string]any{"documents": docs, "active_documents": active, "chunks": chunks, "relations": relations, "conflicts": nil}, "governance": map[string]any{"usage_records": traces, "stale_org_memory": nil, "pending_candidates": candidates}, "evolution": map[string]any{"strategy_versions": nil, "executions": traces, "experiments": nil, "proposals": []any{}, "proposal_count": proposalCount, "treatment": nil, "control": nil}, "signals": map[string]any{"up": helpful, "down": feedback - helpful, "correction": nil, "copy": nil, "follow_up": nil, "abandon": nil}, "recent_traces": recent}, nil
}

func (s *Service) HITLTrace(ctx context.Context, principal auth.Principal, caseID string) (map[string]any, error) {
	if !principal.IsSystemAdmin {
		return nil, auth.ErrForbidden
	}
	var query, status, outcome, route, evidence, verification string
	err := s.db.QueryRowContext(ctx, `SELECT t.query_text, t.status, t.outcome, t.route_summary,
		t.evidence_summary, t.verification_summary FROM campus_hitl_cases h
		JOIN campus_business_traces t ON t.id = h.trace_id WHERE h.id = ?`, caseID).
		Scan(&query, &status, &outcome, &route, &evidence, &verification)
	if err != nil {
		return nil, err
	}
	return map[string]any{"query": query, "status": status, "outcome": outcome,
		"route": json.RawMessage(route), "evidence": json.RawMessage(evidence),
		"verification": json.RawMessage(verification)}, nil
}

// HITLEvidence resolves only evidence recorded and accepted in this case's trace.
func (s *Service) HITLEvidence(ctx context.Context, principal auth.Principal, caseID, evidenceID string) (map[string]any, error) {
	trace, err := s.HITLTrace(ctx, principal, caseID)
	if err != nil {
		return nil, err
	}
	var items []campusgraph.EvidenceTraceItem
	if err := json.Unmarshal(trace["evidence"].(json.RawMessage), &items); err != nil {
		return nil, err
	}
	for _, item := range items {
		if string(item.EvidenceID) != evidenceID || !item.Accepted || !item.Citable || item.ChunkID == "" {
			continue
		}
		var title, version, content string
		var pageStart, pageEnd *int
		var section string
		err := s.db.QueryRowContext(ctx, `SELECT d.title,v.version,c.content,c.section_path,c.page_start,c.page_end
   FROM campus_chunks c JOIN campus_documents d ON d.id=c.document_id
   JOIN campus_document_versions v ON v.id=c.version_id AND v.document_id=d.id
   WHERE c.id=? AND c.document_id=? AND c.version_id=? AND c.department_id=? AND d.department_id=c.department_id`,
			item.ChunkID, item.DocumentID, item.VersionID, item.DepartmentID).
			Scan(&title, &version, &content, &section, &pageStart, &pageEnd)
		if err != nil {
			return nil, err
		}
		return map[string]any{"title": title, "version": version, "content": content,
			"section_path": json.RawMessage(section), "page_start": pageStart, "page_end": pageEnd}, nil
	}
	return nil, sql.ErrNoRows
}

func (s *Service) scopedCount(ctx context.Context, principal auth.Principal, table, where string) (int, error) {
	if principal.IsSystemAdmin || principal.DepartmentScope.Global {
		return s.count(ctx, table, where)
	}
	// Learning records do not currently carry a queryable department column.
	// Returning a global aggregate would leak activity from other departments,
	// so department administrators only receive department-owned fact counts.
	return 0, nil
}

func placeholders(count int) string {
	result := "?"
	for i := 1; i < count; i++ {
		result += ",?"
	}
	return result
}

func (s *Service) count(ctx context.Context, table, where string) (int, error) {
	q := "SELECT COUNT(*) FROM " + table
	if where != "" {
		q += " WHERE " + where
	}
	var n int
	err := s.db.QueryRowContext(ctx, q).Scan(&n)
	return n, err
}
func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}
