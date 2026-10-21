package fact

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	internalmysql "github.com/go-sql-driver/mysql"
	mysqlmigrations "github.com/jiawei-wang-dev/WatchOps-Lite/migrations/mysql"
)

func TestHistoricalValidationWithRealMySQL(t *testing.T) {
	dsn := os.Getenv("WATCHOPS_CAMPUS_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("WATCHOPS_CAMPUS_MYSQL_TEST_DSN is not set; real historical validation test not run")
	}
	configuration, err := internalmysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(configuration.DBName), "test") {
		t.Fatalf("database %q must contain test", configuration.DBName)
	}
	configuration.ParseTime = true
	db, err := sql.Open("mysql", configuration.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := mysqlmigrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	documentID := "doc_hist_" + suffix
	versionID := "ver_hist_" + suffix
	chunkID := "chk_hist_" + suffix
	defer func() {
		_, _ = db.Exec("DELETE FROM campus_chunks WHERE id = ?", chunkID)
		_, _ = db.Exec("DELETE FROM campus_document_versions WHERE id = ?", versionID)
		_, _ = db.Exec("DELETE FROM campus_documents WHERE id = ?", documentID)
	}()
	activated := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	archived := activated.Add(10 * 24 * time.Hour)
	asOf := activated.Add(5 * 24 * time.Hour)
	now := time.Now().UTC()
	_, err = db.ExecContext(ctx, `INSERT INTO campus_documents (id,department_id,title,document_type,source_type,created_at,updated_at) VALUES (?,?,?,?,?,?,?)`, documentID, DepartmentZFXY, "Historical", "txt", "test", now, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO campus_document_versions (id,document_id,version,status,source_filename,source_sha256,effective_at,expires_at,supersedes_version_id,created_at,updated_at,activated_at,archived_at) VALUES (?,?,?,'archived',?,?,?,NULL,NULL,?,?,?,?)`, versionID, documentID, "1.0", "historical.txt", strings.Repeat("a", 64), activated, now, now, activated, archived)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO campus_chunks (id,document_id,version_id,department_id,chunk_index,title,content,section_path,page_start,page_end,content_hash,char_count,metadata,created_at) VALUES (?,?,?,?,0,?,?,JSON_ARRAY(),NULL,NULL,?,10,JSON_OBJECT(),?)`, chunkID, documentID, versionID, DepartmentZFXY, "Historical", "0123456789", strings.Repeat("b", 64), now)
	if err != nil {
		t.Fatal(err)
	}
	store, _ := NewMySQLStore(db)
	scope := ValidationScope{AllowedDepartments: []DepartmentID{DepartmentZFXY}, AsOf: asOf}
	historical, err := store.ValidateHistoricalChunks(ctx, []string{chunkID}, scope)
	if err != nil || historical[chunkID].Version.ID != versionID {
		t.Fatalf("historical=%#v err=%v", historical, err)
	}
	online, err := store.ValidateChunks(ctx, []string{chunkID}, scope)
	if err != nil || len(online) != 0 {
		t.Fatalf("online active-only=%#v err=%v", online, err)
	}
}
