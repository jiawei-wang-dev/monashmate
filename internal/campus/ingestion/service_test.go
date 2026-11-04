package ingestion

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/chunker"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/parser"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
)

func TestIngestDocumentBuildsPendingFactAndOutbox(t *testing.T) {
	parserFake := &parserStub{document: parser.ParsedDocument{Title: "Policy", Metadata: map[string]any{
		parser.MetadataParserStrategyVersion: parser.DOCXParserStrategyVersion,
		parser.MetadataParserWorkerVersion:   parser.PythonWorkerStrategyVersion,
	}, Blocks: []parser.Block{
		{Type: parser.BlockHeading, HeadingLevel: 1, Content: "第一章 总则"},
		{Type: parser.BlockParagraph, Content: "第一条 这是完整的校园制度内容。"},
	}}}
	facts := &factStub{}
	service := newTestService(t, parserFake, facts)
	service.now = func() time.Time { return time.Date(2026, 10, 20, 1, 2, 3, 0, time.UTC) }
	content := []byte("source bytes")
	result, err := service.IngestDocument(context.Background(), Command{
		CreateDocument: true, DocumentID: "doc_policy", DepartmentID: fact.DepartmentZFXY,
		Title: "Policy", DocumentType: "regulation", SourceType: "upload",
		VersionID: "ver_policy", VersionLabel: "1.0", SourceFilename: "../../private/policy.docx",
		Content: bytes.NewReader(content),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != fact.VersionPending || result.SourceFilename != "policy.docx" || result.ChunkCount == 0 ||
		result.ParserStrategyVersion != parser.DOCXParserStrategyVersion ||
		result.ParserWorkerVersion != parser.PythonWorkerStrategyVersion ||
		result.NormalizationStrategyVersion != parser.NormalizationStrategyVersion ||
		result.ChunkerStrategyVersion != chunker.StrategyVersion {
		t.Fatalf("result = %#v", result)
	}
	digest := sha256.Sum256(content)
	if result.SourceSHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("source hash = %s", result.SourceSHA256)
	}
	input := facts.committed
	if input.Document == nil || input.Version.SourceFilename != "policy.docx" || input.Version.SourceSHA256 != result.SourceSHA256 {
		t.Fatalf("pending input = %#v", input)
	}
	if len(input.Chunks) != result.ChunkCount || input.Outbox.EventType != fact.OutboxEventDocumentVersionIndexRequested {
		t.Fatalf("chunks/outbox = %d/%#v", len(input.Chunks), input.Outbox)
	}
	for index, chunk := range input.Chunks {
		if chunk.ID != chunker.StableChunkID("ver_policy", index, chunk.ContentHash) ||
			chunk.Metadata["chunk_strategy_version"] != chunker.StrategyVersion ||
			chunk.Metadata[parser.MetadataParserStrategyVersion] != parser.DOCXParserStrategyVersion ||
			chunk.Metadata[parser.MetadataParserWorkerVersion] != parser.PythonWorkerStrategyVersion ||
			chunk.Metadata[parser.MetadataNormalizationStrategyVersion] != parser.NormalizationStrategyVersion {
			t.Fatalf("chunk %d = %#v", index, chunk)
		}
	}
}

func TestIngestDocumentChecksDuplicateBeforeParsing(t *testing.T) {
	parserFake := &parserStub{document: parser.ParsedDocument{Title: "unused"}}
	facts := &factStub{document: fact.Document{ID: "doc_existing", DepartmentID: fact.DepartmentZFXY}, duplicateErr: fact.ErrDuplicateSourceHash}
	service := newTestService(t, parserFake, facts)
	_, err := service.IngestDocument(context.Background(), Command{
		DocumentID: "doc_existing", DepartmentID: fact.DepartmentZFXY, VersionLabel: "2.0",
		SourceFilename: "policy.pdf", Content: bytes.NewReader([]byte("same source")),
	})
	if !errors.Is(err, fact.ErrDuplicateSourceHash) {
		t.Fatalf("IngestDocument() error = %v", err)
	}
	if parserFake.calls != 0 {
		t.Fatalf("parser called %d times before duplicate rejection", parserFake.calls)
	}
}

func TestIngestDocumentSizeLimitAndParserTimeout(t *testing.T) {
	t.Run("size limit", func(t *testing.T) {
		parserFake := &parserStub{}
		service := newTestService(t, parserFake, &factStub{})
		service.config.MaxDocumentBytes = 4
		_, err := service.IngestDocument(context.Background(), newDocumentCommand(bytes.NewReader([]byte("12345"))))
		if !errors.Is(err, ErrDocumentTooLarge) || parserFake.calls != 0 {
			t.Fatalf("error = %v, parser calls = %d", err, parserFake.calls)
		}
	})
	t.Run("parser timeout", func(t *testing.T) {
		service := newTestService(t, blockingParser{}, &factStub{})
		service.config.ParserTimeout = 20 * time.Millisecond
		_, err := service.IngestDocument(context.Background(), newDocumentCommand(bytes.NewReader([]byte("content"))))
		if !errors.Is(err, parser.ErrParseTimeout) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestIngestDocumentChunkIDsAreStableForSameVersion(t *testing.T) {
	document := parser.ParsedDocument{Title: "Policy", Blocks: []parser.Block{{Type: parser.BlockParagraph, Content: "第一条 稳定内容。"}}}
	collect := func() []fact.Chunk {
		facts := &factStub{}
		service := newTestService(t, &parserStub{document: document}, facts)
		service.now = func() time.Time { return time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC) }
		command := newDocumentCommand(bytes.NewReader([]byte("stable source")))
		command.VersionID = "ver_stable"
		if _, err := service.IngestDocument(context.Background(), command); err != nil {
			t.Fatal(err)
		}
		return facts.committed.Chunks
	}
	first, second := collect(), collect()
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("chunks differ:\n%#v\n%#v", first, second)
	}
}

func TestIngestDocumentPropagatesAtomicFactCommitFailure(t *testing.T) {
	facts := &factStub{commitErr: errors.New("injected transaction failure")}
	service := newTestService(t, &parserStub{document: parser.ParsedDocument{Title: "Policy", Blocks: []parser.Block{
		{Type: parser.BlockParagraph, Content: "第一条 内容。"},
	}}}, facts)
	result, err := service.IngestDocument(context.Background(), newDocumentCommand(bytes.NewReader([]byte("source"))))
	if err == nil || result != (Result{}) {
		t.Fatalf("result = %#v, error = %v", result, err)
	}
	if facts.committed.Outbox.ID == "" || len(facts.committed.Chunks) == 0 {
		t.Fatal("ingestion did not delegate the complete atomic unit to Fact Plane")
	}
}

func newTestService(t *testing.T, documentParser parser.Parser, facts FactPlane) *Service {
	t.Helper()
	documentChunker, err := chunker.New(chunker.Config{MinSize: 20, TargetSize: 40, MaxSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(documentParser, documentChunker, facts, Config{MaxDocumentBytes: 1024, ParserTimeout: time.Second}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func newDocumentCommand(content io.Reader) Command {
	return Command{CreateDocument: true, DocumentID: "doc_test", DepartmentID: fact.DepartmentZFXY,
		Title: "Policy", DocumentType: "regulation", SourceType: "test", VersionLabel: "1.0",
		SourceFilename: "policy.txt", Content: content}
}

type parserStub struct {
	document parser.ParsedDocument
	err      error
	calls    int
}

func (p *parserStub) Parse(context.Context, parser.ParseInput) (parser.ParsedDocument, error) {
	p.calls++
	return p.document, p.err
}

type blockingParser struct{}

func (blockingParser) Parse(ctx context.Context, _ parser.ParseInput) (parser.ParsedDocument, error) {
	<-ctx.Done()
	return parser.ParsedDocument{}, ctx.Err()
}

type factStub struct {
	document     fact.Document
	duplicateErr error
	commitErr    error
	committed    fact.PendingVersionInput
}

func (f *factStub) GetDocument(context.Context, string) (fact.Document, error) {
	if f.document.ID == "" {
		return fact.Document{}, fact.ErrNotFound
	}
	return f.document, nil
}

func (f *factStub) CheckDuplicateSource(context.Context, string, string) error { return f.duplicateErr }

func (f *factStub) CommitPendingVersion(_ context.Context, input fact.PendingVersionInput) error {
	f.committed = input
	return f.commitErr
}
