package baseline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/chunker"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/parser"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
)

const SchemaVersion = "campus-retrieval-baseline-v1"

type qaCase struct {
	RelevantFiles []string `json:"relevant_files"`
	ExpectedTerms []string `json:"expected_terms"`
}

func Load(filename string) (Manifest, error) {
	content, err := os.ReadFile(filename)
	if err != nil {
		return Manifest{}, fmt.Errorf("read baseline manifest: %w", err)
	}
	var manifest Manifest
	decoder := json.NewDecoder(strings.NewReader(string(content)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode baseline manifest: %w", err)
	}
	if manifest.SchemaVersion != SchemaVersion || strings.TrimSpace(manifest.BaselineID) == "" {
		return Manifest{}, fmt.Errorf("unsupported or incomplete baseline manifest")
	}
	return manifest, nil
}

func ControlledVersionID(filename, sourceSHA256 string) string {
	digest := sha256.Sum256([]byte(filename + sourceSHA256))
	return "ver_" + hex.EncodeToString(digest[:16])
}

func Verify(ctx context.Context, manifest Manifest, repositoryRoot, assetRoot, python string) (VerificationReport, error) {
	report := VerificationReport{BaselineID: manifest.BaselineID, DocumentsExpected: manifest.Dataset.DocumentCount,
		ChunksExpected: manifest.Dataset.ChunkCount, QAExpected: manifest.Dataset.QACount, ParserVersion: true,
		ChunkerVersion: true, ContentHash: true, ChunkIDStability: true, DocumentSHA256: true, ExpectedTerms: true}
	if len(manifest.Dataset.Documents) != manifest.Dataset.DocumentCount {
		return report, fmt.Errorf("manifest documents=%d want=%d", len(manifest.Dataset.Documents), manifest.Dataset.DocumentCount)
	}
	if manifest.Embedding.Provider != "SiliconFlow" || manifest.Embedding.Model != "BAAI/bge-m3" ||
		manifest.Embedding.Dimension != 1024 || manifest.Embedding.InputVersion != publishing.EmbeddingInputVersionV1 {
		return report, fmt.Errorf("manifest embedding baseline does not match implementation")
	}
	if manifest.Retrieval.DefaultMode != "hybrid" || manifest.Retrieval.BM25TopK != 20 ||
		manifest.Retrieval.DenseTopK != 20 || manifest.Retrieval.FusionTopK != 30 ||
		manifest.Retrieval.RerankTopK != 20 || manifest.Retrieval.FinalTopN != 5 ||
		manifest.Retrieval.RRFK != 60 || manifest.Retrieval.Analyzer != "cjk" ||
		manifest.Retrieval.Similarity != "cosine" {
		return report, fmt.Errorf("manifest retrieval baseline differs from frozen Gate 11A.6.7 parameters")
	}
	if manifest.Chunker.Overlap != 0 || manifest.Chunker.ChunkIDRule == "" || manifest.Chunker.ContentHashRule == "" {
		return report, fmt.Errorf("manifest chunker rules are incomplete")
	}
	for _, reference := range []ReportReference{manifest.Evaluation.PostParserReport, manifest.Evaluation.QualityReview} {
		if strings.TrimSpace(reference.Path) == "" || !validSHA256(reference.SHA256) {
			return report, fmt.Errorf("evaluation evidence reference is incomplete")
		}
	}
	if manifest.Parser.PDFStrategy != parser.PDFParserStrategyVersion ||
		manifest.Parser.DOCXStrategy != parser.DOCXParserStrategyVersion ||
		manifest.Parser.NormalizationStrategy != parser.NormalizationStrategyVersion ||
		manifest.Parser.WorkerVersion != parser.PythonWorkerStrategyVersion {
		report.ParserVersion = false
		return report, fmt.Errorf("manifest parser versions do not match implementation")
	}
	if manifest.Chunker.StrategyVersion != chunker.StrategyVersion {
		report.ChunkerVersion = false
		return report, fmt.Errorf("manifest chunker version %q does not match %q", manifest.Chunker.StrategyVersion, chunker.StrategyVersion)
	}
	qaPath := filepath.Join(repositoryRoot, "testdata/eval/real_document_qa.json")
	qaContent, err := os.ReadFile(qaPath)
	if err != nil {
		return report, err
	}
	if digestHex(qaContent) != manifest.Dataset.QASHA256 || manifest.Dataset.ExpectedTermsDataVersion != "sha256:"+manifest.Dataset.QASHA256 {
		return report, fmt.Errorf("QA SHA-256 or expected-terms version differs from manifest")
	}
	var cases []qaCase
	if err := json.Unmarshal(qaContent, &cases); err != nil {
		return report, err
	}
	report.QAActual = len(cases)
	if report.QAActual != report.QAExpected {
		return report, fmt.Errorf("QA count=%d want=%d", report.QAActual, report.QAExpected)
	}
	worker, err := parser.NewPythonWorker(python, filepath.Join(repositoryRoot, "workers/parser-python/worker.py"))
	if err != nil {
		return report, err
	}
	router, err := parser.NewRouter(parser.NewGoParser(), worker)
	if err != nil {
		return report, err
	}
	documentChunker, err := chunker.New(chunker.Config{MinSize: manifest.Chunker.MinimumSize,
		TargetSize: manifest.Chunker.TargetSize, MaxSize: manifest.Chunker.MaximumSize})
	if err != nil {
		return report, err
	}
	contentByFile := make(map[string]string, len(manifest.Dataset.Documents))
	for _, expectedDocument := range manifest.Dataset.Documents {
		content, err := os.ReadFile(filepath.Join(assetRoot, filepath.FromSlash(expectedDocument.RelativePath)))
		if err != nil {
			return report, fmt.Errorf("read %s: %w", expectedDocument.Filename, err)
		}
		if digestHex(content) != expectedDocument.SHA256 {
			report.DocumentSHA256 = false
			return report, fmt.Errorf("document SHA-256 mismatch: %s", expectedDocument.Filename)
		}
		parse := func() (parser.ParsedDocument, []chunker.Draft, error) {
			parseContext, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			document, parseErr := router.Parse(parseContext, parser.ParseInput{Filename: expectedDocument.Filename, Content: content})
			if parseErr != nil {
				return parser.ParsedDocument{}, nil, parseErr
			}
			document, parseErr = parser.Normalize(document)
			if parseErr != nil {
				return parser.ParsedDocument{}, nil, parseErr
			}
			drafts, parseErr := documentChunker.Chunk(document)
			return document, drafts, parseErr
		}
		firstDocument, first, err := parse()
		if err != nil {
			return report, fmt.Errorf("first parse %s: %w", expectedDocument.Filename, err)
		}
		secondDocument, second, err := parse()
		if err != nil {
			return report, fmt.Errorf("second parse %s: %w", expectedDocument.Filename, err)
		}
		if !reflect.DeepEqual(firstDocument, secondDocument) || !reflect.DeepEqual(first, second) {
			return report, fmt.Errorf("parser/chunker output is not deterministic: %s", expectedDocument.Filename)
		}
		wantParser := manifest.Parser.DOCXStrategy
		if strings.EqualFold(expectedDocument.FileType, "pdf") {
			wantParser = manifest.Parser.PDFStrategy
		}
		if parser.ParserStrategyVersion(firstDocument) != wantParser ||
			parser.ParserWorkerVersion(firstDocument) != manifest.Parser.WorkerVersion ||
			parser.DocumentNormalizationStrategyVersion(firstDocument) != manifest.Parser.NormalizationStrategy {
			report.ParserVersion = false
			return report, fmt.Errorf("parser version mismatch: %s", expectedDocument.Filename)
		}
		versionID := ControlledVersionID(expectedDocument.Filename, expectedDocument.SHA256)
		if versionID != expectedDocument.VersionID || len(first) != len(expectedDocument.Chunks) {
			return report, fmt.Errorf("version identity or chunk count mismatch: %s", expectedDocument.Filename)
		}
		var combined strings.Builder
		for index, draft := range first {
			expected := expectedDocument.Chunks[index]
			chunkID := chunker.StableChunkID(versionID, draft.ChunkIndex, draft.ContentHash)
			if draft.ContentHash != expected.ContentHash {
				report.ContentHash = false
				return report, fmt.Errorf("content hash mismatch: %s chunk %d", expectedDocument.Filename, index)
			}
			if chunkID != expected.ID || chunkID != chunker.StableChunkID(versionID, second[index].ChunkIndex, second[index].ContentHash) {
				report.ChunkIDStability = false
				return report, fmt.Errorf("chunk ID mismatch: %s chunk %d", expectedDocument.Filename, index)
			}
			if draft.ChunkIndex != expected.Index || !reflect.DeepEqual(draft.PageStart, expected.PageStart) ||
				!reflect.DeepEqual(draft.PageEnd, expected.PageEnd) || !reflect.DeepEqual(draft.SectionPath, expected.SectionPath) {
				return report, fmt.Errorf("chunk structure mismatch: %s chunk %d", expectedDocument.Filename, index)
			}
			if !utf8.ValidString(draft.Content) {
				return report, fmt.Errorf("invalid Unicode: %s chunk %d", expectedDocument.Filename, index)
			}
			if draft.Metadata[parser.MetadataParserStrategyVersion] != wantParser ||
				draft.Metadata[parser.MetadataParserWorkerVersion] != manifest.Parser.WorkerVersion ||
				draft.Metadata[parser.MetadataNormalizationStrategyVersion] != manifest.Parser.NormalizationStrategy ||
				draft.Metadata["chunk_strategy_version"] != manifest.Chunker.StrategyVersion {
				report.ChunkerVersion = false
				return report, fmt.Errorf("chunk provenance mismatch: %s chunk %d", expectedDocument.Filename, index)
			}
			combined.WriteString(draft.Content)
		}
		contentByFile[expectedDocument.Filename] = compact(combined.String())
		report.DocumentsActual++
		report.ChunksActual += len(first)
	}
	if report.DocumentsActual != report.DocumentsExpected || report.ChunksActual != report.ChunksExpected {
		return report, fmt.Errorf("corpus=%d documents/%d chunks, want %d/%d", report.DocumentsActual,
			report.ChunksActual, report.DocumentsExpected, report.ChunksExpected)
	}
	for _, item := range cases {
		var source strings.Builder
		for _, filename := range item.RelevantFiles {
			source.WriteString(contentByFile[filename])
		}
		for _, term := range item.ExpectedTerms {
			if !strings.Contains(source.String(), compact(term)) {
				report.ExpectedTerms = false
				return report, fmt.Errorf("expected term %q is absent from relevant source chunks", term)
			}
		}
	}
	return report, nil
}

func digestHex(content []byte) string {
	digest := sha256.Sum256(content)
	return hex.EncodeToString(digest[:])
}

func validSHA256(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func compact(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, value)
}
