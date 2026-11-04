package chunker

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/parser"
)

func TestSplitClausesHandlesMultipleClausesOnOneLine(t *testing.T) {
	for _, input := range []string{
		"第一条 申请。第二条 审核。第十条 生效。",
		"一、申请。二、审核。三、归档。",
		"1. 申请。2、审核。（3）归档。",
	} {
		parts := splitClauses(input)
		if len(parts) != 3 {
			t.Fatalf("splitClauses(%q) = %#v", input, parts)
		}
	}
}

func TestChunkerPreservesSectionsPagesTablesAndDeterminism(t *testing.T) {
	chunker, err := New(Config{MinSize: 20, TargetSize: 40, MaxSize: 80})
	if err != nil {
		t.Fatal(err)
	}
	page1, page2 := 1, 2
	document := parser.ParsedDocument{Title: "退课办法", Metadata: map[string]any{
		parser.MetadataParserStrategyVersion:        parser.PDFParserStrategyVersion,
		parser.MetadataParserWorkerVersion:          parser.PythonWorkerStrategyVersion,
		parser.MetadataNormalizationStrategyVersion: parser.NormalizationStrategyVersion,
	}, Blocks: []parser.Block{
		{Type: parser.BlockHeading, Content: "第一章 总则", HeadingLevel: 1, SectionPath: []string{"退课办法", "第一章 总则"}},
		{Type: parser.BlockParagraph, Content: "第一条 这是完整申请条款。第二条 这是完整审核条款。", Page: &page1, SectionPath: []string{"退课办法", "第一章 总则"}},
		{Type: parser.BlockHeading, Content: "第二章 时间", HeadingLevel: 1, SectionPath: []string{"退课办法", "第二章 时间"}},
		{Type: parser.BlockTable, Content: "阶段 | 日期\n申请 | 7月10日", Page: &page2, SectionPath: []string{"退课办法", "第二章 时间"}},
	}}
	first, err := chunker.Chunk(document)
	if err != nil {
		t.Fatal(err)
	}
	second, err := chunker.Chunk(document)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("chunking is not deterministic")
	}
	if len(first) < 2 || reflect.DeepEqual(first[0].SectionPath, first[len(first)-1].SectionPath) {
		t.Fatalf("section boundary lost: %#v", first)
	}
	last := first[len(first)-1]
	if !strings.Contains(last.Content, "阶段 | 日期") || last.PageStart == nil || *last.PageStart != 2 || !metadataBool(last.Metadata, "has_table") {
		t.Fatalf("table/page metadata lost: %#v", last)
	}
	for index, chunk := range first {
		if chunk.ChunkIndex != index || len(chunk.ContentHash) != 64 || chunk.CharCount == 0 {
			t.Fatalf("invalid chunk %#v", chunk)
		}
		if StableChunkID("ver_test", index, chunk.ContentHash) != StableChunkID("ver_test", index, chunk.ContentHash) {
			t.Fatal("chunk ID is not deterministic")
		}
		if StableChunkID("ver_test", index, chunk.ContentHash) == StableChunkID("ver_other", index, chunk.ContentHash) {
			t.Fatal("chunk IDs must differ across versions")
		}
		if !metadataBool(chunk.Metadata, "has_table") && chunk.CharCount > 80 {
			t.Fatalf("non-table chunk exceeds configured max: %d", chunk.CharCount)
		}
		if chunk.Metadata[parser.MetadataParserStrategyVersion] != parser.PDFParserStrategyVersion ||
			chunk.Metadata[parser.MetadataParserWorkerVersion] != parser.PythonWorkerStrategyVersion ||
			chunk.Metadata[parser.MetadataNormalizationStrategyVersion] != parser.NormalizationStrategyVersion ||
			chunk.Metadata["chunk_strategy_version"] != StrategyVersion {
			t.Fatalf("version metadata = %#v", chunk.Metadata)
		}
	}
}

func TestChunkerKeepsOversizedTableWholeAndSplitsLongParagraph(t *testing.T) {
	chunker, _ := New(Config{MinSize: 20, TargetSize: 30, MaxSize: 50})
	document := parser.ParsedDocument{Title: "制度", Blocks: []parser.Block{
		{Type: parser.BlockParagraph, Content: strings.Repeat("长句子。", 40), SectionPath: []string{"制度"}},
		{Type: parser.BlockTable, Content: strings.Repeat("单元格 | 数据\n", 20), SectionPath: []string{"制度"}},
	}}
	chunks, err := chunker.Chunk(document)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) < 3 {
		t.Fatalf("chunks = %d", len(chunks))
	}
	if !metadataBool(chunks[len(chunks)-1].Metadata, "has_table") {
		t.Fatal("oversized table was not preserved as a table chunk")
	}
}

func TestChunkerPreservesUnicodeAcrossBlocksAndChunks(t *testing.T) {
	page := 3
	documentChunker, err := New(Config{MinSize: 10, TargetSize: 20, MaxSize: 30})
	if err != nil {
		t.Fatal(err)
	}
	document := parser.ParsedDocument{Title: "安全提示", Blocks: []parser.Block{
		{Type: parser.BlockParagraph, Content: "第一段中文连续文本完整结束。", Page: &page, SectionPath: []string{"安全提示"}},
		{Type: parser.BlockList, Content: "第二段要求杜绝围观风雨、涉水拍照。", Page: &page, SectionPath: []string{"安全提示"}},
	}}

	chunks, err := documentChunker.Chunk(document)
	if err != nil {
		t.Fatal(err)
	}
	combined := ""
	for _, chunk := range chunks {
		combined += chunk.Content
		if chunk.PageStart == nil || chunk.PageEnd == nil || *chunk.PageStart != page || *chunk.PageEnd != page {
			t.Fatalf("page information changed: %#v", chunk)
		}
	}
	if !strings.Contains(combined, "中文连续文本完整结束") || !strings.Contains(combined, "涉水拍照") {
		t.Fatalf("chunked content lost Unicode text: %q", combined)
	}
}
