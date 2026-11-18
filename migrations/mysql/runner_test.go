package mysqlmigrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	internalmysql "github.com/go-sql-driver/mysql"
	campusauth "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestListReturnsOrderedCampusMigrations(t *testing.T) {
	migrations, err := List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(migrations) != 12 {
		t.Fatalf("migration count = %d, want 12", len(migrations))
	}
	if migrations[0].Version != "0001_campus_fact_plane.up.sql" ||
		migrations[1].Version != "0002_seed_campus_departments.up.sql" ||
		migrations[2].Version != "0003_campus_auth.up.sql" ||
		migrations[3].Version != "0004_campus_memory.up.sql" ||
		migrations[4].Version != "0005_campus_learning.up.sql" ||
		migrations[5].Version != "0006_campus_release_readiness.up.sql" ||
		migrations[6].Version != "0007_campus_hardening.up.sql" {
		t.Fatalf("migration order = %q, %q, %q, %q, %q, %q, %q", migrations[0].Version, migrations[1].Version,
			migrations[2].Version, migrations[3].Version, migrations[4].Version, migrations[5].Version, migrations[6].Version)
	}
	hardeningSchema := strings.Join(migrations[6].Statements, "\n")
	for _, invariant := range []string{"CREATE TABLE IF NOT EXISTS campus_hitl_cases", "uk_campus_hitl_trace",
		"fk_campus_hitl_trace", "fk_campus_hitl_owner", "fk_campus_hitl_reviewer", "chk_campus_hitl_status"} {
		if !strings.Contains(hardeningSchema, invariant) {
			t.Errorf("hardening migration is missing invariant %s", invariant)
		}
	}
	releaseSchema := strings.Join(migrations[5].Statements, "\n")
	for _, invariant := range []string{"CREATE TABLE IF NOT EXISTS campus_release_candidates",
		"uk_campus_release_candidate_source", "fk_campus_release_candidate_regression",
		"fk_campus_release_candidate_approver"} {
		if !strings.Contains(releaseSchema, invariant) {
			t.Errorf("release migration is missing invariant %s", invariant)
		}
	}
	schema := strings.Join(migrations[0].Statements, "\n")
	for _, table := range []string{
		"campus_departments",
		"campus_documents",
		"campus_document_versions",
		"campus_chunks",
		"campus_document_relations",
		"campus_outbox_events",
	} {
		if !strings.Contains(schema, "CREATE TABLE IF NOT EXISTS "+table) {
			t.Errorf("schema migration is missing table %s", table)
		}
	}
	for _, invariant := range []string{
		"uk_campus_version_document_hash",
		"idx_campus_versions_document_status",
		"idx_campus_chunks_validation",
		"idx_campus_outbox_dispatch",
		"fk_campus_chunks_document_department",
		"fk_campus_chunks_version_document",
	} {
		if !strings.Contains(schema, invariant) {
			t.Errorf("schema migration is missing invariant %s", invariant)
		}
	}
	memorySchema := strings.Join(migrations[3].Statements, "\n")
	for _, invariant := range []string{"CREATE TABLE IF NOT EXISTS campus_memories", "uk_campus_user_memory_key",
		"idx_campus_memory_user_type_time", "idx_campus_memory_scope_type_time", "chk_campus_memories_owner"} {
		if !strings.Contains(memorySchema, invariant) {
			t.Errorf("memory migration is missing invariant %s", invariant)
		}
	}
	authSchema := strings.Join(migrations[2].Statements, "\n")
	for _, invariant := range []string{
		"CREATE TABLE IF NOT EXISTS campus_users",
		"CREATE TABLE IF NOT EXISTS campus_user_department_scopes",
		"uk_campus_users_username",
		"idx_campus_users_status",
		"idx_campus_users_role",
		"PRIMARY KEY (user_id, department_id)",
		"idx_campus_user_scopes_department",
		"fk_campus_user_scopes_department",
	} {
		if !strings.Contains(authSchema, invariant) {
			t.Errorf("auth migration is missing invariant %s", invariant)
		}
	}
	learningSchema := strings.Join(migrations[4].Statements, "\n")
	for _, invariant := range []string{"CREATE TABLE IF NOT EXISTS campus_business_traces",
		"CREATE TABLE IF NOT EXISTS campus_business_trace_events", "CREATE TABLE IF NOT EXISTS campus_feedback",
		"CREATE TABLE IF NOT EXISTS campus_feedback_attributions", "CREATE TABLE IF NOT EXISTS campus_replay_cases",
		"CREATE TABLE IF NOT EXISTS campus_strategy_candidates", "CREATE TABLE IF NOT EXISTS campus_regression_runs",
		"CREATE TABLE IF NOT EXISTS campus_regression_results", "fk_campus_feedback_trace",
		"chk_campus_business_trace_status", "chk_campus_replay_policy"} {
		if !strings.Contains(learningSchema, invariant) {
			t.Errorf("learning migration is missing invariant %s", invariant)
		}
	}
}

func TestDepartmentSeedMatchesFrozenDomain(t *testing.T) {
	migrations, err := List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	seed := strings.Join(migrations[1].Statements, "\n")
	conversion := strings.Join(migrations[8].Statements, "\n")
	for _, department := range fact.FrozenDepartments() {
		name := department.Name
		if department.ID == fact.DepartmentZFXY {
			name = "中法学院"
		}
		legacy := fact.LegacyDepartmentKey(department.ID)
		tuple := fmt.Sprintf("('%s', '%s', '%s'", legacy, name, department.Category)
		if !strings.Contains(seed, tuple) {
			t.Errorf("seed migration is missing %s", tuple)
		}
		pair := fmt.Sprintf("('%s', '%s')", legacy, department.ID)
		if !strings.Contains(conversion, pair) {
			t.Errorf("key migration is missing %s", pair)
		}
	}
}

func TestSplitStatementsIgnoresCommentsAndEmptyParts(t *testing.T) {
	statements := splitStatements("-- comment\nCREATE TABLE one (id INT);\n\n; INSERT INTO one VALUES (1);")
	if len(statements) != 2 || !strings.HasPrefix(statements[0], "CREATE TABLE") || !strings.HasPrefix(statements[1], "INSERT INTO") {
		t.Fatalf("splitStatements() = %#v", statements)
	}
}

func TestApplyFromCleanDatabaseAndRepeat(t *testing.T) {
	dsn := os.Getenv("WATCHOPS_CAMPUS_MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("WATCHOPS_CAMPUS_MYSQL_TEST_DSN is not set; real MySQL migration test not run")
	}
	configuration, err := internalmysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("ParseDSN() error = %v", err)
	}
	if !strings.Contains(strings.ToLower(configuration.DBName), "test") {
		t.Fatalf("integration DSN database %q must contain 'test'", configuration.DBName)
	}
	configuration.ParseTime = true
	db, err := sql.Open("mysql", configuration.FormatDSN())
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("PingContext() error = %v", err)
	}
	resetCampusSchema(t, ctx, db)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		resetCampusSchema(t, cleanupCtx, db)
	})
	if _, err := db.ExecContext(ctx, "CREATE TABLE phase1_legacy_sentinel (id INT PRIMARY KEY)"); err != nil {
		t.Fatalf("create legacy sentinel: %v", err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("first Apply() error = %v", err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("second Apply() error = %v", err)
	}
	var migrationCount, departmentCount, sentinelCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&migrationCount); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM campus_departments").Scan(&departmentCount); err != nil {
		t.Fatalf("count departments: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name = 'phase1_legacy_sentinel'`).Scan(&sentinelCount); err != nil {
		t.Fatalf("count legacy sentinel: %v", err)
	}
	if migrationCount != 12 || departmentCount != len(fact.FrozenDepartments()) || sentinelCount != 1 {
		t.Fatalf("migrations=%d departments=%d sentinel=%d", migrationCount, departmentCount, sentinelCount)
	}
	testCampusForeignKeys(t, ctx, db)
	testFactRepositoryTransactions(t, ctx, db)
	testAuthRepositoryAndPermissionReload(t, ctx, db)
	testRefundProjectionOwnership(t, ctx, db)
}

func testCampusForeignKeys(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	_, err := db.ExecContext(ctx, `
		INSERT INTO campus_documents (
			id, department_id, title, document_type, source_type, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`,
		"phase1_fk_rejected", "department_missing", "Rejected", "regulation", "integration_test",
	)
	var mysqlError *internalmysql.MySQLError
	if !errors.As(err, &mysqlError) || mysqlError.Number != 1452 {
		t.Fatalf("missing department insert error = %v, want MySQL foreign key error 1452", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM campus_documents WHERE id = ?`, "phase1_fk_rejected").Scan(&count); err != nil {
		t.Fatalf("count foreign-key-rejected document: %v", err)
	}
	if count != 0 {
		t.Fatalf("foreign-key-rejected document count = %d, want 0", count)
	}
}

func testAuthRepositoryAndPermissionReload(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	passwordHash, err := campusauth.HashPassword("admin123")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO campus_users (
			id, username, display_name, password_hash, role, status, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))`,
		"phase2_user_jwc", "phase2_jwc_admin", "Phase 2 JWC Admin", passwordHash,
		campusauth.RoleDepartmentAdmin, campusauth.UserActive,
	); err != nil {
		t.Fatalf("insert integration user: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO campus_user_department_scopes (user_id, department_id, created_at)
		VALUES (?, ?, UTC_TIMESTAMP(6))`, "phase2_user_jwc", fact.DepartmentJWC); err != nil {
		t.Fatalf("insert integration scope: %v", err)
	}
	store, err := campusauth.NewMySQLStore(db)
	if err != nil {
		t.Fatalf("NewMySQLStore(auth) error = %v", err)
	}
	tokens, err := campusauth.NewTokenManager("phase-2-integration-secret-with-32-bytes", time.Hour)
	if err != nil {
		t.Fatalf("NewTokenManager() error = %v", err)
	}
	service, err := campusauth.NewService(store, tokens)
	if err != nil {
		t.Fatalf("NewService(auth) error = %v", err)
	}
	login, err := service.Login(ctx, "phase2_jwc_admin", "admin123")
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if !login.Principal.DepartmentScope.Contains(fact.DepartmentJWC) {
		t.Fatal("login principal is missing persisted department scope")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM campus_user_department_scopes WHERE user_id = ?`, "phase2_user_jwc"); err != nil {
		t.Fatalf("revoke integration scope: %v", err)
	}
	principal, err := service.ResolvePrincipal(ctx, login.Token)
	if err != nil {
		t.Fatalf("ResolvePrincipal(after revoke) error = %v", err)
	}
	if principal.DepartmentScope.Contains(fact.DepartmentJWC) {
		t.Fatal("revoked scope survived in an existing token")
	}
	if _, err := db.ExecContext(ctx, `UPDATE campus_users SET status = 'disabled' WHERE id = ?`, "phase2_user_jwc"); err != nil {
		t.Fatalf("disable integration user: %v", err)
	}
	if _, err := service.ResolvePrincipal(ctx, login.Token); !errors.Is(err, campusauth.ErrUserDisabled) {
		t.Fatalf("ResolvePrincipal(disabled) error = %v, want ErrUserDisabled", err)
	}
}

func testFactRepositoryTransactions(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	store, err := fact.NewMySQLStore(db)
	if err != nil {
		t.Fatalf("NewMySQLStore() error = %v", err)
	}
	service, err := fact.NewService(store)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	base := integrationPendingInput("phase1_doc", "phase1_ver_base", "1.0", "", true)
	if err := service.CommitPendingVersion(ctx, base); err != nil {
		t.Fatalf("commit base: %v", err)
	}
	for table, id := range map[string]string{
		"campus_document_versions": base.Version.ID,
		"campus_chunks":            base.Chunks[0].ID,
		"campus_outbox_events":     base.Outbox.ID,
	} {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE id = ?", id).Scan(&count); err != nil {
			t.Fatalf("count committed rows in %s: %v", table, err)
		}
		if count != 1 {
			t.Fatalf("committed row count in %s = %d, want 1", table, count)
		}
	}
	if err := service.ActivateVersion(ctx, base.Version.DocumentID, base.Version.ID); err != nil {
		t.Fatalf("activate base: %v", err)
	}

	future := integrationPendingInput("phase1_doc", "phase1_ver_future", "1.1", base.Version.ID, false)
	futureEffectiveAt := time.Now().UTC().Add(time.Hour)
	future.Version.EffectiveAt = &futureEffectiveAt
	if err := service.CommitPendingVersion(ctx, future); err != nil {
		t.Fatalf("commit future version: %v", err)
	}
	if err := service.ActivateVersion(ctx, future.Version.DocumentID, future.Version.ID); !errors.Is(err, fact.ErrVersionNotEffective) {
		t.Fatalf("activate future version error = %v, want ErrVersionNotEffective", err)
	}
	assertIntegrationActivationState(t, ctx, service, base.Version.ID, future.Version.ID)

	expired := integrationPendingInput("phase1_doc", "phase1_ver_expired", "1.2", base.Version.ID, false)
	expiredAt := time.Now().UTC().Add(-time.Hour)
	expired.Version.ExpiresAt = &expiredAt
	if err := service.CommitPendingVersion(ctx, expired); err != nil {
		t.Fatalf("commit expired version: %v", err)
	}
	if err := service.ActivateVersion(ctx, expired.Version.DocumentID, expired.Version.ID); !errors.Is(err, fact.ErrVersionExpired) {
		t.Fatalf("activate expired version error = %v, want ErrVersionExpired", err)
	}
	assertIntegrationActivationState(t, ctx, service, base.Version.ID, expired.Version.ID)

	rollback := integrationPendingInput("phase1_doc_rollback", "phase1_ver_rollback", "1.0", "", true)
	rollback.Outbox.ID = base.Outbox.ID
	if err := service.CommitPendingVersion(ctx, rollback); err == nil {
		t.Fatal("commit with duplicate outbox ID succeeded")
	}
	for table, id := range map[string]string{
		"campus_documents":         rollback.Version.DocumentID,
		"campus_document_versions": rollback.Version.ID,
		"campus_chunks":            rollback.Chunks[0].ID,
	} {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE id = ?", id).Scan(&count); err != nil {
			t.Fatalf("count rollback rows in %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("rollback left %d row(s) in %s", count, table)
		}
	}

	left := integrationPendingInput("phase1_doc", "phase1_ver_left", "1.3", base.Version.ID, false)
	right := integrationPendingInput("phase1_doc", "phase1_ver_right", "1.4", base.Version.ID, false)
	for _, input := range []fact.PendingVersionInput{left, right} {
		if err := service.CommitPendingVersion(ctx, input); err != nil {
			t.Fatalf("commit %s: %v", input.Version.ID, err)
		}
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	activationContext, cancelActivation := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelActivation()
	var group sync.WaitGroup
	for _, versionID := range []string{left.Version.ID, right.Version.ID} {
		group.Add(1)
		go func(versionID string) {
			defer group.Done()
			<-start
			results <- service.ActivateVersion(activationContext, base.Version.DocumentID, versionID)
		}(versionID)
	}
	close(start)
	group.Wait()
	close(results)
	successes, conflicts := 0, 0
	for result := range results {
		if result == nil {
			successes++
		} else if errors.Is(result, fact.ErrConflict) {
			conflicts++
		} else {
			t.Fatalf("concurrent activation: %v", result)
		}
	}
	var activeCount int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM campus_document_versions
		WHERE document_id = ? AND status = 'active'`, base.Version.DocumentID).Scan(&activeCount); err != nil {
		t.Fatalf("count active versions: %v", err)
	}
	if successes != 1 || conflicts != 1 || activeCount != 1 {
		t.Fatalf("successes=%d conflicts=%d active=%d", successes, conflicts, activeCount)
	}

	validationAsOf := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Microsecond)
	expiredValidation := integrationPendingInput("phase1_doc_validation_expired", "phase1_ver_validation_expired", "1.0", "", true)
	expiresBeforeValidation := validationAsOf.Add(-time.Hour)
	expiredValidation.Version.ExpiresAt = &expiresBeforeValidation
	if err := service.CommitPendingVersion(ctx, expiredValidation); err != nil {
		t.Fatalf("commit validation expired version: %v", err)
	}
	if err := service.ActivateVersion(ctx, expiredValidation.Version.DocumentID, expiredValidation.Version.ID); err != nil {
		t.Fatalf("activate validation expired version: %v", err)
	}

	futureValidation := integrationPendingInput("phase1_doc_validation_future", "phase1_ver_validation_future", "1.0", "", true)
	effectiveAfterValidation := validationAsOf.Add(time.Hour)
	futureValidation.Version.EffectiveAt = &effectiveAfterValidation
	if err := service.CommitPendingVersion(ctx, futureValidation); err != nil {
		t.Fatalf("commit validation future version: %v", err)
	}
	result, err := db.ExecContext(ctx, `
		UPDATE campus_document_versions
		SET status = 'active', activated_at = UTC_TIMESTAMP(6), updated_at = UTC_TIMESTAMP(6)
		WHERE id = ? AND status = 'pending'`, futureValidation.Version.ID)
	if err != nil {
		t.Fatalf("prepare active future validation fixture: %v", err)
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		t.Fatalf("prepare active future validation fixture affected = %d, error = %v", affected, err)
	}

	wrongDepartment := integrationPendingInput("phase1_doc_validation_cwc", "phase1_ver_validation_cwc", "1.0", "", true)
	wrongDepartment.Document.DepartmentID = fact.DepartmentCWC
	wrongDepartment.Chunks[0].DepartmentID = fact.DepartmentCWC
	wrongDepartment.Outbox.Payload = json.RawMessage(fmt.Sprintf(
		`{"schema_version":1,"version_id":%q,"document_id":%q,"department_id":%q,"requested_at":%q}`,
		wrongDepartment.Version.ID,
		wrongDepartment.Version.DocumentID,
		fact.DepartmentCWC,
		wrongDepartment.Outbox.CreatedAt.Format(time.RFC3339Nano),
	))
	if err := service.CommitPendingVersion(ctx, wrongDepartment); err != nil {
		t.Fatalf("commit wrong-department validation version: %v", err)
	}
	if err := service.ActivateVersion(ctx, wrongDepartment.Version.DocumentID, wrongDepartment.Version.ID); err != nil {
		t.Fatalf("activate wrong-department validation version: %v", err)
	}

	validated, err := service.ValidateChunks(ctx, []string{
		base.Chunks[0].ID,
		left.Chunks[0].ID,
		right.Chunks[0].ID,
		expiredValidation.Chunks[0].ID,
		futureValidation.Chunks[0].ID,
		wrongDepartment.Chunks[0].ID,
	}, fact.ValidationScope{AllowedDepartments: []fact.DepartmentID{fact.DepartmentJWC}, AsOf: validationAsOf})
	if err != nil {
		t.Fatalf("ValidateChunks() error = %v", err)
	}
	_, leftIsValid := validated[left.Chunks[0].ID]
	_, rightIsValid := validated[right.Chunks[0].ID]
	if len(validated) != 1 || leftIsValid == rightIsValid {
		t.Fatalf("validated chunks = %#v, want only the current JWC chunk", validated)
	}
}

func assertIntegrationActivationState(t *testing.T, ctx context.Context, service *fact.Service, activeID, pendingID string) {
	t.Helper()
	active, err := service.GetVersion(ctx, activeID)
	if err != nil {
		t.Fatalf("get active version: %v", err)
	}
	pending, err := service.GetVersion(ctx, pendingID)
	if err != nil {
		t.Fatalf("get pending version: %v", err)
	}
	if active.Status != fact.VersionActive || active.ArchivedAt != nil {
		t.Fatalf("current version status = %s, archived_at = %v; want active and unarchived", active.Status, active.ArchivedAt)
	}
	if pending.Status != fact.VersionPending || pending.ActivatedAt != nil {
		t.Fatalf("target version status = %s, activated_at = %v; want pending and unactivated", pending.Status, pending.ActivatedAt)
	}
}

func integrationPendingInput(documentID, versionID, label, supersedes string, includeDocument bool) fact.PendingVersionInput {
	now := time.Now().UTC().Truncate(time.Microsecond)
	content := "integration fact for " + versionID
	contentHash := sha256.Sum256([]byte(content))
	sourceHash := sha256.Sum256([]byte("integration source for " + versionID))
	input := fact.PendingVersionInput{
		Version: fact.DocumentVersion{
			ID: versionID, DocumentID: documentID, Version: label, Status: fact.VersionPending,
			SourceFilename: versionID + ".docx", SourceSHA256: hex.EncodeToString(sourceHash[:]),
			SupersedesVersionID: supersedes, CreatedAt: now, UpdatedAt: now,
		},
		Chunks: []fact.Chunk{{
			ID: "chunk_" + versionID, DocumentID: documentID, VersionID: versionID,
			DepartmentID: fact.DepartmentJWC, ChunkIndex: 0, Title: "Integration",
			Content: content, SectionPath: []string{"Integration"}, ContentHash: hex.EncodeToString(contentHash[:]),
			CharCount: len([]rune(content)), Metadata: map[string]any{"test": true}, CreatedAt: now,
		}},
		Outbox: fact.OutboxEvent{
			ID: "event_" + versionID, AggregateType: fact.OutboxAggregateDocumentVersion, AggregateID: versionID,
			EventType: fact.OutboxEventDocumentVersionIndexRequested,
			Payload: json.RawMessage(fmt.Sprintf(
				`{"schema_version":1,"version_id":%q,"document_id":%q,"department_id":%q,"requested_at":%q}`,
				versionID, documentID, fact.DepartmentJWC, now.Format(time.RFC3339Nano),
			)),
			Status: fact.OutboxPending, CreatedAt: now, AvailableAt: now,
		},
	}
	if includeDocument {
		input.Document = &fact.Document{
			ID: documentID, DepartmentID: fact.DepartmentJWC, Title: "Integration Policy",
			DocumentType: "regulation", SourceType: "integration_test", CreatedAt: now, UpdatedAt: now,
		}
	}
	return input
}

func resetCampusSchema(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	statements := []string{
		"DROP TABLE IF EXISTS campus_learning_notes",
		"DROP TABLE IF EXISTS campus_hitl_cases",
		"DROP TABLE IF EXISTS campus_release_candidates",
		"DROP TABLE IF EXISTS campus_regression_results",
		"DROP TABLE IF EXISTS campus_regression_jobs",
		"DROP TABLE IF EXISTS campus_regression_runs",
		"DROP TABLE IF EXISTS campus_strategy_candidates",
		"DROP TABLE IF EXISTS campus_replay_cases",
		"DROP TABLE IF EXISTS campus_feedback_attributions",
		"DROP TABLE IF EXISTS campus_feedback",
		"DROP TABLE IF EXISTS campus_business_trace_events",
		"DROP TABLE IF EXISTS campus_business_traces",
		"DROP TABLE IF EXISTS campus_memories",
		"DROP TABLE IF EXISTS campus_user_department_scopes",
		"DROP TABLE IF EXISTS campus_refund_status_projection",
		"DROP TABLE IF EXISTS campus_users",
		"DROP TABLE IF EXISTS campus_document_relations",
		"DROP TABLE IF EXISTS campus_chunks",
		"DROP TABLE IF EXISTS campus_outbox_events",
		"DROP TABLE IF EXISTS campus_document_versions",
		"DROP TABLE IF EXISTS campus_documents",
		"DROP TABLE IF EXISTS campus_departments",
		"DROP TABLE IF EXISTS schema_migrations",
		"DROP TABLE IF EXISTS phase1_legacy_sentinel",
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("reset schema with %q: %v", statement, err)
		}
	}
}

func testRefundProjectionOwnership(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	if _, err := db.ExecContext(ctx, `INSERT INTO campus_users
		(id, username, display_name, password_hash, role, status, created_at, updated_at)
		VALUES ('refund-owner','refund-owner','owner','fixture','student','active',NOW(),NOW()),
		       ('refund-other','refund-other','other','fixture','student','active',NOW(),NOW())`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO campus_refund_status_projection (user_id,status) VALUES ('refund-owner','paid')"); err != nil {
		t.Fatal(err)
	}
	reader := department.MySQLRefundStatusReader{DB: db}
	for owner, want := range map[string]string{"refund-owner": "paid", "refund-other": "not_found"} {
		if status, err := reader.LatestRefundStatus(ctx, owner); err != nil || status != want {
			t.Fatalf("owner=%q status=%q err=%v", owner, status, err)
		}
	}
	if _, err := db.ExecContext(ctx, "UPDATE campus_users SET status='disabled' WHERE id='refund-owner'"); err != nil {
		t.Fatal(err)
	}
	if status, err := reader.LatestRefundStatus(ctx, "refund-owner"); err != nil || status != "not_found" {
		t.Fatalf("disabled status=%q err=%v", status, err)
	}
}
