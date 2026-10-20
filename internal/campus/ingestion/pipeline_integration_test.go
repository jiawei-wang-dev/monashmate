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

	mysqldriver "github.com/go-sql-driver/mysql"
	campuscontext "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/context"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/chunker"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/document/parser"
	campusevidence "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/evidence"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	campusmemory "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/memory"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	campusretrieval "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
	campusevaluation "github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval/evaluation"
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
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
