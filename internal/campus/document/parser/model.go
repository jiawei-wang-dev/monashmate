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
