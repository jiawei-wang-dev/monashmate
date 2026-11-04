package baseline

type Manifest struct {
	SchemaVersion string     `json:"schema_version"`
	BaselineID    string     `json:"baseline_id"`
	Dataset       Dataset    `json:"dataset"`
	Parser        Parser     `json:"parser"`
	Chunker       Chunker    `json:"chunker"`
	Embedding     Embedding  `json:"embedding"`
	Retrieval     Retrieval  `json:"retrieval"`
	Evaluation    Evaluation `json:"evaluation"`
	Git           Git        `json:"git"`
}

type Dataset struct {
	DocumentCount            int        `json:"document_count"`
	ChunkCount               int        `json:"chunk_count"`
	QACount                  int        `json:"qa_count"`
	QASHA256                 string     `json:"qa_sha256"`
	ExpectedTermsDataVersion string     `json:"expected_terms_data_version"`
	Documents                []Document `json:"documents"`
}

type Document struct {
	RelativePath string  `json:"relative_path"`
	Filename     string  `json:"filename"`
	FileType     string  `json:"file_type"`
	SHA256       string  `json:"sha256"`
	VersionID    string  `json:"controlled_version_id"`
	Chunks       []Chunk `json:"chunks"`
}

type Chunk struct {
	Index       int      `json:"index"`
	ID          string   `json:"id"`
	ContentHash string   `json:"content_hash"`
	PageStart   *int     `json:"page_start,omitempty"`
	PageEnd     *int     `json:"page_end,omitempty"`
	SectionPath []string `json:"section_path"`
}

type Parser struct {
	PDFStrategy           string `json:"pdf_strategy"`
	DOCXStrategy          string `json:"docx_strategy"`
	NormalizationStrategy string `json:"normalization_strategy"`
	WorkerVersion         string `json:"worker_version"`
}

type Chunker struct {
	StrategyVersion string `json:"strategy_version"`
	MinimumSize     int    `json:"minimum_size"`
	TargetSize      int    `json:"target_size"`
	MaximumSize     int    `json:"maximum_size"`
	Overlap         int    `json:"overlap"`
	ChunkIDRule     string `json:"chunk_id_rule"`
	ContentHashRule string `json:"content_hash_rule"`
}

type Embedding struct {
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	Dimension    int    `json:"dimension"`
	InputVersion string `json:"input_version"`
}

type Retrieval struct {
	DefaultMode string `json:"default_mode"`
	BM25TopK    int    `json:"bm25_top_k"`
	DenseTopK   int    `json:"dense_top_k"`
	FusionTopK  int    `json:"fusion_top_k"`
	RerankTopK  int    `json:"rerank_top_k"`
	FinalTopN   int    `json:"final_top_n"`
	RRFK        int    `json:"rrf_k"`
	Analyzer    string `json:"analyzer"`
	Similarity  string `json:"similarity"`
}

type Evaluation struct {
	PostParserReport ReportReference    `json:"post_parser_report"`
	QualityReview    ReportReference    `json:"quality_review"`
	Metrics          map[string]Metrics `json:"metrics"`
}

type ReportReference struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type Metrics struct {
	RecallAt5    float64 `json:"recall_at_5"`
	MRR          float64 `json:"mrr"`
	NDCGAt5      float64 `json:"ndcg_at_5"`
	AverageMS    float64 `json:"average_latency_ms"`
	P95MS        float64 `json:"p95_latency_ms"`
	FailureRate  float64 `json:"failure_rate"`
	ScopeLeakage int     `json:"department_scope_leakage"`
}

type Git struct {
	RevisionAtCreation        string `json:"revision_at_creation"`
	ParserImplementationState string `json:"parser_implementation_state"`
	FinalCommit               string `json:"final_commit"`
}

type VerificationReport struct {
	BaselineID        string
	DocumentsActual   int
	DocumentsExpected int
	ChunksActual      int
	ChunksExpected    int
	QAActual          int
	QAExpected        int
	ParserVersion     bool
	ChunkerVersion    bool
	ContentHash       bool
	ChunkIDStability  bool
	DocumentSHA256    bool
	ExpectedTerms     bool
}
