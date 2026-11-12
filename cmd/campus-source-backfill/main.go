package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/sourceinfo"
)

func main() {
	dir := flag.String("dir", "testdata/monash-preview-en", "directory containing the original Markdown files")
	apply := flag.Bool("apply", false, "commit metadata updates to the local preview database")
	flag.Parse()
	if err := run(*dir, *apply); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dir string, apply bool) error {
	cfg, err := mysql.ParseDSN(os.Getenv("WATCHOPS_MYSQL_DSN"))
	if err != nil || cfg.Net != "tcp" || cfg.Addr != "127.0.0.1:3306" || cfg.DBName != "watchops_monashmate_preview_test" {
		return fmt.Errorf("local MonashMate preview database DSN required")
	}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var docs, chunks int
	var changed int64
	for _, file := range files {
		name := file.Name()
		if !file.Type().IsRegular() || filepath.Ext(name) != ".md" || name == "README.md" {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		info := sourceinfo.Read(string(body))
		if info.URL == "" {
			return fmt.Errorf("%s has no official source URL", name)
		}
		var id string
		hash := fmt.Sprintf("%x", sha256.Sum256(body))
		if err := tx.QueryRowContext(ctx, `SELECT id FROM campus_document_versions
			WHERE source_filename=? AND source_sha256=? AND status='active' FOR UPDATE`, name, hash).Scan(&id); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM campus_chunks WHERE version_id=?`, id).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return fmt.Errorf("%s has no chunks", name)
		}
		docs++
		chunks += count
		if !apply {
			continue
		}
		result, err := tx.ExecContext(ctx, `UPDATE campus_chunks
			SET metadata=JSON_SET(COALESCE(metadata, JSON_OBJECT()), '$.source_url', ?, '$.authority', 'monash_public_reference')
			WHERE version_id=? AND JSON_EXTRACT(metadata, '$.source_url') IS NULL`, info.URL, id)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		changed += n
	}
	if apply {
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	fmt.Printf("matched_documents=%d matched_chunks=%d updated_chunks=%d\n", docs, chunks, changed)
	return nil
}
