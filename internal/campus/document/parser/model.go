package parser

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

var (
	ErrUnsupportedFormat = errors.New("unsupported document format")
	ErrCorruptedDocument = errors.New("corrupted document")
	ErrEmptyDocument     = errors.New("empty document")
	ErrParseFailed       = errors.New("document parse failed")
	ErrParseTimeout      = errors.New("document parse timeout")
	ErrOutputLimit       = errors.New("parser output limit exceeded")
)

type BlockType string

const (
	BlockHeading   BlockType = "heading"
	BlockParagraph BlockType = "paragraph"
	BlockList      BlockType = "list"
	BlockTable     BlockType = "table"
)

const (
	MetadataParserStrategyVersion        = "parser_strategy_version"
	MetadataParserWorkerVersion          = "parser_worker_version"
	MetadataNormalizationStrategyVersion = "normalization_strategy_version"

	LegacyUnknownStrategyVersion  = "legacy-unknown"
	PDFParserStrategyVersion      = "pdf-layout-reflow-v2"
	DOCXParserStrategyVersion     = "docx-structure-v1"
	TextParserStrategyVersion     = "text-parser-v1"
	MarkdownParserStrategyVersion = "markdown-parser-v1"
	HTMLParserStrategyVersion     = "html-parser-v1"
	PythonWorkerStrategyVersion   = "campus-python-worker-v2"
	GoWorkerStrategyVersion       = "campus-go-parser-v1"
	NormalizationStrategyVersion  = "campus-normalization-v1"
)

type Block struct {
	Type         BlockType      `json:"type"`
	Content      string         `json:"content"`
	HeadingLevel int            `json:"heading_level,omitempty"`
	SectionPath  []string       `json:"section_path,omitempty"`
	Page         *int           `json:"page,omitempty"`
	Order        int            `json:"order"`
	Metadata     map[string]any `json:"metadata,omitempty"`
}

type ParsedDocument struct {
	Title    string         `json:"title"`
	Blocks   []Block        `json:"blocks"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

func ParserStrategyVersion(document ParsedDocument) string {
	return metadataVersion(document.Metadata, MetadataParserStrategyVersion)
}

func ParserWorkerVersion(document ParsedDocument) string {
	return metadataVersion(document.Metadata, MetadataParserWorkerVersion)
}

func DocumentNormalizationStrategyVersion(document ParsedDocument) string {
	return metadataVersion(document.Metadata, MetadataNormalizationStrategyVersion)
}

func metadataVersion(metadata map[string]any, key string) string {
	value, ok := metadata[key].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return LegacyUnknownStrategyVersion
	}
	return strings.TrimSpace(value)
}

type ParseInput struct {
	Filename string
	Content  []byte
}

type Parser interface {
	Parse(context.Context, ParseInput) (ParsedDocument, error)
}

type Router struct {
	goParser     Parser
	workerParser Parser
}

func NewRouter(goParser, workerParser Parser) (*Router, error) {
	if goParser == nil || workerParser == nil {
		return nil, fmt.Errorf("%w: Go and worker parsers are required", ErrParseFailed)
	}
	return &Router{goParser: goParser, workerParser: workerParser}, nil
}

func (r *Router) Parse(ctx context.Context, input ParseInput) (ParsedDocument, error) {
	extension := strings.ToLower(filepath.Ext(input.Filename))
	switch extension {
	case ".txt", ".md", ".markdown", ".html", ".htm":
		return r.goParser.Parse(ctx, input)
	case ".pdf", ".docx":
		return r.workerParser.Parse(ctx, input)
	default:
		return ParsedDocument{}, fmt.Errorf("%w: %q", ErrUnsupportedFormat, extension)
	}
}

var _ Parser = (*Router)(nil)
