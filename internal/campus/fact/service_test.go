package fact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCommitPendingVersionCommitsDocumentChunksAndOutboxAtomically(t *testing.T) {
	store := newMemoryStore()
	service := newTestService(t, store)
	input := pendingInput("doc_atomic", "ver_atomic", "1.0", DepartmentJWC, "", true)

	if err := service.CommitPendingVersion(context.Background(), input); err != nil {
		t.Fatalf("CommitPendingVersion() error = %v", err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if _, ok := store.documents[input.Version.DocumentID]; !ok {
		t.Fatal("document was not committed")
	}
	if _, ok := store.versions[input.Version.ID]; !ok {
		t.Fatal("version was not committed")
	}
	if _, ok := store.chunks[input.Chunks[0].ID]; !ok {
		t.Fatal("chunk was not committed")
	}
	if _, ok := store.outbox[input.Outbox.ID]; !ok {
		t.Fatal("outbox event was not committed")
	}
}

func TestCommitPendingVersionRollsBackOnChunkOrOutboxFailure(t *testing.T) {
	for _, failure := range []string{"chunks", "outbox"} {
		t.Run(failure, func(t *testing.T) {
			store := newMemoryStore()
			store.failStep = failure
			service := newTestService(t, store)
			input := pendingInput("doc_rollback_"+failure, "ver_rollback_"+failure, "1.0", DepartmentJWC, "", true)
			if err := service.CommitPendingVersion(context.Background(), input); err == nil {
				t.Fatal("CommitPendingVersion() error = nil")
			}
			store.mu.Lock()
			defer store.mu.Unlock()
			if len(store.documents) != 0 || len(store.versions) != 0 || len(store.chunks) != 0 || len(store.outbox) != 0 {
				t.Fatalf("partial transaction state: documents=%d versions=%d chunks=%d outbox=%d", len(store.documents), len(store.versions), len(store.chunks), len(store.outbox))
			}
		})
	}
}

func TestActivationArchivesOldVersionAndRejectsDuplicateSource(t *testing.T) {
	store := newMemoryStore()
	service := newTestService(t, store)
	first := pendingInput("doc_versions", "ver_1", "1.0", DepartmentJWC, "", true)
	if err := service.CommitPendingVersion(context.Background(), first); err != nil {
		t.Fatalf("commit first version: %v", err)
	}
	if err := service.ActivateVersion(context.Background(), first.Version.DocumentID, first.Version.ID); err != nil {
		t.Fatalf("activate first version: %v", err)
	}

	duplicate := pendingInput("doc_versions", "ver_duplicate", "1.1", DepartmentJWC, first.Version.ID, false)
	duplicate.Version.SourceSHA256 = first.Version.SourceSHA256
	if err := service.CommitPendingVersion(context.Background(), duplicate); !errors.Is(err, ErrDuplicateSourceHash) {
		t.Fatalf("duplicate error = %v, want ErrDuplicateSourceHash", err)
	}

	second := pendingInput("doc_versions", "ver_2", "1.1", DepartmentJWC, first.Version.ID, false)
	if err := service.CommitPendingVersion(context.Background(), second); err != nil {
		t.Fatalf("commit second version: %v", err)
	}
	pendingVersion, err := service.GetVersion(context.Background(), second.Version.ID)
	if err != nil || pendingVersion.Status != VersionPending {
		t.Fatalf("new version = %#v, error = %v; want pending", pendingVersion, err)
	}
	if _, err := service.GetVersion(context.Background(), first.Version.ID); err != nil {
		t.Fatalf("old version was removed: %v", err)
	}
	if err := service.ActivateVersion(context.Background(), second.Version.DocumentID, second.Version.ID); err != nil {
		t.Fatalf("activate second version: %v", err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.versions[first.Version.ID].Status != VersionArchived || store.versions[second.Version.ID].Status != VersionActive {
		t.Fatalf("version statuses = %s, %s", store.versions[first.Version.ID].Status, store.versions[second.Version.ID].Status)
	}
	if store.versions[second.Version.ID].SupersedesVersionID != first.Version.ID {
		t.Fatalf("supersedes = %q, want %q", store.versions[second.Version.ID].SupersedesVersionID, first.Version.ID)
	}
}

func TestCheckDuplicateSourceUsesFactPlaneSemantics(t *testing.T) {
	store := newMemoryStore()
	service := newTestService(t, store)
	input := pendingInput("doc_duplicate_check", "ver_duplicate_check", "1.0", DepartmentJWC, "", true)
	mustCommit(t, service, input)
	if err := service.CheckDuplicateSource(context.Background(), input.Version.DocumentID, input.Version.SourceSHA256); !errors.Is(err, ErrDuplicateSourceHash) {
		t.Fatalf("CheckDuplicateSource() error = %v", err)
	}
	otherHash := sha256.Sum256([]byte("different source"))
	if err := service.CheckDuplicateSource(context.Background(), input.Version.DocumentID, hex.EncodeToString(otherHash[:])); err != nil {
		t.Fatalf("CheckDuplicateSource(different) error = %v", err)
	}
}

func TestActivateVersionRejectsUnavailableTargetWithoutArchivingCurrent(t *testing.T) {
	activationTime := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		configure func(*DocumentVersion)
		wantError error
	}{
		{
			name: "future effective",
			configure: func(version *DocumentVersion) {
				effectiveAt := activationTime.Add(time.Nanosecond)
				version.EffectiveAt = &effectiveAt
			},
			wantError: ErrVersionNotEffective,
		},
		{
			name: "expiry equals activation time",
			configure: func(version *DocumentVersion) {
				expiresAt := activationTime
				version.ExpiresAt = &expiresAt
			},
			wantError: ErrVersionExpired,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := newMemoryStore()
			service := newTestService(t, store)
			base := pendingInput("doc_activation_reject", "ver_activation_base", "1.0", DepartmentJWC, "", true)
			mustCommitAndActivate(t, service, base)
			target := pendingInput("doc_activation_reject", "ver_activation_target", "1.1", DepartmentJWC, base.Version.ID, false)
			test.configure(&target.Version)
			mustCommit(t, service, target)

			err := service.ActivateVersion(context.Background(), target.Version.DocumentID, target.Version.ID)
			if !errors.Is(err, test.wantError) {
				t.Fatalf("ActivateVersion() error = %v, want %v", err, test.wantError)
			}

			oldVersion, err := service.GetVersion(context.Background(), base.Version.ID)
			if err != nil {
				t.Fatalf("GetVersion(old) error = %v", err)
			}
			pendingVersion, err := service.GetVersion(context.Background(), target.Version.ID)
			if err != nil {
				t.Fatalf("GetVersion(target) error = %v", err)
			}
			if oldVersion.Status != VersionActive || oldVersion.ArchivedAt != nil {
				t.Fatalf("old version status = %s, archived_at = %v; want active and unarchived", oldVersion.Status, oldVersion.ArchivedAt)
			}
			if pendingVersion.Status != VersionPending || pendingVersion.ActivatedAt != nil {
				t.Fatalf("target status = %s, activated_at = %v; want pending and unactivated", pendingVersion.Status, pendingVersion.ActivatedAt)
			}
		})
	}
}

func TestActivateVersionAllowsEffectiveAndExpiryBoundaries(t *testing.T) {
	activationTime := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		configure func(*DocumentVersion)
	}{
		{
			name: "effective time equals activation time",
			configure: func(version *DocumentVersion) {
				effectiveAt := activationTime
				version.EffectiveAt = &effectiveAt
			},
		},
		{
			name: "expiry is after activation time",
			configure: func(version *DocumentVersion) {
				expiresAt := activationTime.Add(time.Nanosecond)
				version.ExpiresAt = &expiresAt
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := newMemoryStore()
			service := newTestService(t, store)
			base := pendingInput("doc_activation_allow", "ver_activation_base", "1.0", DepartmentJWC, "", true)
			mustCommitAndActivate(t, service, base)
			target := pendingInput("doc_activation_allow", "ver_activation_target", "1.1", DepartmentJWC, base.Version.ID, false)
			test.configure(&target.Version)
			mustCommit(t, service, target)

			if err := service.ActivateVersion(context.Background(), target.Version.DocumentID, target.Version.ID); err != nil {
				t.Fatalf("ActivateVersion() error = %v", err)
			}

			oldVersion, err := service.GetVersion(context.Background(), base.Version.ID)
			if err != nil {
				t.Fatalf("GetVersion(old) error = %v", err)
			}
			activeVersion, err := service.GetVersion(context.Background(), target.Version.ID)
			if err != nil {
				t.Fatalf("GetVersion(target) error = %v", err)
			}
			if oldVersion.Status != VersionArchived || activeVersion.Status != VersionActive {
				t.Fatalf("version statuses = %s, %s; want archived, active", oldVersion.Status, activeVersion.Status)
			}
		})
	}
}

func TestConcurrentActivationLeavesAtMostOneActiveVersion(t *testing.T) {
	store := newMemoryStore()
	service := newTestService(t, store)
	first := pendingInput("doc_concurrent", "ver_base", "1.0", DepartmentJWC, "", true)
	mustCommitAndActivate(t, service, first)
	left := pendingInput("doc_concurrent", "ver_left", "1.1", DepartmentJWC, first.Version.ID, false)
	right := pendingInput("doc_concurrent", "ver_right", "1.2", DepartmentJWC, first.Version.ID, false)
	if err := service.CommitPendingVersion(context.Background(), left); err != nil {
		t.Fatalf("commit left: %v", err)
	}
	if err := service.CommitPendingVersion(context.Background(), right); err != nil {
		t.Fatalf("commit right: %v", err)
	}

	start := make(chan struct{})
	errorsByCall := make(chan error, 2)
	var group sync.WaitGroup
	for _, versionID := range []string{left.Version.ID, right.Version.ID} {
		group.Add(1)
		go func(versionID string) {
			defer group.Done()
			<-start
			errorsByCall <- service.ActivateVersion(context.Background(), first.Version.DocumentID, versionID)
		}(versionID)
	}
	close(start)
	group.Wait()
	close(errorsByCall)

	successes := 0
	conflicts := 0
	for err := range errorsByCall {
		if err == nil {
			successes++
		} else if errors.Is(err, ErrConflict) {
			conflicts++
		} else {
			t.Fatalf("activation error = %v", err)
		}
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	active := 0
	for _, version := range store.versions {
		if version.DocumentID == first.Version.DocumentID && version.Status == VersionActive {
			active++
		}
	}
	if successes != 1 || conflicts != 1 || active != 1 {
		t.Fatalf("successes=%d conflicts=%d active=%d", successes, conflicts, active)
	}
}

func TestBatchFactValidationAppliesStatusScopeAndTimeRules(t *testing.T) {
	store := newMemoryStore()
	service := newTestService(t, store)
	asOf := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)

	active := pendingInput("doc_active", "ver_active", "1.0", DepartmentJWC, "", true)
	mustCommitAndActivate(t, service, active)
	pending := pendingInput("doc_pending", "ver_pending", "1.0", DepartmentJWC, "", true)
	mustCommit(t, service, pending)
	failed := pendingInput("doc_failed_validation", "ver_failed_validation", "1.0", DepartmentJWC, "", true)
	mustCommit(t, service, failed)
	if err := service.FailPendingVersion(context.Background(), failed.Version.DocumentID, failed.Version.ID); err != nil {
		t.Fatalf("fail version: %v", err)
	}
	expired := pendingInput("doc_expired", "ver_expired", "1.0", DepartmentJWC, "", true)
	expiredAt := asOf
	expired.Version.ExpiresAt = &expiredAt
	service.now = func() time.Time { return asOf.Add(-time.Hour) }
	mustCommitAndActivate(t, service, expired)
	future := pendingInput("doc_future", "ver_future", "1.0", DepartmentJWC, "", true)
	effectiveAt := asOf.Add(time.Hour)
	future.Version.EffectiveAt = &effectiveAt
	service.now = func() time.Time { return effectiveAt }
	mustCommitAndActivate(t, service, future)
	service.now = func() time.Time { return asOf }
	wrongDepartment := pendingInput("doc_finance", "ver_finance", "1.0", DepartmentCWC, "", true)
	mustCommitAndActivate(t, service, wrongDepartment)
	archived := pendingInput("doc_history", "ver_history_1", "1.0", DepartmentJWC, "", true)
	mustCommitAndActivate(t, service, archived)
	current := pendingInput("doc_history", "ver_history_2", "1.1", DepartmentJWC, archived.Version.ID, false)
	mustCommitAndActivate(t, service, current)

	chunkIDs := []string{
		active.Chunks[0].ID,
		pending.Chunks[0].ID,
		failed.Chunks[0].ID,
		expired.Chunks[0].ID,
		future.Chunks[0].ID,
		wrongDepartment.Chunks[0].ID,
		archived.Chunks[0].ID,
		current.Chunks[0].ID,
		"chk_missing",
	}
	validated, err := service.ValidateChunks(context.Background(), chunkIDs, ValidationScope{
		AllowedDepartments: []DepartmentID{DepartmentJWC},
		AsOf:               asOf,
	})
	if err != nil {
		t.Fatalf("ValidateChunks() error = %v", err)
	}
	if len(validated) != 2 {
		t.Fatalf("validated = %#v, want exactly active and current chunks", validated)
	}
	for _, expected := range []string{active.Chunks[0].ID, current.Chunks[0].ID} {
		if _, ok := validated[expected]; !ok {
			t.Errorf("validated chunks missing %q", expected)
		}
	}
}

func TestCommitPendingVersionRejectsDepartmentMismatch(t *testing.T) {
	store := newMemoryStore()
	service := newTestService(t, store)
	input := pendingInput("doc_scope", "ver_scope", "1.0", DepartmentJWC, "", true)
	input.Chunks[0].DepartmentID = DepartmentCWC
	if err := service.CommitPendingVersion(context.Background(), input); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("CommitPendingVersion() error = %v, want ErrInvalidArgument", err)
	}
}

func TestFailPendingVersionAndRejectArchivedReactivation(t *testing.T) {
	store := newMemoryStore()
	service := newTestService(t, store)
	failed := pendingInput("doc_failed", "ver_failed", "1.0", DepartmentJWC, "", true)
	mustCommit(t, service, failed)
	if err := service.FailPendingVersion(context.Background(), failed.Version.DocumentID, failed.Version.ID); err != nil {
		t.Fatalf("FailPendingVersion() error = %v", err)
	}
	if err := service.ActivateVersion(context.Background(), failed.Version.DocumentID, failed.Version.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("ActivateVersion(failed) error = %v, want ErrConflict", err)
	}
}

func TestBuildValidateChunksQueryUsesOneBatchStatement(t *testing.T) {
	asOf := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
	statement, arguments := buildValidateChunksQuery(
		[]string{"chunk_1", "chunk_2", "chunk_3"},
		ValidationScope{AllowedDepartments: []DepartmentID{DepartmentJWC, DepartmentCWC}, AsOf: asOf},
	)
	for _, required := range []string{
		"FROM campus_chunks c",
		"JOIN campus_document_versions v",
		"JOIN campus_documents d",
		"JOIN campus_departments dep",
		"c.id IN (?,?,?)",
		"c.department_id IN (?,?)",
		"v.status = ?",
		"(v.effective_at IS NULL OR v.effective_at <= ?)",
		"(v.expires_at IS NULL OR v.expires_at > ?)",
	} {
		if !containsSQL(statement, required) {
			t.Errorf("query missing %q:\n%s", required, statement)
		}
	}
	if len(arguments) != 8 {
		t.Fatalf("arguments = %d, want 8", len(arguments))
	}
}

func containsSQL(statement, fragment string) bool {
	normalize := func(value string) string { return strings.Join(strings.Fields(value), " ") }
	return strings.Contains(normalize(statement), normalize(fragment))
}

func newTestService(t *testing.T, store Store) *Service {
	t.Helper()
	service, err := NewService(store)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	service.now = func() time.Time { return time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC) }
	return service
}

func pendingInput(
	documentID string,
	versionID string,
	label string,
	departmentID DepartmentID,
	supersedes string,
	includeDocument bool,
) PendingVersionInput {
	now := time.Date(2026, 10, 19, 1, 2, 3, 0, time.UTC)
	content := "authoritative content for " + versionID
	contentDigest := sha256.Sum256([]byte(content))
	sourceDigest := sha256.Sum256([]byte("source for " + versionID))
	input := PendingVersionInput{
		Version: DocumentVersion{
			ID: versionID, DocumentID: documentID, Version: label, Status: VersionPending,
			SourceFilename: versionID + ".docx", SourceSHA256: hex.EncodeToString(sourceDigest[:]),
			SupersedesVersionID: supersedes, CreatedAt: now, UpdatedAt: now,
		},
		Chunks: []Chunk{{
			ID: "chk_" + versionID, DocumentID: documentID, VersionID: versionID,
			DepartmentID: departmentID, ChunkIndex: 0, Title: "Policy", Content: content,
			SectionPath: []string{"Policy"}, ContentHash: hex.EncodeToString(contentDigest[:]),
			CharCount: len([]rune(content)), Metadata: map[string]any{"source": "test"}, CreatedAt: now,
		}},
		Outbox: OutboxEvent{
			ID: "evt_" + versionID, AggregateType: OutboxAggregateDocumentVersion, AggregateID: versionID,
			EventType: OutboxEventDocumentVersionIndexRequested,
			Payload: json.RawMessage(fmt.Sprintf(
				`{"schema_version":1,"version_id":%q,"document_id":%q,"department_id":%q,"requested_at":%q}`,
				versionID, documentID, departmentID, now.Format(time.RFC3339Nano),
			)),
			Status: OutboxPending, CreatedAt: now, AvailableAt: now,
		},
	}
	if includeDocument {
		input.Document = &Document{
			ID: documentID, DepartmentID: departmentID, Title: "Policy " + documentID,
			DocumentType: "regulation", SourceType: "upload", CreatedAt: now, UpdatedAt: now,
		}
	}
	return input
}

func mustCommit(t *testing.T, service *Service, input PendingVersionInput) {
	t.Helper()
	if err := service.CommitPendingVersion(context.Background(), input); err != nil {
		t.Fatalf("CommitPendingVersion(%s) error = %v", input.Version.ID, err)
	}
}

func mustCommitAndActivate(t *testing.T, service *Service, input PendingVersionInput) {
	t.Helper()
	mustCommit(t, service, input)
	if err := service.ActivateVersion(context.Background(), input.Version.DocumentID, input.Version.ID); err != nil {
		t.Fatalf("ActivateVersion(%s) error = %v", input.Version.ID, err)
	}
}

type memoryStore struct {
	mu          sync.Mutex
	departments map[DepartmentID]Department
	documents   map[string]Document
	versions    map[string]DocumentVersion
	chunks      map[string]Chunk
	relations   map[string]DocumentRelation
	outbox      map[string]OutboxEvent
	failStep    string
}

func newMemoryStore() *memoryStore {
	frozenDepartments := FrozenDepartments()
	departments := make(map[DepartmentID]Department, len(frozenDepartments))
	for _, department := range frozenDepartments {
		departments[department.ID] = department
	}
	return &memoryStore{
		departments: departments,
		documents:   make(map[string]Document), versions: make(map[string]DocumentVersion),
		chunks: make(map[string]Chunk), relations: make(map[string]DocumentRelation), outbox: make(map[string]OutboxEvent),
	}
}

func (s *memoryStore) ListDepartments(context.Context) ([]Department, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]Department, 0, len(s.departments))
	for _, department := range FrozenDepartments() {
		result = append(result, s.departments[department.ID])
	}
	return result, nil
}

func (s *memoryStore) GetDepartment(_ context.Context, id DepartmentID) (Department, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	department, ok := s.departments[id]
	if !ok {
		return Department{}, ErrNotFound
	}
	return department, nil
}

func (s *memoryStore) CreateDepartment(_ context.Context, department Department) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.departments[department.ID]; exists {
		return ErrConflict
	}
	s.departments[department.ID] = department
	return nil
}

func (s *memoryStore) GetDocument(_ context.Context, id string) (Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	document, ok := s.documents[id]
	if !ok {
		return Document{}, ErrNotFound
	}
	return document, nil
}

func (s *memoryStore) GetVersion(_ context.Context, id string) (DocumentVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	version, ok := s.versions[id]
	if !ok {
		return DocumentVersion{}, ErrNotFound
	}
	return version, nil
}

func (s *memoryStore) ValidateChunks(_ context.Context, ids []string, scope ValidationScope) (map[string]ValidatedChunk, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	allowed := make(map[DepartmentID]struct{}, len(scope.AllowedDepartments))
	for _, id := range scope.AllowedDepartments {
		allowed[id] = struct{}{}
	}
	result := make(map[string]ValidatedChunk)
	for _, id := range ids {
		chunk, ok := s.chunks[id]
		if !ok {
			continue
		}
		document, documentOK := s.documents[chunk.DocumentID]
		version, versionOK := s.versions[chunk.VersionID]
		_, departmentOK := s.departments[chunk.DepartmentID]
		_, scopeOK := allowed[chunk.DepartmentID]
		if !documentOK || !versionOK || !departmentOK || !scopeOK || version.Status != VersionActive ||
			version.DocumentID != document.ID || chunk.DocumentID != document.ID || chunk.DepartmentID != document.DepartmentID ||
			version.EffectiveAt != nil && version.EffectiveAt.After(scope.AsOf) ||
			version.ExpiresAt != nil && !version.ExpiresAt.After(scope.AsOf) {
			continue
		}
		result[id] = ValidatedChunk{Chunk: chunk, Document: document, Version: version}
	}
	return result, nil
}

func (s *memoryStore) WithTransaction(_ context.Context, operation func(Transaction) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx := &memoryTransaction{
		departments: cloneMap(s.departments), documents: cloneMap(s.documents), versions: cloneMap(s.versions),
		chunks: cloneMap(s.chunks), relations: cloneMap(s.relations), outbox: cloneMap(s.outbox), failStep: s.failStep,
	}
	if err := operation(tx); err != nil {
		return err
	}
	s.documents, s.versions, s.chunks, s.relations, s.outbox = tx.documents, tx.versions, tx.chunks, tx.relations, tx.outbox
	return nil
}

type memoryTransaction struct {
	departments map[DepartmentID]Department
	documents   map[string]Document
	versions    map[string]DocumentVersion
	chunks      map[string]Chunk
	relations   map[string]DocumentRelation
	outbox      map[string]OutboxEvent
	failStep    string
}

func (t *memoryTransaction) CreateDocument(_ context.Context, document Document) error {
	if _, ok := t.departments[document.DepartmentID]; !ok {
		return ErrConflict
	}
	if _, ok := t.documents[document.ID]; ok {
		return ErrConflict
	}
	t.documents[document.ID] = document
	return nil
}

func (t *memoryTransaction) GetDocument(_ context.Context, id string) (Document, error) {
	document, ok := t.documents[id]
	if !ok {
		return Document{}, ErrNotFound
	}
	return document, nil
}

func (t *memoryTransaction) LockDocument(ctx context.Context, id string) (Document, error) {
	return t.GetDocument(ctx, id)
}

func (t *memoryTransaction) CreateVersion(_ context.Context, version DocumentVersion) error {
	if t.failStep == "version" {
		return errors.New("injected version failure")
	}
	for _, existing := range t.versions {
		if existing.DocumentID == version.DocumentID && existing.SourceSHA256 == version.SourceSHA256 {
			return ErrDuplicateSourceHash
		}
	}
	t.versions[version.ID] = version
	return nil
}

func (t *memoryTransaction) GetVersionForUpdate(_ context.Context, id string) (DocumentVersion, error) {
	version, ok := t.versions[id]
	if !ok {
		return DocumentVersion{}, ErrNotFound
	}
	return version, nil
}

func (t *memoryTransaction) FindVersionBySourceHash(_ context.Context, documentID, sourceSHA256 string) (DocumentVersion, error) {
	for _, version := range t.versions {
		if version.DocumentID == documentID && version.SourceSHA256 == sourceSHA256 {
			return version, nil
		}
	}
	return DocumentVersion{}, ErrNotFound
}

func (t *memoryTransaction) FindActiveVersionForUpdate(_ context.Context, documentID string) (DocumentVersion, error) {
	var found DocumentVersion
	count := 0
	for _, version := range t.versions {
		if version.DocumentID == documentID && version.Status == VersionActive {
			found = version
			count++
		}
	}
	if count == 0 {
		return DocumentVersion{}, ErrNotFound
	}
	if count > 1 {
		return DocumentVersion{}, ErrConflict
	}
	return found, nil
}

func (t *memoryTransaction) UpdateVersionStatus(_ context.Context, id string, expected, next VersionStatus, times VersionTimeUpdate) error {
	version, ok := t.versions[id]
	if !ok {
		return ErrNotFound
	}
	if version.Status != expected || !CanTransitionVersion(expected, next) {
		return ErrConflict
	}
	version.Status = next
	version.UpdatedAt = times.UpdatedAt
	if times.ActivatedAt != nil {
		version.ActivatedAt = times.ActivatedAt
	}
	if times.ArchivedAt != nil {
		version.ArchivedAt = times.ArchivedAt
	}
	t.versions[id] = version
	return nil
}

func (t *memoryTransaction) InsertChunks(_ context.Context, chunks []Chunk) error {
	if t.failStep == "chunks" {
		return errors.New("injected chunk failure")
	}
	for _, chunk := range chunks {
		t.chunks[chunk.ID] = chunk
	}
	return nil
}

func (t *memoryTransaction) CreateRelation(_ context.Context, relation DocumentRelation) error {
	t.relations[relation.ID] = relation
	return nil
}

func (t *memoryTransaction) CreateOutboxEvent(_ context.Context, event OutboxEvent) error {
	if t.failStep == "outbox" {
		return errors.New("injected outbox failure")
	}
	t.outbox[event.ID] = event
	return nil
}

func cloneMap[K comparable, V any](source map[K]V) map[K]V {
	clone := make(map[K]V, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

var _ Store = (*memoryStore)(nil)
var _ Transaction = (*memoryTransaction)(nil)
