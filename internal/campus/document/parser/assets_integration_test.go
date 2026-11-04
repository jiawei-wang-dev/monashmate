package parser_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/chunker"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/parser"
)

type assetManifest struct {
	Documents []struct {
		RelativePath string `json:"relative_path"`
		Filename     string `json:"filename"`
		FileType     string `json:"file_type"`
		SHA256       string `json:"sha256"`
	} `json:"documents"`
}

type qaCase struct {
	RelevantFiles []string `json:"relevant_files"`
	ExpectedTerms []string `json:"expected_terms"`
}

func TestControlledCampusAssetsParseChunkAndCoverQASources(t *testing.T) {
	assetRoot := os.Getenv("WATCHOPS_CAMPUS_ASSET_ROOT")
	python := os.Getenv("WATCHOPS_CAMPUS_PARSER_PYTHON")
	if assetRoot == "" || python == "" {
		t.Skip("real assets require WATCHOPS_CAMPUS_ASSET_ROOT and WATCHOPS_CAMPUS_PARSER_PYTHON")
	}
	repositoryRoot := parserRepositoryRoot(t)
	worker, err := parser.NewPythonWorker(python, filepath.Join(repositoryRoot, "workers/parser-python/worker.py"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Parse(context.Background(), parser.ParseInput{Filename: "corrupted.docx", Content: []byte("not a zip package")}); !errors.Is(err, parser.ErrCorruptedDocument) {
		t.Fatalf("corrupted DOCX error = %v", err)
	}
	router, err := parser.NewRouter(parser.NewGoParser(), worker)
	if err != nil {
		t.Fatal(err)
	}
	documentChunker, err := chunker.New(chunker.Config{MinSize: 300, TargetSize: 450, MaxSize: 600})
	if err != nil {
		t.Fatal(err)
	}
	manifest := readJSON[assetManifest](t, filepath.Join(repositoryRoot, "testdata/campus-documents/manifest.json"))
	qa := readJSON[[]qaCase](t, filepath.Join(repositoryRoot, "testdata/eval/real_document_qa.json"))
	if len(manifest.Documents) != 7 {
		t.Fatalf("manifest documents = %d, want 7", len(manifest.Documents))
	}

	contentByFile := make(map[string]string, len(manifest.Documents))
	tableBlocks := 0
	listBlocks := 0
	totalChunks := 0
	for _, asset := range manifest.Documents {
		asset := asset
		t.Run(asset.Filename, func(t *testing.T) {
			content, err := os.ReadFile(filepath.Join(assetRoot, filepath.FromSlash(asset.RelativePath)))
			if err != nil {
				t.Fatal(err)
			}
			digest := sha256.Sum256(content)
			if hex.EncodeToString(digest[:]) != asset.SHA256 {
				t.Fatal("controlled asset SHA-256 differs from manifest")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			document, err := router.Parse(ctx, parser.ParseInput{Filename: asset.Filename, Content: content})
			if err != nil {
				t.Fatal(err)
			}
			document, err = parser.Normalize(document)
			if err != nil {
				t.Fatal(err)
			}
			if document.Title == "" || len(document.Blocks) == 0 {
				t.Fatalf("empty parsed document: %#v", document)
			}
			secondDocument, err := router.Parse(ctx, parser.ParseInput{Filename: asset.Filename, Content: content})
			if err != nil {
				t.Fatal(err)
			}
			secondDocument, err = parser.Normalize(secondDocument)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(document, secondDocument) {
				t.Fatal("repeated parsing and normalization changed output")
			}
			wantParserVersion := parser.DOCXParserStrategyVersion
			if asset.FileType == "pdf" {
				wantParserVersion = parser.PDFParserStrategyVersion
			}
			if parser.ParserStrategyVersion(document) != wantParserVersion ||
				parser.ParserWorkerVersion(document) != parser.PythonWorkerStrategyVersion ||
				parser.DocumentNormalizationStrategyVersion(document) != parser.NormalizationStrategyVersion {
				t.Fatalf("parser versions = %#v", document.Metadata)
			}
			for _, block := range document.Blocks {
				if block.Type == parser.BlockTable {
					tableBlocks++
				}
				if block.Type == parser.BlockList {
					listBlocks++
				}
			}
			chunks, err := documentChunker.Chunk(document)
			if err != nil {
				t.Fatal(err)
			}
			repeated, err := documentChunker.Chunk(document)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(chunks, repeated) {
				t.Fatal("repeated chunking changed output")
			}
			totalChunks += len(chunks)
			for index, chunk := range chunks {
				if chunk.ChunkIndex != index || chunk.Content == "" || len(chunk.ContentHash) != 64 || len(chunk.SectionPath) == 0 {
					t.Fatalf("invalid chunk %d: %#v", index, chunk)
				}
				firstID := chunker.StableChunkID("ver_asset", index, chunk.ContentHash)
				secondID := chunker.StableChunkID("ver_asset", index, repeated[index].ContentHash)
				if firstID != secondID {
					t.Fatal("stable chunk ID changed")
				}
				if chunk.Metadata[parser.MetadataParserStrategyVersion] != wantParserVersion ||
					chunk.Metadata[parser.MetadataParserWorkerVersion] != parser.PythonWorkerStrategyVersion ||
					chunk.Metadata[parser.MetadataNormalizationStrategyVersion] != parser.NormalizationStrategyVersion ||
					chunk.Metadata["chunk_strategy_version"] != chunker.StrategyVersion {
					t.Fatalf("chunk version metadata = %#v", chunk.Metadata)
				}
			}
			if asset.FileType == "pdf" {
				pageFound := false
				for _, block := range document.Blocks {
					pageFound = pageFound || block.Page != nil
				}
				if !pageFound {
					t.Fatal("PDF did not preserve any page information")
				}
			}
			t.Logf("format=%s blocks=%d chunks=%d", asset.FileType, len(document.Blocks), len(chunks))
			texts := make([]string, 0, len(chunks))
			targetPhraseFound := false
			for _, chunk := range chunks {
				texts = append(texts, chunk.Content)
				targetPhraseFound = targetPhraseFound || strings.Contains(chunk.Content, "涉水拍照")
			}
			if asset.Filename == "关于防御第9号超强台风“巴威”的安全提示(1)(1).pdf" && !targetPhraseFound {
				t.Fatal("final chunks do not preserve the contiguous phrase 涉水拍照")
			}
			contentByFile[asset.Filename] = compact(strings.Join(texts, "\n"))
		})
	}
	if tableBlocks == 0 || listBlocks == 0 {
		t.Fatalf("real assets did not preserve table/list blocks: tables=%d lists=%d", tableBlocks, listBlocks)
	}
	if totalChunks != 25 {
		t.Fatalf("controlled corpus chunks = %d, want 25", totalChunks)
	}

	for _, item := range qa {
		combined := ""
		for _, filename := range item.RelevantFiles {
			combined += contentByFile[filename]
		}
		for _, term := range item.ExpectedTerms {
			if !strings.Contains(combined, compact(term)) {
				t.Errorf("QA source %v lost expected term %q", item.RelevantFiles, term)
			}
		}
	}
}

func parserRepositoryRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(filename), "../../../.."))
}

func readJSON[T any](t *testing.T, filename string) T {
	t.Helper()
	content, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	var value T
	if err := json.Unmarshal(content, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func compact(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, value)
}
