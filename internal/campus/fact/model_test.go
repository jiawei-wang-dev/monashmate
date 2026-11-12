package fact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestFrozenDepartmentsMatchPhaseZeroFixture(t *testing.T) {
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test path")
	}
	path := filepath.Join(filepath.Dir(filename), "..", "..", "..", "testdata", "campus", "departments.json")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	var fixture struct {
		Departments []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Category string `json:"category"`
		} `json:"departments"`
	}
	if err := json.Unmarshal(content, &fixture); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	departments := FrozenDepartments()
	if len(fixture.Departments) != len(departments) {
		t.Fatalf("fixture departments = %d, domain departments = %d", len(fixture.Departments), len(departments))
	}
	for index, department := range departments {
		item := fixture.Departments[index]
		name := item.Name
		if department.ID == DepartmentZFXY {
			name = "Monash Abroad"
		}
		if ResolveDepartmentKey(item.ID) != department.ID || name != department.Name || item.Category != department.Category {
			t.Fatalf("department[%d] = %#v, fixture = %#v", index, department, item)
		}
	}
}

func TestDomainModelValidation(t *testing.T) {
	now := time.Date(2026, 10, 19, 1, 2, 3, 0, time.UTC)
	content := "学生应在规定时间完成申请。"
	hash := sha256.Sum256([]byte(content))
	pageStart, pageEnd := 1, 2
	models := []struct {
		name     string
		validate func() error
	}{
		{"department", func() error { return FrozenDepartments()[0].Validate() }},
		{"document", func() error {
			return Document{ID: "doc_1", DepartmentID: DepartmentJWC, Title: "退课办法", DocumentType: "regulation", SourceType: "upload", CreatedAt: now, UpdatedAt: now}.Validate()
		}},
		{"version", func() error {
			return DocumentVersion{ID: "ver_1", DocumentID: "doc_1", Version: "1.0", Status: VersionPending, SourceFilename: "policy.docx", SourceSHA256: strings.Repeat("a", 64), CreatedAt: now, UpdatedAt: now}.Validate()
		}},
		{"chunk", func() error {
			return Chunk{ID: "chk_1", DocumentID: "doc_1", VersionID: "ver_1", DepartmentID: DepartmentJWC, ChunkIndex: 0, Content: content, PageStart: &pageStart, PageEnd: &pageEnd, ContentHash: hex.EncodeToString(hash[:]), CharCount: len([]rune(content)), CreatedAt: now}.Validate()
		}},
		{"relation", func() error {
			return DocumentRelation{ID: "rel_1", SourceDocumentID: "doc_1", TargetDocumentID: "doc_2", Type: RelationReferences, CreatedAt: now}.Validate()
		}},
		{"outbox", func() error {
			return OutboxEvent{ID: "evt_1", AggregateType: "document_version", AggregateID: "ver_1", EventType: "campus.version.pending", Payload: json.RawMessage(`{"version_id":"ver_1"}`), Status: OutboxPending, CreatedAt: now, AvailableAt: now}.Validate()
		}},
	}
	for _, model := range models {
		t.Run(model.name, func(t *testing.T) {
			if err := model.validate(); err != nil {
				t.Fatalf("Validate() error = %v", err)
			}
		})
	}
}

func TestVersionStatusTransitions(t *testing.T) {
	allowed := map[[2]VersionStatus]bool{
		{VersionPending, VersionActive}:  true,
		{VersionPending, VersionFailed}:  true,
		{VersionActive, VersionArchived}: true,
	}
	statuses := []VersionStatus{VersionPending, VersionActive, VersionArchived, VersionFailed}
	for _, from := range statuses {
		for _, to := range statuses {
			if got := CanTransitionVersion(from, to); got != allowed[[2]VersionStatus{from, to}] {
				t.Errorf("CanTransitionVersion(%s, %s) = %t", from, to, got)
			}
		}
	}
}

func TestChunkValidationRejectsInvalidPageAndCharacterCount(t *testing.T) {
	now := time.Now().UTC()
	start, end := 2, 1
	chunk := Chunk{
		ID: "chk_1", DocumentID: "doc_1", VersionID: "ver_1", DepartmentID: DepartmentJWC,
		Content: "正文", ContentHash: strings.Repeat("a", 64), CharCount: 1,
		PageStart: &start, PageEnd: &end, CreatedAt: now,
	}
	if err := chunk.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want invalid character count")
	}
	chunk.CharCount = 2
	if err := chunk.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want invalid page range")
	}
}

func TestNewStableID(t *testing.T) {
	first, err := NewStableID("doc")
	if err != nil {
		t.Fatalf("NewStableID() error = %v", err)
	}
	second, err := NewStableID("doc")
	if err != nil {
		t.Fatalf("NewStableID() error = %v", err)
	}
	if first == second || !strings.HasPrefix(first, "doc_") || len(first) > 64 {
		t.Fatalf("generated IDs = %q, %q", first, second)
	}
}

func TestCreateDepartmentRejectsDuplicateWithoutOverwriting(t *testing.T) {
	store := newMemoryStore()
	service := newTestService(t, store)
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	department := Department{ID: "dept_exchange", Name: "国际交流处", Category: "academic", CreatedAt: now, UpdatedAt: now}
	if err := service.CreateDepartment(context.Background(), department); err != nil {
		t.Fatalf("CreateDepartment() error = %v", err)
	}
	department.Name = "覆盖名称"
	if err := service.CreateDepartment(context.Background(), department); err == nil {
		t.Fatal("CreateDepartment(duplicate) error = nil")
	}
	stored, err := service.GetDepartment(context.Background(), department.ID)
	if err != nil {
		t.Fatalf("GetDepartment() error = %v", err)
	}
	if stored.Name != "国际交流处" {
		t.Fatalf("stored name = %q, want original value", stored.Name)
	}
}
