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

	es "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	mysqlmigrations "github.com/jiawei-wang-dev/WatchOps-Lite/migrations/mysql"
)

type activeChunk struct {
	ID         string `json:"chunk_id"`
	Department string `json:"department_id"`
	Document   string `json:"document_id"`
	Version    string `json:"version_id"`
	Hash       string `json:"content_hash"`
}

// ReconcileActiveIndex checks every currently valid MySQL chunk against the
// candidate index. Pending and archived projections can legitimately coexist.
func ReconcileActiveIndex(ctx context.Context, db *sql.DB, index es.Executor, name string, asOf time.Time) (int, error) {
	if db == nil || index == nil || name == "" || asOf.IsZero() {
		return 0, fmt.Errorf("database, index, and reconciliation time are required")
	}
	if err := mysqlmigrations.Verify(ctx, db); err != nil {
		return 0, err
	}
	if err := CheckIndexKeys(ctx, index, name); err != nil {
		return 0, err
	}
	rows, err := db.QueryContext(ctx, `SELECT c.id,c.department_id,c.document_id,c.version_id,c.content_hash
		FROM campus_chunks c JOIN campus_document_versions v ON v.id=c.version_id
		WHERE v.status='active' AND (v.effective_at IS NULL OR v.effective_at<=?)
		AND (v.expires_at IS NULL OR v.expires_at>?) ORDER BY c.id`, asOf, asOf)
	if err != nil {
		return 0, fmt.Errorf("read active MySQL chunks: %w", err)
	}
	defer rows.Close()
	var total int
	batch := make([]activeChunk, 0, 100)
	for rows.Next() {
		var chunk activeChunk
		if err := rows.Scan(&chunk.ID, &chunk.Department, &chunk.Document, &chunk.Version, &chunk.Hash); err != nil {
			return total, err
		}
		batch = append(batch, chunk)
		if len(batch) == cap(batch) {
			if err := matchActiveChunks(ctx, index, name, batch); err != nil {
				return total, err
			}
			total += len(batch)
			batch = batch[:0]
		}
	}
	if err := rows.Err(); err != nil {
		return total, err
	}
	if len(batch) != 0 {
		if err := matchActiveChunks(ctx, index, name, batch); err != nil {
			return total, err
		}
		total += len(batch)
	}
	if total == 0 {
		return 0, fmt.Errorf("release verification requires a non-empty active Campus corpus")
	}
	return total, nil
}

func matchActiveChunks(ctx context.Context, index es.Executor, name string, batch []activeChunk) error {
	ids := make([]string, 0, len(batch))
	for _, chunk := range batch {
		ids = append(ids, chunk.ID)
	}
	body, err := json.Marshal(map[string]any{"ids": ids})
	if err != nil {
		return err
	}
	path := "/" + url.PathEscape(name) + "/_mget?realtime=false&_source_includes=chunk_id,department_id,document_id,version_id,content_hash"
	response, err := index.Do(ctx, es.Request{Method: http.MethodPost, Path: path,
		Body: bytes.NewReader(body), ContentType: "application/json"})
	if err != nil {
		return fmt.Errorf("Campus index reconciliation request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Campus index reconciliation returned HTTP %d", response.StatusCode)
	}
	var result struct {
		Docs []struct {
			ID     string      `json:"_id"`
			Found  bool        `json:"found"`
			Source activeChunk `json:"_source"`
		} `json:"docs"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil || len(result.Docs) != len(batch) {
		return fmt.Errorf("Campus index reconciliation response incomplete")
	}
	for i, doc := range result.Docs {
		if !doc.Found || doc.ID != batch[i].ID || doc.Source != batch[i] {
			return fmt.Errorf("Campus index chunk %s is missing or differs from MySQL", batch[i].ID)
		}
	}
	return nil
}
