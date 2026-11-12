package portal

import (
	"context"
	"time"
)

type loopRecord struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

func (s *Service) loopActivity(ctx context.Context) (map[string][]loopRecord, error) {
	result := make(map[string][]loopRecord)
	for _, item := range []struct{ key, query string }{
		{"feedback", `SELECT f.id,t.query_text,f.feedback_type,f.comment,f.created_at
			FROM campus_feedback f JOIN campus_business_traces t ON t.id=f.trace_id ORDER BY f.created_at DESC,f.id LIMIT 6`},
		{"replays", `SELECT id,input_query,status,suite_name,created_at
			FROM campus_replay_cases ORDER BY created_at DESC,id LIMIT 6`},
		{"candidates", `SELECT id,description,status,version,created_at
			FROM campus_strategy_candidates ORDER BY created_at DESC,id LIMIT 6`},
	} {
		rows, err := s.db.QueryContext(ctx, item.query)
		if err != nil {
			return nil, err
		}
		records := []loopRecord{}
		for rows.Next() {
			var record loopRecord
			var created time.Time
			if err := rows.Scan(&record.ID, &record.Title, &record.Status, &record.Detail, &created); err != nil {
				rows.Close()
				return nil, err
			}
			records = append(records, record)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		result[item.key] = records
	}
	return result, nil
}
