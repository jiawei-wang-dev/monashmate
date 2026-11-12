package readiness

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	es "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
)

func CheckStoragePair(ctx context.Context, db *sql.DB, index es.Executor, name string) error {
	if db == nil || index == nil {
		return fmt.Errorf("Campus storage unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var migrated int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations
		WHERE version IN ('0008_department_chunk_cascade.up.sql','0009_department_service_keys.up.sql')`).Scan(&migrated); err != nil || migrated != 2 {
		return fmt.Errorf("Campus department migrations incomplete")
	}
	if err := CheckIndexKeys(ctx, index, name); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT c.department_id, MIN(c.id)
		FROM campus_chunks c JOIN campus_document_versions v ON v.id=c.version_id
		WHERE v.status='active' AND (v.effective_at IS NULL OR v.effective_at<=UTC_TIMESTAMP(6))
		AND (v.expires_at IS NULL OR v.expires_at>UTC_TIMESTAMP(6))
		GROUP BY c.department_id`)
	if err != nil {
		return fmt.Errorf("Campus active chunk sample unavailable")
	}
	defer rows.Close()
	for rows.Next() {
		var department, chunk string
		if err := rows.Scan(&department, &chunk); err != nil {
			return err
		}
		count, err := indexCount(ctx, index, name, map[string]any{"bool": map[string]any{"filter": []any{
			map[string]any{"term": map[string]string{"department_id": department}},
			map[string]any{"term": map[string]string{"chunk_id": chunk}},
		}}})
		if err != nil {
			return err
		}
		if count != 1 {
			return fmt.Errorf("Campus index is missing an active chunk for department %s", department)
		}
	}
	return rows.Err()
}

func CheckIndexKeys(ctx context.Context, index es.Executor, name string) error {
	keys := make([]string, 0, 7)
	for _, department := range fact.FrozenDepartments() {
		keys = append(keys, fact.LegacyDepartmentKey(department.ID))
	}
	count, err := indexCount(ctx, index, name, map[string]any{"terms": map[string][]string{"department_id": keys}})
	if err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("Campus index contains %d chunks with legacy department keys", count)
	}
	return nil
}

func indexCount(ctx context.Context, index es.Executor, name string, query map[string]any) (int, error) {
	body, err := json.Marshal(map[string]any{"query": query})
	if err != nil {
		return 0, err
	}
	response, err := index.Do(ctx, es.Request{Method: http.MethodPost, Path: "/" + url.PathEscape(name) + "/_count",
		Body: bytes.NewReader(body), ContentType: "application/json"})
	if err != nil {
		return 0, fmt.Errorf("Campus index count unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("Campus index count returned HTTP %d", response.StatusCode)
	}
	var result struct {
		Count  *int `json:"count"`
		Shards struct {
			Failed int `json:"failed"`
		} `json:"_shards"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 65536)).Decode(&result); err != nil ||
		result.Count == nil || result.Shards.Failed != 0 {
		return 0, fmt.Errorf("Campus index count response incomplete")
	}
	return *result.Count, nil
}
