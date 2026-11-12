package fact

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrInvalidArgument           = errors.New("invalid campus fact argument")
	ErrNotFound                  = errors.New("campus fact not found")
	ErrUnavailable               = errors.New("campus fact store unavailable")
	ErrConflict                  = errors.New("campus fact conflict")
	ErrDuplicateSourceHash       = errors.New("duplicate document version source hash")
	ErrVersionNotEffective       = errors.New("document version is not effective")
	ErrVersionExpired            = errors.New("document version is expired")
	ErrHistoricalDataUnavailable = errors.New("historical campus fact data is unavailable")
)

type DepartmentID string

const (
	DepartmentJWC  DepartmentID = "academic-affairs"
	DepartmentXSC  DepartmentID = "student-support"
	DepartmentCWC  DepartmentID = "student-finance"
	DepartmentRSC  DepartmentID = "human-resources"
	DepartmentYJSY DepartmentID = "graduate-research"
	DepartmentZFXY DepartmentID = "monash-abroad"
	DepartmentHQAQ DepartmentID = "campus-safety-and-accommodation"
)

var frozenDepartments = []Department{
	{ID: DepartmentJWC, Name: "教务处", Category: "academic"},
	{ID: DepartmentXSC, Name: "学生处", Category: "student"},
	{ID: DepartmentCWC, Name: "财务处", Category: "finance"},
	{ID: DepartmentRSC, Name: "人事处", Category: "admin"},
	{ID: DepartmentYJSY, Name: "研究生院", Category: "academic"},
	{ID: DepartmentZFXY, Name: "Monash Abroad", Category: "academic"},
	{ID: DepartmentHQAQ, Name: "后勤与安全保卫部", Category: "logistics"},
}

func FrozenDepartments() []Department {
	return append([]Department(nil), frozenDepartments...)
}

type Department struct {
	ID        DepartmentID
	Name      string
	Category  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (d Department) Validate() error {
	if err := validateID("department ID", string(d.ID)); err != nil {
		return err
	}
	if strings.TrimSpace(d.Name) == "" {
		return fmt.Errorf("%w: department name is required", ErrInvalidArgument)
	}
	if strings.TrimSpace(d.Category) == "" {
		return fmt.Errorf("%w: department category is required", ErrInvalidArgument)
	}
	return nil
}

type Document struct {
	ID           string
	DepartmentID DepartmentID
	Title        string
	DocumentType string
	SourceType   string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (d Document) Validate() error {
	if err := validateID("document ID", d.ID); err != nil {
		return err
	}
	if err := validateID("department ID", string(d.DepartmentID)); err != nil {
		return err
	}
	if strings.TrimSpace(d.Title) == "" {
		return fmt.Errorf("%w: document title is required", ErrInvalidArgument)
	}
	if strings.TrimSpace(d.DocumentType) == "" {
		return fmt.Errorf("%w: document type is required", ErrInvalidArgument)
	}
	if strings.TrimSpace(d.SourceType) == "" {
		return fmt.Errorf("%w: document source type is required", ErrInvalidArgument)
	}
	if d.CreatedAt.IsZero() || d.UpdatedAt.IsZero() {
		return fmt.Errorf("%w: document timestamps are required", ErrInvalidArgument)
	}
	return nil
}

type VersionStatus string

const (
	VersionPending  VersionStatus = "pending"
	VersionActive   VersionStatus = "active"
	VersionArchived VersionStatus = "archived"
	VersionFailed   VersionStatus = "failed"
)

func (s VersionStatus) Valid() bool {
	switch s {
	case VersionPending, VersionActive, VersionArchived, VersionFailed:
		return true
	default:
		return false
	}
}

func CanTransitionVersion(from, to VersionStatus) bool {
	switch from {
	case VersionPending:
		return to == VersionActive || to == VersionFailed
	case VersionActive:
		return to == VersionArchived
	default:
		return false
	}
}

type DocumentVersion struct {
	ID                  string
	DocumentID          string
	Version             string
	Status              VersionStatus
	SourceFilename      string
	SourceSHA256        string
	EffectiveAt         *time.Time
	ExpiresAt           *time.Time
	SupersedesVersionID string
	CreatedAt           time.Time
	UpdatedAt           time.Time
	ActivatedAt         *time.Time
	ArchivedAt          *time.Time
}

func (v DocumentVersion) Validate() error {
	if err := validateID("version ID", v.ID); err != nil {
		return err
	}
	if err := validateID("version document ID", v.DocumentID); err != nil {
		return err
	}
	if strings.TrimSpace(v.Version) == "" {
		return fmt.Errorf("%w: version label is required", ErrInvalidArgument)
	}
	if !v.Status.Valid() {
		return fmt.Errorf("%w: invalid version status %q", ErrInvalidArgument, v.Status)
	}
	if strings.TrimSpace(v.SourceFilename) == "" {
		return fmt.Errorf("%w: source filename is required", ErrInvalidArgument)
	}
	if !validSHA256(v.SourceSHA256) {
		return fmt.Errorf("%w: source SHA-256 must be 64 hexadecimal characters", ErrInvalidArgument)
	}
	if v.EffectiveAt != nil && v.ExpiresAt != nil && !v.ExpiresAt.After(*v.EffectiveAt) {
		return fmt.Errorf("%w: version expiry must be after effective time", ErrInvalidArgument)
	}
	if v.SupersedesVersionID == v.ID {
		return fmt.Errorf("%w: version cannot supersede itself", ErrInvalidArgument)
	}
	if v.CreatedAt.IsZero() || v.UpdatedAt.IsZero() {
		return fmt.Errorf("%w: version timestamps are required", ErrInvalidArgument)
	}
	return nil
}

type Chunk struct {
	ID           string
	DocumentID   string
	VersionID    string
	DepartmentID DepartmentID
	ChunkIndex   int
	Title        string
	Content      string
	SectionPath  []string
	PageStart    *int
	PageEnd      *int
	ContentHash  string
	CharCount    int
	Metadata     map[string]any
	CreatedAt    time.Time
}

func (c Chunk) Validate() error {
	for label, value := range map[string]string{
		"chunk ID": c.ID, "chunk document ID": c.DocumentID,
		"chunk version ID": c.VersionID, "chunk department ID": string(c.DepartmentID),
	} {
		if err := validateID(label, value); err != nil {
			return err
		}
	}
	if c.ChunkIndex < 0 {
		return fmt.Errorf("%w: chunk index cannot be negative", ErrInvalidArgument)
	}
	if strings.TrimSpace(c.Content) == "" {
		return fmt.Errorf("%w: chunk content is required", ErrInvalidArgument)
	}
	if !validSHA256(c.ContentHash) {
		return fmt.Errorf("%w: content hash must be 64 hexadecimal characters", ErrInvalidArgument)
	}
	if c.CharCount != utf8.RuneCountInString(c.Content) {
		return fmt.Errorf("%w: chunk character count does not match content", ErrInvalidArgument)
	}
	if (c.PageStart != nil && *c.PageStart < 0) || (c.PageEnd != nil && *c.PageEnd < 0) {
		return fmt.Errorf("%w: chunk page numbers cannot be negative", ErrInvalidArgument)
	}
	if c.PageStart != nil && c.PageEnd != nil && *c.PageEnd < *c.PageStart {
		return fmt.Errorf("%w: chunk page end is before page start", ErrInvalidArgument)
	}
	if c.CreatedAt.IsZero() {
		return fmt.Errorf("%w: chunk creation time is required", ErrInvalidArgument)
	}
	return nil
}

type RelationType string

const (
	RelationReferences RelationType = "references"
	RelationSupersedes RelationType = "supersedes"
	RelationRelated    RelationType = "related"
)

func (r RelationType) Valid() bool {
	return r == RelationReferences || r == RelationSupersedes || r == RelationRelated
}

type DocumentRelation struct {
	ID               string
	SourceDocumentID string
	TargetDocumentID string
	SourceVersionID  string
	TargetVersionID  string
	Type             RelationType
	Description      string
	CreatedAt        time.Time
}

func (r DocumentRelation) Validate() error {
	for label, value := range map[string]string{
		"relation ID": r.ID, "source document ID": r.SourceDocumentID,
		"target document ID": r.TargetDocumentID,
	} {
		if err := validateID(label, value); err != nil {
			return err
		}
	}
	if !r.Type.Valid() {
		return fmt.Errorf("%w: invalid relation type %q", ErrInvalidArgument, r.Type)
	}
	if r.SourceVersionID != "" {
		if err := validateID("source version ID", r.SourceVersionID); err != nil {
			return err
		}
	}
	if r.TargetVersionID != "" {
		if err := validateID("target version ID", r.TargetVersionID); err != nil {
			return err
		}
	}
	if r.SourceDocumentID == r.TargetDocumentID && r.SourceVersionID == r.TargetVersionID {
		return fmt.Errorf("%w: relation endpoints must differ", ErrInvalidArgument)
	}
	if r.CreatedAt.IsZero() {
		return fmt.Errorf("%w: relation creation time is required", ErrInvalidArgument)
	}
	return nil
}

type OutboxStatus string

const (
	OutboxAggregateDocumentVersion             = "document_version"
	OutboxEventDocumentVersionIndexRequested   = "campus.document_version.index_requested"
	OutboxIndexRequestedPayloadSchemaVersionV1 = 1

	OutboxPending    OutboxStatus = "pending"
	OutboxProcessing OutboxStatus = "processing"
	OutboxProcessed  OutboxStatus = "processed"
	OutboxFailed     OutboxStatus = "failed"
)

type DocumentVersionIndexRequestedPayload struct {
	SchemaVersion int          `json:"schema_version"`
	VersionID     string       `json:"version_id"`
	DocumentID    string       `json:"document_id"`
	DepartmentID  DepartmentID `json:"department_id"`
	RequestedAt   time.Time    `json:"requested_at"`
}

func (p DocumentVersionIndexRequestedPayload) Validate() error {
	if p.SchemaVersion != OutboxIndexRequestedPayloadSchemaVersionV1 {
		return fmt.Errorf("%w: unsupported index request schema version %d", ErrInvalidArgument, p.SchemaVersion)
	}
	for label, value := range map[string]string{
		"index request version ID":    p.VersionID,
		"index request document ID":   p.DocumentID,
		"index request department ID": string(p.DepartmentID),
	} {
		if err := validateID(label, value); err != nil {
			return err
		}
	}
	if p.RequestedAt.IsZero() {
		return fmt.Errorf("%w: index request time is required", ErrInvalidArgument)
	}
	return nil
}

func DecodeDocumentVersionIndexRequested(payload json.RawMessage) (DocumentVersionIndexRequestedPayload, error) {
	var value DocumentVersionIndexRequestedPayload
	if err := json.Unmarshal(payload, &value); err != nil {
		return DocumentVersionIndexRequestedPayload{}, fmt.Errorf("%w: decode index request payload: %v", ErrInvalidArgument, err)
	}
	if err := value.Validate(); err != nil {
		return DocumentVersionIndexRequestedPayload{}, err
	}
	return value, nil
}

func (s OutboxStatus) Valid() bool {
	return s == OutboxPending || s == OutboxProcessing || s == OutboxProcessed || s == OutboxFailed
}

type OutboxEvent struct {
	ID            string
	AggregateType string
	AggregateID   string
	EventType     string
	Payload       json.RawMessage
	Status        OutboxStatus
	Attempts      int
	CreatedAt     time.Time
	AvailableAt   time.Time
	ProcessedAt   *time.Time
	LastError     string
}

func (e OutboxEvent) Validate() error {
	if err := validateID("outbox event ID", e.ID); err != nil {
		return err
	}
	if err := validateID("outbox aggregate ID", e.AggregateID); err != nil {
		return err
	}
	if strings.TrimSpace(e.AggregateType) == "" || strings.TrimSpace(e.EventType) == "" {
		return fmt.Errorf("%w: outbox aggregate and event types are required", ErrInvalidArgument)
	}
	if !json.Valid(e.Payload) {
		return fmt.Errorf("%w: outbox payload must be valid JSON", ErrInvalidArgument)
	}
	if !e.Status.Valid() {
		return fmt.Errorf("%w: invalid outbox status %q", ErrInvalidArgument, e.Status)
	}
	if e.Attempts < 0 || e.CreatedAt.IsZero() || e.AvailableAt.IsZero() {
		return fmt.Errorf("%w: invalid outbox attempts or timestamps", ErrInvalidArgument)
	}
	return nil
}

type ValidationScope struct {
	AllowedDepartments []DepartmentID
	AsOf               time.Time
}

func (s ValidationScope) Validate() error {
	if len(s.AllowedDepartments) == 0 {
		return fmt.Errorf("%w: allowed departments are required", ErrInvalidArgument)
	}
	for _, departmentID := range s.AllowedDepartments {
		if err := validateID("allowed department ID", string(departmentID)); err != nil {
			return err
		}
	}
	if s.AsOf.IsZero() {
		return fmt.Errorf("%w: validation time is required", ErrInvalidArgument)
	}
	return nil
}

type ValidatedChunk struct {
	Chunk    Chunk
	Document Document
	Version  DocumentVersion
}

func NewStableID(prefix string) (string, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || len(prefix) > 20 {
		return "", fmt.Errorf("%w: ID prefix is invalid", ErrInvalidArgument)
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("generate stable ID: %w", err)
	}
	return prefix + "_" + hex.EncodeToString(random), nil
}

func validateID(label, value string) error {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 64 {
		return fmt.Errorf("%w: %s is required and must not exceed 64 bytes", ErrInvalidArgument, label)
	}
	return nil
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
