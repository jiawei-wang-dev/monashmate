package memory

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	mysqlmigrations "github.com/jiawei-wang-dev/WatchOps-Lite/migrations/mysql"
)

func TestMySQLMemoryIsolationOrderingAndLimits(t *testing.T) {
	dsn := os.Getenv("WATCHOPS_CAMPUS_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("WATCHOPS_CAMPUS_MYSQL_TEST_DSN is not set; real MySQL memory test not run")
	}
	configuration, err := mysqldriver.ParseDSN(dsn)
	if err != nil || !strings.Contains(strings.ToLower(configuration.DBName), "test") {
		t.Fatalf("test DSN required: %v", err)
	}
	configuration.ParseTime = true
	db, err := sql.Open("mysql", configuration.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if err := mysqlmigrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	users := []string{"phase7-user-a-" + suffix, "phase7-user-b-" + suffix}
	for _, user := range users {
		if _, err := db.ExecContext(ctx, `INSERT INTO campus_users (id, username, display_name, password_hash, role, status, created_at, updated_at)
			VALUES (?, ?, ?, 'integration-hash', 'student', 'active', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`, user, user, user); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM campus_memories WHERE user_id IN (?, ?) OR id LIKE ?`, users[0], users[1], "phase7-%-"+suffix)
		_, _ = db.ExecContext(context.Background(), `DELETE FROM campus_chunks WHERE id = ?`, "phase7-stale-chunk-"+suffix)
		_, _ = db.ExecContext(context.Background(), `DELETE FROM campus_document_versions WHERE id = ?`, "phase7-stale-version-"+suffix)
		_, _ = db.ExecContext(context.Background(), `DELETE FROM campus_documents WHERE id = ?`, "phase7-stale-doc-"+suffix)
		_, _ = db.ExecContext(context.Background(), `DELETE FROM campus_users WHERE id IN (?, ?)`, users[0], users[1])
	})
	store, _ := NewMySQLStore(db)
	factStore, _ := fact.NewMySQLStore(db)
	factService, _ := fact.NewService(factStore)
	service, _ := NewService(store, factService, Limits{Episodic: 2, User: 2, Organization: 4, MaxItemRunes: 500})
	now := time.Now().UTC().Truncate(time.Microsecond)
	principalA := auth.Principal{UserID: users[0], Role: auth.RoleStudent,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentZFXY})}
	principalB := auth.Principal{UserID: users[1], Role: auth.RoleStudent,
		DepartmentScope: auth.NewDepartmentScope(false, []fact.DepartmentID{fact.DepartmentHQAQ})}
	for index := 0; index < 3; index++ {
		occurred := now.Add(time.Duration(index) * time.Minute)
		value := Record{ID: fmt.Sprintf("phase7-episode-%d-%s", index, suffix), UserID: users[0], Content: fmt.Sprintf("episode-%d", index),
			OccurredAt: &occurred, Importance: .5, Provenance: Provenance{Type: ProvenanceSession}, CreatedAt: occurred, UpdatedAt: occurred}
		if err := service.AppendEpisodic(ctx, principalA, value); err != nil {
			t.Fatal(err)
		}
	}
	userMemory := Record{ID: "phase7-user-memory-" + suffix, UserID: users[0], Key: "language", Content: "Chinese",
		Importance: .8, Provenance: Provenance{Type: ProvenanceExplicitUser}, CreatedAt: now, UpdatedAt: now}
	if err := service.PutUserMemory(ctx, principalA, userMemory); err != nil {
		t.Fatal(err)
	}
	system := auth.Principal{UserID: "system", Role: auth.RoleSystemAdmin, IsSystemAdmin: true,
		DepartmentScope: auth.NewDepartmentScope(true, nil)}
	for _, value := range []Record{
		{ID: "phase7-global-" + suffix, Scope: ScopeGlobal, Content: "global background", Importance: .4,
			Provenance: Provenance{Type: ProvenanceOrganization}, CreatedAt: now, UpdatedAt: now},
		{ID: "phase7-zfxy-" + suffix, Scope: ScopeDepartment, DepartmentID: fact.DepartmentZFXY, Content: "zfxy background", Importance: .4,
			Provenance: Provenance{Type: ProvenanceOrganization}, CreatedAt: now, UpdatedAt: now},
		{ID: "phase7-hqaq-" + suffix, Scope: ScopeDepartment, DepartmentID: fact.DepartmentHQAQ, Content: "hqaq background", Importance: .4,
			Provenance: Provenance{Type: ProvenanceOrganization}, CreatedAt: now, UpdatedAt: now},
	} {
		if err := service.PutOrganizationMemory(ctx, system, value); err != nil {
			t.Fatal(err)
		}
	}
	staleDocument, staleVersion, staleChunk := "phase7-stale-doc-"+suffix, "phase7-stale-version-"+suffix, "phase7-stale-chunk-"+suffix
	if _, err := db.ExecContext(ctx, `INSERT INTO campus_documents
		(id, department_id, title, document_type, source_type, created_at, updated_at)
		VALUES (?, ?, 'Old Policy', 'policy', 'integration_test', ?, ?)`, staleDocument, fact.DepartmentZFXY, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO campus_document_versions
		(id, document_id, version, status, source_filename, source_sha256, created_at, updated_at, archived_at)
		VALUES (?, ?, '1', 'archived', 'old.pdf', ?, ?, ?, ?)`, staleVersion, staleDocument, strings.Repeat("a", 64), now, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO campus_chunks
		(id, document_id, version_id, department_id, chunk_index, title, content, section_path, content_hash, char_count, metadata, created_at)
		VALUES (?, ?, ?, ?, 0, 'Old', 'old deadline', JSON_ARRAY(), ?, 12, JSON_OBJECT(), ?)`,
		staleChunk, staleDocument, staleVersion, fact.DepartmentZFXY, strings.Repeat("b", 64), now); err != nil {
		t.Fatal(err)
	}
	if err := service.PutOrganizationMemory(ctx, system, Record{ID: "phase7-stale-org-" + suffix, Scope: ScopeDepartment,
		DepartmentID: fact.DepartmentZFXY, Content: "stale derived policy", Importance: .9,
		Provenance: Provenance{Type: ProvenanceDocumentDerived, SourceRefs: SourceRefs{DocumentID: staleDocument, VersionID: staleVersion, ChunkID: staleChunk}},
		CreatedAt:  now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	candidates, err := service.Query(ctx, principalA, Query{AllowedDepartments: []fact.DepartmentID{fact.DepartmentZFXY}, AsOf: now,
		EpisodicLimit: 2, UserLimit: 2, OrganizationLimit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if countType(candidates, TypeEpisodic) != 2 || candidates[0].Content != "episode-2" || containsContent(candidates, "hqaq background") {
		t.Fatalf("isolation/order/limit failed: %#v", candidates)
	}
	if candidate := findContent(candidates, "stale derived policy"); candidate == nil || !candidate.Stale || candidate.Valid {
		t.Fatalf("archived document-derived memory was not marked stale: %#v", candidates)
	}
	other, err := service.Query(ctx, principalB, Query{AllowedDepartments: []fact.DepartmentID{fact.DepartmentHQAQ}, AsOf: now})
	if err != nil || containsContent(other, "Chinese") || containsContent(other, "zfxy background") {
		t.Fatalf("cross-user/department isolation failed: %#v, %v", other, err)
	}
}

func countType(values []Candidate, kind Type) int {
	count := 0
	for _, value := range values {
		if value.Type == kind {
			count++
		}
	}
	return count
}

func containsContent(values []Candidate, expected string) bool {
	for _, value := range values {
		if value.Content == expected {
			return true
		}
	}
	return false
}

func findContent(values []Candidate, expected string) *Candidate {
	for index := range values {
		if values[index].Content == expected {
			return &values[index]
		}
	}
	return nil
}
