package chunker

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/parser"
)

const StrategyVersion = "campus-v1"

var ErrInvalidConfig = errors.New("invalid campus chunker configuration")

type Config struct {
	TargetSize int
	MinSize    int
	MaxSize    int
}

func (c Config) Validate() error {
	if c.MinSize <= 0 || c.TargetSize < c.MinSize || c.MaxSize < c.TargetSize {
		return fmt.Errorf("%w: require 0 < min <= target <= max", ErrInvalidConfig)
	}
	return nil
}

type Draft struct {
	ChunkIndex  int
	Title       string
	Content     string
	SectionPath []string
	PageStart   *int
	PageEnd     *int
	ContentHash string
	CharCount   int
	Metadata    map[string]any
}

type Chunker struct{ config Config }

func New(config Config) (*Chunker, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	return &Chunker{config: config}, nil
}

type unit struct {
	content   string
	blockType parser.BlockType
	page      *int
}

type section struct {
	path  []string
	units []unit
}

func (c *Chunker) Chunk(document parser.ParsedDocument) ([]Draft, error) {
	sections := buildSections(document)
	result := make([]Draft, 0)
	for _, value := range sections {
		result = append(result, c.chunkSection(value)...)
	}
	for index := range result {
		result[index].ChunkIndex = index
		result[index].ContentHash = contentHash(result[index].Content)
		result[index].CharCount = utf8.RuneCountInString(result[index].Content)
		result[index].Metadata["chunk_strategy_version"] = StrategyVersion
		result[index].Metadata[parser.MetadataParserStrategyVersion] = parser.ParserStrategyVersion(document)
		result[index].Metadata[parser.MetadataParserWorkerVersion] = parser.ParserWorkerVersion(document)
		result[index].Metadata[parser.MetadataNormalizationStrategyVersion] = parser.DocumentNormalizationStrategyVersion(document)
	}
	if len(result) == 0 {
		return nil, parser.ErrEmptyDocument
	}
	return result, nil
}

func StableChunkID(versionID string, index int, hash string) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%s", versionID, StrategyVersion, index, hash)))
	// Fact IDs are capped at 64 bytes. A 240-bit digest remains ample while
	// retaining a readable type prefix.
	return "chk_" + hex.EncodeToString(digest[:])[:60]
}

func buildSections(document parser.ParsedDocument) []section {
	sections := make([]section, 0)
	currentKey := ""
	for _, block := range document.Blocks {
		if block.Type == parser.BlockHeading {
			continue
		}
		path := append([]string(nil), block.SectionPath...)
		if len(path) == 0 {
			path = []string{document.Title}
		}
		key := strings.Join(path, "\x00")
		if len(sections) == 0 || key != currentKey {
			sections = append(sections, section{path: path})
			currentKey = key
		}
		index := len(sections) - 1
		if block.Type == parser.BlockTable {
			sections[index].units = append(sections[index].units, unit{content: block.Content, blockType: block.Type, page: block.Page})
			continue
		}
		for _, value := range splitClauses(block.Content) {
			sections[index].units = append(sections[index].units, unit{content: value, blockType: block.Type, page: block.Page})
		}
	}
	return sections
}

func (c *Chunker) chunkSection(value section) []Draft {
	if len(value.units) == 0 {
		return nil
	}
	chunks := make([]Draft, 0)
	buffer := make([]unit, 0)
	headerSize := 0
	if len(value.path) > 0 {
		headerSize = utf8.RuneCountInString(value.path[len(value.path)-1]) + 1
	}
	bufferSize := headerSize
	flush := func() {
		if len(buffer) == 0 {
			return
		}
		chunks = append(chunks, draft(value.path, buffer))
		buffer = nil
		bufferSize = headerSize
	}

	for _, source := range value.units {
		if source.blockType == parser.BlockTable {
			flush()
			chunks = append(chunks, draft(value.path, []unit{source}))
			continue
		}
		contentMaximum := max(1, c.config.MaxSize-headerSize)
		contentMinimum := max(1, c.config.MinSize-headerSize)
		for _, piece := range c.splitOversized(source, contentMinimum, contentMaximum) {
			pieceSize := utf8.RuneCountInString(piece.content)
			separator := 0
			if len(buffer) > 0 {
				separator = 1
			}
			if len(buffer) > 0 && bufferSize+separator+pieceSize > c.config.MaxSize {
				flush()
			}
			buffer = append(buffer, piece)
			bufferSize += separator + pieceSize
			if bufferSize >= c.config.TargetSize {
				flush()
			}
		}
	}
	flush()
	return c.mergeShort(chunks)
}

func (c *Chunker) splitOversized(source unit, minimum, maximum int) []unit {
	if utf8.RuneCountInString(source.content) <= maximum {
		return []unit{source}
	}
	runes := []rune(source.content)
	result := make([]unit, 0)
	start := 0
	lastBoundary := -1
	for index, value := range runes {
		if strings.ContainsRune("。！？；.!?;\n", value) {
			lastBoundary = index + 1
		}
		if index-start+1 < maximum {
			continue
		}
		end := lastBoundary
		if end <= start || end-start < minimum {
			end = start + maximum
		}
		result = append(result, unit{content: strings.TrimSpace(string(runes[start:end])), blockType: source.blockType, page: source.page})
		start = end
		lastBoundary = -1
	}
	if start < len(runes) {
		result = append(result, unit{content: strings.TrimSpace(string(runes[start:])), blockType: source.blockType, page: source.page})
	}
	return result
}

func (c *Chunker) mergeShort(chunks []Draft) []Draft {
	if len(chunks) < 2 {
		return chunks
	}
	result := make([]Draft, 0, len(chunks))
	for _, current := range chunks {
		if len(result) == 0 {
			result = append(result, current)
			continue
		}
		previous := &result[len(result)-1]
		currentBody := current.Content
		if current.Title != "" {
			currentBody = strings.TrimPrefix(currentBody, current.Title+"\n")
		}
		combinedSize := utf8.RuneCountInString(previous.Content) + 1 + utf8.RuneCountInString(currentBody)
		if (previous.CharCount < c.config.MinSize || current.CharCount < c.config.MinSize) &&
			combinedSize <= c.config.MaxSize && !metadataBool(previous.Metadata, "has_table") && !metadataBool(current.Metadata, "has_table") {
			previous.Content += "\n" + currentBody
			previous.CharCount = utf8.RuneCountInString(previous.Content)
			previous.PageStart, previous.PageEnd = pageRange(previous.PageStart, previous.PageEnd, current.PageStart, current.PageEnd)
			previous.Metadata["block_types"] = mergeStrings(previous.Metadata["block_types"], current.Metadata["block_types"])
			continue
		}
		result = append(result, current)
	}
	return result
}

func draft(path []string, units []unit) Draft {
	values := make([]string, 0, len(units)+1)
	title := ""
	if len(path) > 0 {
		title = path[len(path)-1]
		values = append(values, title)
	}
	blockTypes := make(map[string]struct{})
	pages := make([]int, 0)
	hasTable := false
	for _, value := range units {
		if strings.TrimSpace(value.content) != "" && (len(values) == 0 || values[len(values)-1] != value.content) {
			values = append(values, value.content)
		}
		blockTypes[string(value.blockType)] = struct{}{}
		hasTable = hasTable || value.blockType == parser.BlockTable
		if value.page != nil {
			pages = append(pages, *value.page)
		}
	}
	types := make([]string, 0, len(blockTypes))
	for value := range blockTypes {
		types = append(types, value)
	}
	sort.Strings(types)
	var pageStart, pageEnd *int
	if len(pages) > 0 {
		sort.Ints(pages)
		start, end := pages[0], pages[len(pages)-1]
		pageStart, pageEnd = &start, &end
	}
	content := strings.TrimSpace(strings.Join(values, "\n"))
	return Draft{
		Title: title, Content: content, SectionPath: append([]string(nil), path...),
		PageStart: pageStart, PageEnd: pageEnd, ContentHash: contentHash(content),
		CharCount: utf8.RuneCountInString(content),
		Metadata:  map[string]any{"has_table": hasTable, "block_types": types},
	}
}

var clauseMarker = regexp.MustCompile(`第[一二三四五六七八九十百千万零〇两\d]+条|[一二三四五六七八九十百]+、|[（(][一二三四五六七八九十百\d]+[）)]|\d+[.、．]`)

func splitClauses(value string) []string {
	indices := clauseMarker.FindAllStringIndex(value, -1)
	starts := make([]int, 0, len(indices))
	for _, index := range indices {
		if index[0] == 0 || validClauseBoundary(value[:index[0]]) {
			starts = append(starts, index[0])
		}
	}
	if len(starts) <= 1 {
		return []string{value}
	}
	result := make([]string, 0, len(starts))
	if prefix := strings.TrimSpace(value[:starts[0]]); prefix != "" {
		result = append(result, prefix)
	}
	for index, start := range starts {
		end := len(value)
		if index+1 < len(starts) {
			end = starts[index+1]
		}
		if part := strings.TrimSpace(value[start:end]); part != "" {
			result = append(result, part)
		}
	}
	return result
}

func validClauseBoundary(prefix string) bool {
	for index := len(prefix); index > 0; {
		r, size := utf8.DecodeLastRuneInString(prefix[:index])
		index -= size
		if unicode.IsSpace(r) {
			continue
		}
		return strings.ContainsRune("。！？；：，;:,.!?", r)
	}
	return true
}

func contentHash(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func metadataBool(metadata map[string]any, key string) bool {
	value, _ := metadata[key].(bool)
	return value
}

func pageRange(firstStart, firstEnd, secondStart, secondEnd *int) (*int, *int) {
	values := make([]int, 0, 4)
	for _, value := range []*int{firstStart, firstEnd, secondStart, secondEnd} {
		if value != nil {
			values = append(values, *value)
		}
	}
	if len(values) == 0 {
		return nil, nil
	}
	sort.Ints(values)
	start, end := values[0], values[len(values)-1]
	return &start, &end
}

func mergeStrings(left, right any) []string {
	unique := make(map[string]struct{})
	for _, value := range []any{left, right} {
		if values, ok := value.([]string); ok {
			for _, item := range values {
				unique[item] = struct{}{}
			}
		}
	}
	result := make([]string, 0, len(unique))
	for value := range unique {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
