package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/sourceinfo"
)

func reviewActive(maxAge int) error {
	if maxAge < 1 {
		return fmt.Errorf("max-age-days must be positive")
	}
	dsn := os.Getenv("WATCHOPS_MYSQL_DSN")
	if dsn == "" {
		return fmt.Errorf("WATCHOPS_MYSQL_DSN is required")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return fmt.Errorf("invalid MySQL DSN")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	now := time.Now().UTC()
	rows, err := db.QueryContext(ctx, `SELECT d.id,v.id,d.department_id,
		COALESCE(MAX(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(c.metadata,'$.source_url')), 'null')), ''),
		COALESCE(MAX(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(c.metadata,'$.reviewed_at')), 'null')), '')
		FROM campus_documents d JOIN campus_document_versions v ON v.document_id=d.id
		LEFT JOIN campus_chunks c ON c.version_id=v.id
		WHERE v.status='active' AND (v.effective_at IS NULL OR v.effective_at<=?)
		AND (v.expires_at IS NULL OR v.expires_at>?)
		GROUP BY d.id,v.id,d.department_id ORDER BY d.department_id,d.id,v.id`, now, now)
	if err != nil {
		return fmt.Errorf("read active Campus source metadata: %w", err)
	}
	defer rows.Close()
	fmt.Println("document_id\tversion_id\tdepartment\tstatus\treviewed_at\tsource_url")
	for rows.Next() {
		var document, version, department string
		var info sourceinfo.Info
		if err := rows.Scan(&document, &version, &department, &info.URL, &info.ReviewedAt); err != nil {
			return err
		}
		fmt.Printf("%s\t%s\t%s\t%s\t%q\t%q\n", document, version, department, info.ReviewStatus(now, maxAge),
			info.ReviewedAt, sourceinfo.MonashURL(info.URL))
	}
	return rows.Err()
}
