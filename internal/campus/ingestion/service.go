package ingestion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/chunker"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/parser"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/sourceinfo"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/observability"
	"go.opentelemetry.io/otel/attribute"
)

var (
	ErrInvalidArgument  = errors.New("invalid campus ingestion argument")
	ErrDocumentTooLarge = errors.New("campus document exceeds size limit")
)

type Config struct {
	MaxDocumentBytes int64
	ParserTimeout    time.Duration
}

func (c Config) Validate() error {
	if c.MaxDocumentBytes <= 0 || c.ParserTimeout <= 0 {
		return fmt.Errorf("%w: max document bytes and parser timeout must be positive", ErrInvalidArgument)
	}
	return nil
}

type FactPlane interface {
	GetDocument(context.Context, string) (fact.Document, error)
	CheckDuplicateSource(context.Context, string, string) error
	CommitPendingVersion(context.Context, fact.PendingVersionInput) error
}

type Command struct {
	CreateDocument      bool
	DocumentID          string
	DepartmentID        fact.DepartmentID
	Title               string
	DocumentType        string
	SourceType          string
	VersionID           string
	VersionLabel        string
	SupersedesVersionID string
	EffectiveAt         *time.Time
	ExpiresAt           *time.Time
	SourceFilename      string
	Content             io.Reader
}

type Result struct {
	DocumentID                   string
	VersionID                    string
	Status                       fact.VersionStatus
	ChunkCount                   int
	OutboxEventID                string
	SourceSHA256                 string
	SourceFilename               string
	StrategyVersion              string
	ParserStrategyVersion        string
	ParserWorkerVersion          string
	NormalizationStrategyVersion string
	ChunkerStrategyVersion       string
}

type Service struct {
	parser  parser.Parser
	chunker *chunker.Chunker
	facts   FactPlane
	config  Config
	logger  *slog.Logger
	now     func() time.Time
}

func NewService(documentParser parser.Parser, documentChunker *chunker.Chunker, facts FactPlane, config Config, logger *slog.Logger) (*Service, error) {
	if documentParser == nil || documentChunker == nil || facts == nil {
		return nil, fmt.Errorf("%w: parser, chunker, and Fact Plane are required", ErrInvalidArgument)
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{parser: documentParser, chunker: documentChunker, facts: facts, config: config, logger: logger, now: time.Now}, nil
}

func (s *Service) IngestDocument(ctx context.Context, command Command) (result Result, resultErr error) {
	filename, err := sanitizeFilename(command.SourceFilename)
	if err != nil {
		return Result{}, err
	}
	if command.Content == nil || strings.TrimSpace(command.VersionLabel) == "" || strings.TrimSpace(string(command.DepartmentID)) == "" {
		return Result{}, fmt.Errorf("%w: content, department, and version label are required", ErrInvalidArgument)
	}

	ctx, span := observability.StartSpan(ctx, "campus.ingestion.ingest",
		attribute.String("department_id", string(command.DepartmentID)),
		attribute.String("document_type", command.DocumentType))
	defer func() {
		if resultErr != nil {
			observability.MarkError(span, "Campus document ingestion failed")
		}
		span.End()
	}()

	content, err := readBounded(command.Content, s.config.MaxDocumentBytes)
	if err != nil {
		return Result{}, err
	}
	digest := sha256.Sum256(content)
	sourceHash := hex.EncodeToString(digest[:])

	documentID := strings.TrimSpace(command.DocumentID)
	var newDocument *fact.Document
	now := s.now().UTC()
	if command.CreateDocument {
		if strings.TrimSpace(command.Title) == "" || strings.TrimSpace(command.DocumentType) == "" || strings.TrimSpace(command.SourceType) == "" {
			return Result{}, fmt.Errorf("%w: new document title, document type, and source type are required", ErrInvalidArgument)
		}
		if documentID == "" {
			documentID, err = fact.NewStableID("doc")
			if err != nil {
				return Result{}, err
			}
		}
		newDocument = &fact.Document{ID: documentID, DepartmentID: command.DepartmentID, Title: strings.TrimSpace(command.Title),
			DocumentType: strings.TrimSpace(command.DocumentType), SourceType: strings.TrimSpace(command.SourceType), CreatedAt: now, UpdatedAt: now}
	} else {
		if documentID == "" {
			return Result{}, fmt.Errorf("%w: existing document ID is required", ErrInvalidArgument)
		}
		document, lookupErr := s.facts.GetDocument(ctx, documentID)
		if lookupErr != nil {
			return Result{}, lookupErr
		}
		if document.DepartmentID != command.DepartmentID {
			return Result{}, fmt.Errorf("%w: existing document belongs to another department", ErrInvalidArgument)
		}
		if duplicateErr := s.facts.CheckDuplicateSource(ctx, documentID, sourceHash); duplicateErr != nil {
			return Result{}, duplicateErr
		}
	}

	parseStarted := time.Now()
	parseContext, cancel := context.WithTimeout(ctx, s.config.ParserTimeout)
	parsed, err := s.parser.Parse(parseContext, parser.ParseInput{Filename: filename, Content: content})
	cancel()
	if err != nil {
		if errors.Is(parseContext.Err(), context.DeadlineExceeded) {
			return Result{}, fmt.Errorf("%w: %v", parser.ErrParseTimeout, err)
		}
		return Result{}, err
	}
	parsed, err = parser.Normalize(parsed)
	if err != nil {
		return Result{}, err
	}
	s.logger.Info("campus document parsed", "document_id", documentID, "department_id", command.DepartmentID,
		"document_type", path.Ext(filename), "duration", time.Since(parseStarted))

	chunkStarted := time.Now()
	drafts, err := s.chunker.Chunk(parsed)
	if err != nil {
		return Result{}, err
	}
	versionID := strings.TrimSpace(command.VersionID)
	if versionID == "" {
		versionID, err = fact.NewStableID("ver")
		if err != nil {
			return Result{}, err
		}
	}
	chunks := make([]fact.Chunk, 0, len(drafts))
	var source sourceinfo.Info
	if strings.EqualFold(path.Ext(filename), ".md") {
		source = sourceinfo.Read(string(content))
	}
	for _, draft := range drafts {
		metadata := cloneMetadata(draft.Metadata)
		if source.URL != "" {
			metadata["source_url"] = source.URL
			metadata["authority"] = "monash_public_reference"
			if source.ReviewedAt != "" {
				metadata["reviewed_at"] = source.ReviewedAt
			}
			if source.CampusScope != "" {
				metadata["campus_scope"] = source.CampusScope
			}
		}
		chunks = append(chunks, fact.Chunk{
			ID: chunker.StableChunkID(versionID, draft.ChunkIndex, draft.ContentHash), DocumentID: documentID,
			VersionID: versionID, DepartmentID: command.DepartmentID, ChunkIndex: draft.ChunkIndex,
			Title: draft.Title, Content: draft.Content, SectionPath: append([]string(nil), draft.SectionPath...),
			PageStart: draft.PageStart, PageEnd: draft.PageEnd, ContentHash: draft.ContentHash,
			CharCount: draft.CharCount, Metadata: metadata, CreatedAt: now,
		})
	}
	s.logger.Info("campus document chunked", "document_id", documentID, "version_id", versionID,
		"department_id", command.DepartmentID, "chunk_count", len(chunks), "duration", time.Since(chunkStarted))

	eventID, err := fact.NewStableID("evt")
	if err != nil {
		return Result{}, err
	}
	payload, err := json.Marshal(fact.DocumentVersionIndexRequestedPayload{
		SchemaVersion: fact.OutboxIndexRequestedPayloadSchemaVersionV1, VersionID: versionID,
		DocumentID: documentID, DepartmentID: command.DepartmentID, RequestedAt: now,
	})
	if err != nil {
		return Result{}, fmt.Errorf("marshal campus index request: %w", err)
	}
	input := fact.PendingVersionInput{
		Document: newDocument,
		Version: fact.DocumentVersion{ID: versionID, DocumentID: documentID, Version: strings.TrimSpace(command.VersionLabel),
			Status: fact.VersionPending, SourceFilename: filename, SourceSHA256: sourceHash,
			EffectiveAt: command.EffectiveAt, ExpiresAt: command.ExpiresAt,
			SupersedesVersionID: strings.TrimSpace(command.SupersedesVersionID), CreatedAt: now, UpdatedAt: now},
		Chunks: chunks,
		Outbox: fact.OutboxEvent{ID: eventID, AggregateType: fact.OutboxAggregateDocumentVersion,
			AggregateID: versionID, EventType: fact.OutboxEventDocumentVersionIndexRequested,
			Payload: payload, Status: fact.OutboxPending, CreatedAt: now, AvailableAt: now},
	}
	if err := s.facts.CommitPendingVersion(ctx, input); err != nil {
		return Result{}, err
	}
	result = Result{DocumentID: documentID, VersionID: versionID, Status: fact.VersionPending,
		ChunkCount: len(chunks), OutboxEventID: eventID, SourceSHA256: sourceHash,
		SourceFilename: filename, StrategyVersion: chunker.StrategyVersion,
		ParserStrategyVersion: parser.ParserStrategyVersion(parsed), ParserWorkerVersion: parser.ParserWorkerVersion(parsed),
		NormalizationStrategyVersion: parser.DocumentNormalizationStrategyVersion(parsed),
		ChunkerStrategyVersion:       chunker.StrategyVersion}
	s.logger.Info("campus document ingestion committed", "document_id", documentID, "version_id", versionID,
		"department_id", command.DepartmentID, "chunk_count", len(chunks), "status", fact.VersionPending)
	return result, nil
}

func readBounded(reader io.Reader, maximum int64) ([]byte, error) {
	content, err := io.ReadAll(io.LimitReader(reader, maximum+1))
	if err != nil {
		return nil, fmt.Errorf("read campus document: %w", err)
	}
	if int64(len(content)) > maximum {
		return nil, fmt.Errorf("%w: maximum is %d bytes", ErrDocumentTooLarge, maximum)
	}
	if len(content) == 0 {
		return nil, parser.ErrEmptyDocument
	}
	return content, nil
}

func sanitizeFilename(filename string) (string, error) {
	filename = strings.TrimSpace(strings.ReplaceAll(filename, "\\", "/"))
	filename = path.Base(filename)
	if filename == "" || filename == "." || filename == "/" || strings.ContainsRune(filename, '\x00') {
		return "", fmt.Errorf("%w: source filename is invalid", ErrInvalidArgument)
	}
	return filename, nil
}

func cloneMetadata(source map[string]any) map[string]any {
	result := make(map[string]any, len(source)+1)
	for key, value := range source {
		result[key] = value
	}
	result["chunk_strategy_version"] = chunker.StrategyVersion
	return result
}

var _ FactPlane = (*fact.Service)(nil)
