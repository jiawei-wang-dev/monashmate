package ingestion

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/auth"
	campuscontext "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/context"
	campusdepartment "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/department"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/chunker"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/parser"
	campusevidence "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	campusgraph "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/graph"
	campuslearning "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/learning"
	campusmemory "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	campusretrieval "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	campusevaluation "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval/evaluation"
	campussession "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/rerank"
	mysqlmigrations "github.com/jiawei-wang-dev/WatchOps-Lite/migrations/mysql"
	"github.com/redis/go-redis/v9"
)

func TestRepresentativePDFAndDOCXPublishWithRealDependencies(t *testing.T) {
	dsn := os.Getenv("WATCHOPS_CAMPUS_MYSQL_TEST_DSN")
	redisAddress := os.Getenv("WATCHOPS_CAMPUS_REDIS_TEST_ADDR")
	elasticsearchAddress := os.Getenv("WATCHOPS_CAMPUS_ES_TEST_URL")
	assetRoot := os.Getenv("WATCHOPS_CAMPUS_ASSET_ROOT")
	python := os.Getenv("WATCHOPS_CAMPUS_PARSER_PYTHON")
	if dsn == "" || redisAddress == "" || elasticsearchAddress == "" || assetRoot == "" || python == "" {
		t.Skip("real ingestion pipeline requires MySQL, Redis, Elasticsearch, asset root, and parser Python environment")
	}
	driverConfig, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(driverConfig.DBName), "test") {
		t.Fatalf("integration database %q must contain test", driverConfig.DBName)
	}
	driverConfig.ParseTime = true
	db, err := sql.Open("mysql", driverConfig.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(10)
	t.Cleanup(func() { _ = db.Close() })
	testTimeout := 60 * time.Second
	if os.Getenv("WATCHOPS_LLM_REAL_E2E") == "1" {
		testTimeout = 12 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := mysqlmigrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	configuration := publishing.Config{
		StreamKey: "campus:test:ingestion:" + suffix, DeadLetterKey: "campus:test:ingestion:dlq:" + suffix,
		ConsumerGroup: "campus-test-ingestion-" + suffix, ConsumerName: "ingestion-worker",
		RelayBatchSize: 10, WorkerBatchSize: 10, BulkSize: 100, MaxAttempts: 5,
		RelayPoll: 100 * time.Millisecond, WorkerBlock: 200 * time.Millisecond,
		ClaimIdle: time.Second, BaseBackoff: 10 * time.Millisecond, MaxBackoff: time.Second,
		ShutdownTimeout: 10 * time.Second,
	}
	redisClient := redis.NewClient(&redis.Options{Addr: redisAddress, DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second})
	t.Cleanup(func() {
		_ = redisClient.Del(context.Background(), configuration.StreamKey, configuration.DeadLetterKey).Err()
		_ = redisClient.Close()
	})
	if err := redisClient.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}

	esClient, err := elasticsearchplatform.New(elasticsearchplatform.Config{Addresses: []string{elasticsearchAddress}, RequestTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = esClient.Close(context.Background()) })
	indexName := "monashmate-campus-ingestion-test-" + suffix
	t.Cleanup(func() {
		response, deleteErr := esClient.Do(context.Background(), elasticsearchplatform.Request{Method: http.MethodDelete, Path: "/" + indexName})
		if deleteErr == nil {
			response.Body.Close()
		}
	})
	const testEmbeddingDimension = 8
	indexStore, err := publishing.NewElasticsearchStoreWithVector(esClient, indexName, testEmbeddingDimension)
	if err != nil {
		t.Fatal(err)
	}
	if err := indexStore.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}

	repositoryRoot := ingestionRepositoryRoot(t)
	workerParser, err := parser.NewPythonWorker(python, filepath.Join(repositoryRoot, "workers/parser-python/worker.py"))
	if err != nil {
		t.Fatal(err)
	}
	router, err := parser.NewRouter(parser.NewGoParser(), workerParser)
	if err != nil {
		t.Fatal(err)
	}
	documentChunker, err := chunker.New(chunker.Config{MinSize: 300, TargetSize: 450, MaxSize: 600})
	if err != nil {
		t.Fatal(err)
	}
	factStore, err := fact.NewMySQLStore(db)
	if err != nil {
		t.Fatal(err)
	}
	factService, err := fact.NewService(factStore)
	if err != nil {
		t.Fatal(err)
	}
	ingestionService, err := NewService(router, documentChunker, factService, Config{MaxDocumentBytes: 20 << 20, ParserTimeout: 30 * time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}

	fixtures := []struct {
		filename     string
		relativePath string
		department   fact.DepartmentID
	}{
		{filename: "中法宿舍行李寄存承诺书.docx", relativePath: "department_files/中法学院/中法宿舍行李寄存承诺书.docx", department: fact.DepartmentZFXY},
		{filename: "开题答辩分组安排.docx", relativePath: "department_files/中法学院/开题答辩分组安排.docx", department: fact.DepartmentZFXY},
		{filename: "心理测评操作说明.pdf", relativePath: "department_files/中法学院/心理测评操作说明.pdf", department: fact.DepartmentZFXY},
		{filename: "研究生开题报告通知-中法未来.docx", relativePath: "department_files/中法学院/研究生开题报告通知-中法未来.docx", department: fact.DepartmentZFXY},
		{filename: "关于校园防汛应急响应措施的通知.docx", relativePath: "department_files/后勤与安全保卫部/关于校园防汛应急响应措施的通知.docx", department: fact.DepartmentHQAQ},
		{filename: "关于防御第9号超强台风“巴威”的安全提示(1)(1).pdf", relativePath: "department_files/后勤与安全保卫部/关于防御第9号超强台风“巴威”的安全提示(1)(1).pdf", department: fact.DepartmentHQAQ},
		{filename: "暴雨天气致全体师生的温馨提醒.docx", relativePath: "department_files/后勤与安全保卫部/暴雨天气致全体师生的温馨提醒.docx", department: fact.DepartmentHQAQ},
	}
	results := make([]Result, 0, len(fixtures))
	documentIDsByFilename := make(map[string]string, len(fixtures))
	for index, fixture := range fixtures {
		content, err := os.ReadFile(filepath.Join(assetRoot, filepath.FromSlash(fixture.relativePath)))
		if err != nil {
			t.Fatal(err)
		}
		result, err := ingestionService.IngestDocument(ctx, Command{
			CreateDocument: true, DocumentID: fmt.Sprintf("doc_ingest_%d_%s", index, suffix),
			DepartmentID: fixture.department, Title: strings.TrimSuffix(fixture.filename, filepath.Ext(fixture.filename)),
			DocumentType: "controlled_sample", SourceType: "phase4_integration",
			VersionID: fmt.Sprintf("ver_ingest_%d_%s", index, suffix), VersionLabel: "1.0",
			SourceFilename: fixture.filename, Content: bytes.NewReader(content),
		})
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, result)
		documentIDsByFilename[fixture.filename] = result.DocumentID
		if _, err := ingestionService.IngestDocument(ctx, Command{
			DocumentID: result.DocumentID, DepartmentID: fixture.department, VersionLabel: "duplicate",
			SourceFilename: fixture.filename, Content: bytes.NewReader(content),
		}); !errors.Is(err, fact.ErrDuplicateSourceHash) {
			t.Fatalf("duplicate source error = %v", err)
		}
	}
	t.Cleanup(func() { cleanupIngestionRows(db, results) })

	publishingStore, err := publishing.NewMySQLStore(db)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := publishing.NewRedisStream(redisClient, configuration)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.EnsureGroup(ctx); err != nil {
		t.Fatal(err)
	}
	relay, err := publishing.NewRelay(publishingStore, stream, configuration, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := relay.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	testEmbedder, err := embedding.NewDeterministic(testEmbeddingDimension)
	if err != nil {
		t.Fatal(err)
	}
	processor, err := publishing.NewProcessorWithEmbedding(publishingStore, indexStore, factService, testEmbedder,
		publishing.EmbeddingOptions{Model: "deterministic-integration-test-only", Dimension: testEmbeddingDimension, BatchSize: 16}, configuration.BulkSize)
	if err != nil {
		t.Fatal(err)
	}
	worker, err := publishing.NewWorker(stream, publishingStore, processor, configuration, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}

	for index, result := range results {
		document, err := factService.GetDocument(ctx, result.DocumentID)
		if err != nil || document.DepartmentID != fixtures[index].department {
			t.Fatalf("document = %#v, error = %v", document, err)
		}
		version, err := factService.GetVersion(ctx, result.VersionID)
		if err != nil {
			t.Fatal(err)
		}
		if version.Status != fact.VersionActive || version.SourceFilename != fixtures[index].filename || version.SourceSHA256 != result.SourceSHA256 {
			t.Fatalf("version = %#v", version)
		}
		var chunkCount int
		var strategy string
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*), MIN(JSON_UNQUOTE(JSON_EXTRACT(metadata, '$.chunk_strategy_version'))) FROM campus_chunks WHERE version_id = ?`, result.VersionID).Scan(&chunkCount, &strategy); err != nil {
			t.Fatal(err)
		}
		if chunkCount != result.ChunkCount || strategy != chunker.StrategyVersion {
			t.Fatalf("MySQL chunks = %d strategy = %q result = %#v", chunkCount, strategy, result)
		}
		indexed, err := indexStore.CountByVersion(ctx, result.VersionID)
		if err != nil || indexed != int64(result.ChunkCount) {
			t.Fatalf("ES chunks = %d, error = %v", indexed, err)
		}
		var outboxStatus fact.OutboxStatus
		if err := db.QueryRowContext(ctx, `SELECT status FROM campus_outbox_events WHERE id = ?`, result.OutboxEventID).Scan(&outboxStatus); err != nil || outboxStatus != fact.OutboxProcessed {
			t.Fatalf("outbox = %s, error = %v", outboxStatus, err)
		}
	}
	totalChunks := 0
	for _, result := range results {
		totalChunks += result.ChunkCount
	}
	if len(results) != 7 || totalChunks != 25 {
		t.Fatalf("controlled Campus corpus = %d documents / %d chunks, want 7 / 25", len(results), totalChunks)
	}
	if pending, err := stream.PendingCount(ctx); err != nil || pending != 0 {
		t.Fatalf("stream pending = %d, error = %v", pending, err)
	}

	datasetFile, err := os.Open(filepath.Join(repositoryRoot, "testdata/eval/real_document_qa.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer datasetFile.Close()
	cases, err := campusevaluation.Load(datasetFile)
	if err != nil {
		t.Fatal(err)
	}
	if apiKey := os.Getenv("SILICONFLOW_API_KEY"); apiKey != "" {
		t.Run("siliconflow_bge_m3_real_gate", func(t *testing.T) {
			runSiliconFlowEmbeddingGate(t, esClient, publishingStore, factService, results, cases, suffix, apiKey)
		})
	} else {
		t.Log("SILICONFLOW_API_KEY is not set; real BGE-M3 rebuild and retrieval evaluation not run")
	}
	candidateStore, err := campusretrieval.NewElasticsearchStore(esClient, indexName,
		"deterministic-integration-test-only", testEmbeddingDimension)
	if err != nil {
		t.Fatal(err)
	}
	composite, _ := rerank.NewComposite(nil, rerank.NewRuleBased())
	experiments := []struct {
		name   string
		mode   campusretrieval.Mode
		ranker rerank.Reranker
	}{
		{name: "bm25", mode: campusretrieval.ModeBM25},
		{name: "dense_test_double", mode: campusretrieval.ModeDense},
		{name: "hybrid_pre_rerank_test_double", mode: campusretrieval.ModeHybrid},
		{name: "hybrid_rerank_test_double", mode: campusretrieval.ModeHybrid, ranker: composite},
	}
	for _, experiment := range experiments {
		retrievalService, err := campusretrieval.NewService(candidateStore, factService, testEmbedder, experiment.ranker,
			campusretrieval.Config{Mode: experiment.mode, BM25TopK: 20, DenseTopK: 20, FusionTopK: 30,
				RerankTopK: 20, FinalTopN: 5, RRFK: 60,
				EmbeddingModel: "deterministic-integration-test-only", EmbeddingDimension: testEmbeddingDimension})
		if err != nil {
			t.Fatal(err)
		}
		var departmentRunner *campusdepartment.Runner
		if experiment.mode == campusretrieval.ModeBM25 {
			departmentRunner = newIntegrationDepartmentRunner(t, retrievalService, factService, nil, nil)
		}
		caseResults := make(map[string][]campusretrieval.Result, len(cases))
		for _, item := range cases {
			asOf := time.Now().UTC()
			response, err := retrievalService.Retrieve(ctx, campusretrieval.Request{Query: item.Query,
				AllowedDepartments: []fact.DepartmentID{item.DepartmentID}, AsOf: asOf, Mode: experiment.mode})
			if err != nil {
				t.Fatalf("%s case %s: %v", experiment.name, item.ID, err)
			}
			caseResults[item.ID] = response.Results
			if experiment.mode == campusretrieval.ModeBM25 {
				evidenceProcessor, newErr := campusevidence.NewProcessor(factService, campusevidence.ScoringPolicy{})
				if newErr != nil {
					t.Fatal(newErr)
				}
				report, processErr := evidenceProcessor.Process(ctx, campusevidence.ProcessRequest{
					Evidence:           campusevidence.FromRetrieval(response.Results, item.ID),
					AllowedDepartments: []fact.DepartmentID{item.DepartmentID}, AsOf: asOf,
					Requirements: []campusevidence.CoverageRequirement{{Key: item.ID, Required: true, DepartmentID: item.DepartmentID}},
				})
				if processErr != nil {
					t.Fatalf("BM25 evidence governance case %s: %v", item.ID, processErr)
				}
				if !report.Coverage.Complete || len(report.CitationAllowlist) == 0 || len(report.ValidEvidence) != len(response.Results) {
					t.Fatalf("BM25 evidence governance case %s: results=%d valid=%d allowlist=%d coverage=%#v rejected=%#v",
						item.ID, len(response.Results), len(report.ValidEvidence), len(report.CitationAllowlist), report.Coverage, report.RejectedEvidence)
				}
				contextAssembler, newErr := campuscontext.NewAssembler(campuscontext.Config{MaxCharacters: 12000, SingleItemMaxRunes: 1200})
				if newErr != nil {
					t.Fatal(newErr)
				}
				bundle, contextErr := contextAssembler.Build(campuscontext.Input{HardRules: []string{"Use current verified campus evidence."},
					CurrentQuery: item.Query, EvidenceReport: report,
					Memories: []campusmemory.Candidate{{ID: "stale-org-" + item.ID, Type: campusmemory.TypeOrganization,
						Content: "outdated organization summary", Keys: []string{item.ID}, Valid: true,
						DepartmentID: item.DepartmentID, Provenance: campusmemory.Provenance{Type: campusmemory.ProvenanceOrganization}}}})
				if contextErr != nil || len(bundle.Evidence) == 0 || len(bundle.OrganizationMemory) != 0 ||
					!strings.Contains(campuscontext.Render(bundle), string(bundle.Evidence[0].ID)) {
					t.Fatalf("BM25 evidence-to-context case %s: bundle=%#v error=%v", item.ID, bundle, contextErr)
				}
				departmentResult, runErr := departmentRunner.Run(ctx, integrationDepartmentTask(item.ID,
					item.Query, item.DepartmentID, asOf, false))
				if runErr != nil || departmentResult.Status != campusdepartment.StatusSuccess ||
					departmentResult.StopReason != campusdepartment.StopCoverageSatisfied ||
					!departmentResult.RequirementCoverage.Complete || len(departmentResult.ToolRuns) != 0 {
					t.Fatalf("BM25 DepartmentRunner fast path case %s: result=%#v error=%v", item.ID, departmentResult, runErr)
				}
			}
		}
		if experiment.mode == campusretrieval.ModeBM25 {
			tool := &integrationDepartmentTool{}
			chatModel := &integrationDepartmentModel{response: schema.AssistantMessage("", []schema.ToolCall{{
				ID: "call-directory", Type: "function", Function: schema.FunctionCall{Name: tool.Name(),
					Arguments: `{"query":"structured contact","department_id":"dept_zfxy","requirement_keys":["tool-only"],"limit":1}`},
			}})}
			toolRunner := newIntegrationDepartmentRunner(t, retrievalService, factService, []campusdepartment.Tool{tool}, chatModel)
			departmentResult, runErr := toolRunner.Run(ctx, integrationDepartmentTask("tool-only",
				cases[0].Query, fact.DepartmentZFXY, time.Now().UTC(), true))
			if runErr != nil || departmentResult.Status != campusdepartment.StatusSuccess ||
				departmentResult.StopReason != campusdepartment.StopCoverageSatisfied ||
				len(departmentResult.Trace.EvidenceAdded) != 1 || !departmentResult.RequirementCoverage.Complete {
				t.Fatalf("real retrieval plus deterministic tool DepartmentRunner: result=%#v error=%v", departmentResult, runErr)
			}
			runCampusGlobalGraphIntegration(t, ctx, db, redisClient, factService, retrievalService,
				departmentRunner, cases, suffix)
			if os.Getenv("WATCHOPS_LLM_REAL_E2E") == "1" {
				runRealLLMGlobalGraphEvaluation(t, ctx, factService, retrievalService, departmentRunner, cases,
					documentIDsByFilename, suffix)
			} else {
				t.Log("real LLM Global Graph evaluation requires WATCHOPS_LLM_REAL_E2E=1")
			}
		}
		metrics := campusevaluation.Calculate(cases, caseResults)
		encoded, _ := json.Marshal(metrics)
		t.Logf("controlled 10-QA evaluation %s (deterministic vectors are test doubles, not semantic quality): %s", experiment.name, encoded)
		if experiment.mode == campusretrieval.ModeBM25 && metrics.RecallAt5 == 0 {
			t.Fatal("BM25 failed to retrieve any relevant controlled source")
		}
	}
}

type integrationDepartmentModel struct{ response *schema.Message }

func (m *integrationDepartmentModel) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	return m.response, nil
}

func (m *integrationDepartmentModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("stream is not used by the integration fake model")
}

func (m *integrationDepartmentModel) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return m, nil
}

type integrationDepartmentTool struct{}

func (*integrationDepartmentTool) Name() string { return "campus_directory_read" }
func (*integrationDepartmentTool) Description() string {
	return "read a deterministic department directory entry"
}
func (*integrationDepartmentTool) Timeout() time.Duration { return time.Second }
func (*integrationDepartmentTool) Execute(ctx context.Context, toolContext campusdepartment.ToolContext,
	_ campusdepartment.ToolArguments) (campusdepartment.ToolResult, error) {
	select {
	case <-ctx.Done():
		return campusdepartment.ToolResult{}, ctx.Err()
	default:
	}
	return campusdepartment.ToolResult{Summary: "department directory lookup",
		Evidence: []campusevidence.ToolEvidenceInput{{ResourceID: "directory:dept_zfxy",
			DepartmentID: toolContext.DepartmentID, Title: "Department directory",
			Content: "The controlled department directory entry is available.", ObservedAt: time.Now().UTC(),
			RequirementKeys: []string{"tool-only"}}}}, nil
}

func newIntegrationDepartmentRunner(t *testing.T, retriever campusdepartment.Retriever,
	validator campusevidence.FactValidator, tools []campusdepartment.Tool,
	chatModel model.ToolCallingChatModel) *campusdepartment.Runner {
	t.Helper()
	configs, err := campusdepartment.NewConfigRegistry([]campusdepartment.DepartmentConfig{
		{DepartmentID: fact.DepartmentZFXY, Name: "中法学院", AllowedScope: []fact.DepartmentID{fact.DepartmentZFXY},
			ToolAllowlist: integrationToolAllowlist(tools), RetrievalMode: campusretrieval.ModeBM25},
		{DepartmentID: fact.DepartmentHQAQ, Name: "后勤与安全保卫部", AllowedScope: []fact.DepartmentID{fact.DepartmentHQAQ},
			RetrievalMode: campusretrieval.ModeBM25},
	})
	if err != nil {
		t.Fatal(err)
	}
	toolRegistry, err := campusdepartment.NewToolRegistry(tools)
	if err != nil {
		t.Fatal(err)
	}
	evidenceProcessor, err := campusevidence.NewProcessor(validator, campusevidence.ScoringPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	contextAssembler, err := campuscontext.NewAssembler(campuscontext.Config{MaxCharacters: 12000, SingleItemMaxRunes: 1200})
	if err != nil {
		t.Fatal(err)
	}
	runner, err := campusdepartment.NewRunner(configs, toolRegistry, retriever, evidenceProcessor, contextAssembler, chatModel)
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func integrationToolAllowlist(tools []campusdepartment.Tool) []string {
	result := make([]string, 0, len(tools))
	for _, tool := range tools {
		result = append(result, tool.Name())
	}
	return result
}

func integrationDepartmentTask(taskID, query string, departmentID fact.DepartmentID, asOf time.Time,
	toolOnly bool) campusdepartment.DepartmentTask {
	task := campusdepartment.DepartmentTask{TaskID: taskID, DepartmentID: departmentID,
		UserID: "integration-user", Principal: auth.Principal{UserID: "integration-user", Role: auth.RoleStudent,
			DepartmentScope: auth.NewDepartmentScope(true, nil)}, Query: query, RequirementKeys: []string{taskID},
		AllowedDepartments: []fact.DepartmentID{departmentID}, AsOf: asOf}
	if toolOnly {
		task.RequirementKeys = []string{"tool-only"}
		task.ToolRequirementKeys = []string{"tool-only"}
	}
	return task
}

type integrationClarificationIntent struct{}

func (integrationClarificationIntent) Recognize(context.Context, campusgraph.IntentModelInput) (campusgraph.IntentProposal, error) {
	return campusgraph.IntentProposal{Type: campusgraph.IntentKnowledgeQuery, RequiredSlots: []string{"program"},
		Confidence: .9, ReasonCode: "integration_missing_slot"}, nil
}

func runCampusGlobalGraphIntegration(t *testing.T, ctx context.Context, db *sql.DB, redisClient *redis.Client,
	factService *fact.Service, retrievalService *campusretrieval.Service, departmentRunner *campusdepartment.Runner,
	cases []campusevaluation.Case, suffix string) {
	t.Helper()
	configs, err := campusdepartment.NewConfigRegistry([]campusdepartment.DepartmentConfig{
		{DepartmentID: fact.DepartmentZFXY, Name: "中法学院", AllowedScope: []fact.DepartmentID{fact.DepartmentZFXY},
			RetrievalMode: campusretrieval.ModeBM25},
		{DepartmentID: fact.DepartmentHQAQ, Name: "后勤与安全保卫部", AllowedScope: []fact.DepartmentID{fact.DepartmentHQAQ},
			RetrievalMode: campusretrieval.ModeBM25},
	})
	if err != nil {
		t.Fatal(err)
	}
	fanout, err := campusdepartment.NewFanout(departmentRunner, campusdepartment.FanoutConfig{
		MaxConcurrentDepartments: 2, GlobalTimeout: 20 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	contextAssembler, err := campuscontext.NewAssembler(campuscontext.Config{MaxCharacters: 16000, SingleItemMaxRunes: 1600})
	if err != nil {
		t.Fatal(err)
	}
	sessionStore, err := campussession.NewRedisStore(redisClient, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	sessionService, err := campussession.NewService(sessionStore)
	if err != nil {
		t.Fatal(err)
	}
	memoryStore, err := campusmemory.NewMySQLStore(db)
	if err != nil {
		t.Fatal(err)
	}
	memoryService, err := campusmemory.NewService(memoryStore, factService,
		campusmemory.Limits{Episodic: 3, User: 3, Organization: 5, MaxItemRunes: 1200})
	if err != nil {
		t.Fatal(err)
	}
	models := campusgraph.DeterministicModels{}
	learningStore, err := campuslearning.NewMySQLStore(db)
	if err != nil {
		t.Fatal(err)
	}
	learningService, err := campuslearning.NewService(learningStore, nil)
	if err != nil {
		t.Fatal(err)
	}
	newRuntime := func(intentModel campusgraph.IntentModel) *campusgraph.Runtime {
		runtime, newErr := campusgraph.NewRuntime(ctx, intentModel, models, models, nil, sessionService, memoryService,
			fanout, contextAssembler, configs, nil, campusgraph.Config{Timeout: 30 * time.Second,
				RetryBudget: campusgraph.GlobalRetryBudget{MaxSynthesisRetries: 1},
				VerificationPolicy: campusgraph.VerificationPolicy{HITLOnConflict: true,
					HITLOnHighRiskMissing: true, HITLOnSemanticUncertain: true},
				MemoryLimits:  campusmemory.Query{EpisodicLimit: 3, UserLimit: 3, OrganizationLimit: 5},
				BusinessTrace: learningService, StrategyVersions: campusgraph.DefaultStrategyVersions(),
				TraceRetention: 30 * 24 * time.Hour})
		if newErr != nil {
			t.Fatal(newErr)
		}
		return runtime
	}
	runtime := newRuntime(models)
	principal := auth.Principal{UserID: "phase9-global-" + suffix, Role: auth.RoleStudent,
		DepartmentScope: auth.NewDepartmentScope(true, nil)}
	sessionIDs := make([]string, 0, len(cases)+3)
	traceIDs := []string{}
	replayCaseIDs := []string{}
	var feedbackID, candidateID, regressionRunID string
	defer func() {
		keys := make([]string, 0, len(sessionIDs))
		for _, sessionID := range sessionIDs {
			keys = append(keys, "campus:session_focus:"+sessionID)
		}
		if len(keys) > 0 {
			_ = redisClient.Del(context.Background(), keys...).Err()
		}
		cleanupPhase10Rows(db, regressionRunID, replayCaseIDs, candidateID, feedbackID, traceIDs)
	}()
	var firstResult campusgraph.CampusFinalResult
	for index, item := range cases {
		sessionID := fmt.Sprintf("phase9-e2e-%d-%s", index, suffix)
		sessionIDs = append(sessionIDs, sessionID)
		result, runErr := runtime.Run(ctx, campusgraph.Request{RequestID: "phase9-" + item.ID,
			SessionID: sessionID, Principal: principal, RawQuery: item.Query,
			StructuredInput: campusgraph.StructuredInput{RequestedDepartments: []fact.DepartmentID{item.DepartmentID}},
			AsOf:            time.Now().UTC()})
		if runErr != nil || result.Outcome != campusgraph.OutcomeAnswered || !result.Verification.Passed || len(result.Citations) == 0 {
			t.Fatalf("Phase 9 real single-department case %s: result=%#v error=%v", item.ID, result, runErr)
		}
		traceIDs = append(traceIDs, result.TraceID)
		if index == 0 {
			firstResult = result
		}
	}
	var zfxyCase, hqaqCase *campusevaluation.Case
	for index := range cases {
		if cases[index].DepartmentID == fact.DepartmentZFXY && zfxyCase == nil {
			zfxyCase = &cases[index]
		}
		if cases[index].DepartmentID == fact.DepartmentHQAQ && hqaqCase == nil {
			hqaqCase = &cases[index]
		}
	}
	if zfxyCase == nil || hqaqCase == nil {
		t.Fatal("controlled QA must include both document departments")
	}
	multiSession := "phase9-e2e-multi-" + suffix
	sessionIDs = append(sessionIDs, multiSession)
	multi, err := runtime.Run(ctx, campusgraph.Request{RequestID: "phase9-multi-" + suffix, SessionID: multiSession,
		Principal: principal, RawQuery: zfxyCase.Query + "，同时" + hqaqCase.Query,
		StructuredInput: campusgraph.StructuredInput{RequestedDepartments: []fact.DepartmentID{fact.DepartmentZFXY, fact.DepartmentHQAQ}},
		AsOf:            time.Now().UTC()})
	if err != nil || multi.Outcome != campusgraph.OutcomeAnswered || len(multi.DepartmentIDs) != 2 || len(multi.Citations) < 2 {
		t.Fatalf("Phase 9 real multi-department result=%#v error=%v", multi, err)
	}
	traceIDs = append(traceIDs, multi.TraceID)
	clarifySession := "phase9-e2e-clarify-" + suffix
	sessionIDs = append(sessionIDs, clarifySession)
	clarification, err := newRuntime(integrationClarificationIntent{}).Run(ctx, campusgraph.Request{
		RequestID: "phase9-clarify-" + suffix, SessionID: clarifySession, Principal: principal,
		RawQuery: "请问申请要求？", AsOf: time.Now().UTC()})
	if err != nil || clarification.Outcome != campusgraph.OutcomeClarification || clarification.Route != nil {
		t.Fatalf("Phase 9 real clarification result=%#v error=%v", clarification, err)
	}
	traceIDs = append(traceIDs, clarification.TraceID)
	incompleteSession := "phase9-e2e-incomplete-" + suffix
	sessionIDs = append(sessionIDs, incompleteSession)
	incomplete, err := runtime.Run(ctx, campusgraph.Request{RequestID: "phase9-incomplete-" + suffix,
		SessionID: incompleteSession, Principal: principal, RawQuery: "no_matching_term_" + suffix,
		StructuredInput: campusgraph.StructuredInput{RequestedDepartments: []fact.DepartmentID{fact.DepartmentHQAQ}},
		AsOf:            time.Now().UTC()})
	if err != nil || incomplete.Outcome != campusgraph.OutcomeLimited || incomplete.Verification.Outcome != campusgraph.VerificationLimited {
		t.Fatalf("Phase 9 real incomplete coverage result=%#v error=%v", incomplete, err)
	}
	traceIDs = append(traceIDs, incomplete.TraceID)

	trace, err := learningStore.GetTrace(ctx, firstResult.TraceID)
	if err != nil || trace.Status != "completed" || len(trace.Snapshot.Evidence) == 0 {
		t.Fatalf("Phase 10 persisted trace = %#v / %v", trace, err)
	}
	events, err := learningStore.ListTraceEvents(ctx, firstResult.TraceID)
	if err != nil || len(events) < 8 {
		t.Fatalf("Phase 10 trace events = %d / %v", len(events), err)
	}
	claimID := trace.Snapshot.Synthesis.Claims[0].ClaimID
	feedback, attributions, err := learningService.CreateFeedback(ctx, principal, campuslearning.FeedbackInput{
		TraceID: firstResult.TraceID, ResponseID: firstResult.ResponseID, Type: campuslearning.FeedbackNotHelpful,
		Reason: campuslearning.ReasonIncorrect, EvidenceIDs: []campusevidence.EvidenceID{firstResult.Citations[0].EvidenceID},
		ClaimIDs: []string{claimID}}, campuslearning.AttributionSignals{GeneratedClaimWrong: true})
	if err != nil || len(attributions) != 1 || attributions[0].Gap != campuslearning.GapGeneration {
		t.Fatalf("Phase 10 feedback = %#v / %#v / %v", feedback, attributions, err)
	}
	feedbackID = feedback.ID
	candidate, err := learningService.CreateCandidateFromFeedback(ctx, principal, feedback.ID,
		"integration-synthesis-v2", "integration:deterministic", "validate grounded synthesis candidate")
	if err != nil {
		t.Fatal(err)
	}
	candidateID = candidate.ID
	replayCase, err := learningService.CreateReplayFromTrace(ctx, principal, firstResult.TraceID,
		"phase10-trace-"+suffix, campuslearning.ReplayCurrentPolicy)
	if err != nil {
		t.Fatal(err)
	}
	replayCaseIDs = append(replayCaseIDs, replayCase.ID)
	admin := auth.Principal{UserID: "phase10-admin", Role: auth.RoleSystemAdmin, IsSystemAdmin: true,
		DepartmentScope: auth.NewDepartmentScope(true, nil)}
	if err := learningService.UpdateReplayStatus(ctx, admin, replayCase.ID, campuslearning.ReplayApproved); err != nil {
		t.Fatal(err)
	}
	replayCase.Status = campuslearning.ReplayApproved
	replayResult, err := learningService.RunReplay(ctx, runtime, replayCase)
	if err != nil || !replayResult.Passed {
		t.Fatalf("Phase 10 real replay = %#v / %v", replayResult, err)
	}
	regression, regressionResults, err := learningService.RunRegression(ctx, campuslearning.RegressionRequest{
		SuiteName: replayCase.SuiteName, SuiteVersion: "v1", BaselineVersion: "deterministic-v1",
		CandidateID: candidate.ID, CandidateVersion: candidate.Version, Baseline: runtime, Candidate: runtime,
		Policy: campuslearning.GuardrailPolicy{NoCorrectnessRegression: true, CitationMustNotDrop: true,
			CoverageMustNotDrop: true, MaxScopeViolations: 0, MaxLatencyIncreaseMS: 5000, MaxToolCalls: 3}})
	if err != nil || !regression.Passed || len(regressionResults) != 1 {
		t.Fatalf("Phase 10 real regression = %#v / %#v / %v", regression, regressionResults, err)
	}
	regressionRunID = regression.ID

	fixture, err := os.Open(filepath.Join(ingestionRepositoryRoot(t), "testdata/eval/real_document_qa.json"))
	if err != nil {
		t.Fatal(err)
	}
	qaReplay, err := campuslearning.LoadQAFixture(fixture, "campus-core-v1", principal, time.Now().UTC())
	_ = fixture.Close()
	if err != nil || len(qaReplay) != 10 {
		t.Fatalf("Phase 10 QA adapter = %d / %v", len(qaReplay), err)
	}
	coreCases := append(qaReplay, campuslearning.Phase9StructuredCases("campus-core-v1", principal, time.Now().UTC())...)
	for index := range coreCases {
		coreCases[index].ID += "-" + suffix
		created, createErr := learningService.CreateReplayCase(ctx, admin, coreCases[index])
		if createErr != nil {
			t.Fatal(createErr)
		}
		replayCaseIDs = append(replayCaseIDs, created.ID)
	}
	t.Logf("Phase 9 global graph E2E passed with real MySQL/Redis/Elasticsearch: single=%d multi=1 clarification=1 incomplete=1", len(cases))
	t.Logf("Phase 10 learning E2E passed: trace=1 feedback=1 attribution=1 replay=1 regression=1 core_suite_cases=%d", len(coreCases))
}

func cleanupPhase10Rows(db *sql.DB, runID string, replayIDs []string, candidateID, feedbackID string, traceIDs []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if runID != "" {
		_, _ = db.ExecContext(ctx, `DELETE FROM campus_regression_results WHERE run_id = ?`, runID)
		_, _ = db.ExecContext(ctx, `DELETE FROM campus_regression_runs WHERE id = ?`, runID)
	}
	for _, id := range replayIDs {
		_, _ = db.ExecContext(ctx, `DELETE FROM campus_replay_cases WHERE id = ?`, id)
	}
	if candidateID != "" {
		_, _ = db.ExecContext(ctx, `DELETE FROM campus_strategy_candidates WHERE id = ?`, candidateID)
	}
	if feedbackID != "" {
		_, _ = db.ExecContext(ctx, `DELETE FROM campus_feedback_attributions WHERE feedback_id = ?`, feedbackID)
		_, _ = db.ExecContext(ctx, `DELETE FROM campus_feedback WHERE id = ?`, feedbackID)
	}
	for _, id := range traceIDs {
		if id != "" {
			_, _ = db.ExecContext(ctx, `DELETE FROM campus_business_trace_events WHERE trace_id = ?`, id)
			_, _ = db.ExecContext(ctx, `DELETE FROM campus_business_traces WHERE id = ?`, id)
		}
	}
}

func ingestionRepositoryRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(filename), "../../.."))
}

func cleanupIngestionRows(db *sql.DB, results []Result) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, result := range results {
		_, _ = db.ExecContext(ctx, `DELETE FROM campus_outbox_events WHERE id = ?`, result.OutboxEventID)
		_, _ = db.ExecContext(ctx, `DELETE FROM campus_chunks WHERE version_id = ?`, result.VersionID)
		_, _ = db.ExecContext(ctx, `DELETE FROM campus_document_versions WHERE id = ?`, result.VersionID)
		_, _ = db.ExecContext(ctx, `DELETE FROM campus_documents WHERE id = ?`, result.DocumentID)
	}
}
