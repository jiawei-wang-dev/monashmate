package retrieval

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/publishing"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/embedding"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/retrieval/rerank"
	mysqlmigrations "github.com/jiawei-wang-dev/WatchOps-Lite/migrations/mysql"
)

func TestRealMySQLAndElasticsearchHybridRetrievalValidatesStaleFacts(t *testing.T) {
	dsn := os.Getenv("WATCHOPS_CAMPUS_MYSQL_TEST_DSN")
	elasticsearchAddress := os.Getenv("WATCHOPS_CAMPUS_ES_TEST_URL")
	if dsn == "" || elasticsearchAddress == "" {
		t.Skip("real Campus retrieval integration requires MySQL and Elasticsearch")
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
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := mysqlmigrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	// Cold shard allocation in shared CI containers can exceed five seconds.
	// This test-only dependency deadline does not change runtime limits or assertions.
	esClient, err := elasticsearchplatform.New(elasticsearchplatform.Config{Addresses: []string{elasticsearchAddress}, RequestTimeout: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = esClient.Close(context.Background()) })
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	indexName := "monashmate-campus-chunks-v3-retrieval-test-" + suffix
	t.Cleanup(func() {
		response, deleteErr := esClient.Do(context.Background(), elasticsearchplatform.Request{Method: http.MethodDelete, Path: "/" + indexName})
		if deleteErr == nil {
			response.Body.Close()
		}
	})
	const dimension = 8
	indexStore, err := publishing.NewElasticsearchStoreWithVector(esClient, indexName, dimension)
	if err != nil {
		t.Fatal(err)
	}
	if err := indexStore.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}
	factStore, _ := fact.NewMySQLStore(db)
	facts, _ := fact.NewService(factStore)
	loader, _ := publishing.NewMySQLStore(db)
	embedder, _ := embedding.NewDeterministic(dimension)
	processor, err := publishing.NewProcessorWithEmbedding(loader, indexStore, facts, embedder,
		publishing.EmbeddingOptions{Model: "deterministic-integration-test-only", Dimension: dimension, BatchSize: 8}, 20)
	if err != nil {
		t.Fatal(err)
	}
	rebuilder, err := publishing.NewRebuilder(loader, indexStore, embedder,
		publishing.EmbeddingOptions{Model: "deterministic-integration-test-only", Dimension: dimension, BatchSize: 8}, 20)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	documentIDs := []string{"doc_current_" + suffix, "doc_wrong_" + suffix, "doc_pending_" + suffix,
		"doc_future_" + suffix, "doc_expired_" + suffix}
	t.Cleanup(func() { cleanupRetrievalFacts(db, documentIDs) })
	v1 := createRetrievalVersion(t, facts, now, documentIDs[0], "ver_old_"+suffix, fact.DepartmentJWC,
		"old-policy.docx", "registration deadline old superseded policy", "", nil, nil)
	if err := processor.Process(ctx, retrievalMessage(v1, documentIDs[0], fact.DepartmentJWC)); err != nil {
		t.Fatal(err)
	}
	v2 := createRetrievalVersion(t, facts, now, documentIDs[0], "ver_new_"+suffix, fact.DepartmentJWC,
		"current-policy.docx", "registration deadline current authoritative policy", v1, nil, nil)
	if err := processor.Process(ctx, retrievalMessage(v2, documentIDs[0], fact.DepartmentJWC)); err != nil {
		t.Fatal(err)
	}
	wrong := createRetrievalVersion(t, facts, now, documentIDs[1], "ver_wrong_"+suffix, fact.DepartmentHQAQ,
		"wrong-department.docx", "registration deadline unrelated department", "", nil, nil)
	if err := processor.Process(ctx, retrievalMessage(wrong, documentIDs[1], fact.DepartmentHQAQ)); err != nil {
		t.Fatal(err)
	}
	pending := createRetrievalVersion(t, facts, now, documentIDs[2], "ver_pending_"+suffix, fact.DepartmentJWC,
		"pending.docx", "registration deadline pending policy", "", nil, nil)
	if err := rebuilder.RebuildVersion(ctx, pending); err != nil {
		t.Fatal(err)
	}
	futureTime := now.Add(time.Hour)
	future := createRetrievalVersion(t, facts, now, documentIDs[3], "ver_future_"+suffix, fact.DepartmentJWC,
		"future.docx", "registration deadline future policy", "", &futureTime, nil)
	if err := rebuilder.RebuildVersion(ctx, future); err != nil {
		t.Fatal(err)
	}
	pastTime := now.Add(-time.Hour)
	expired := createRetrievalVersion(t, facts, now.Add(-2*time.Hour), documentIDs[4], "ver_expired_"+suffix, fact.DepartmentJWC,
		"expired.docx", "registration deadline expired policy", "", nil, &pastTime)
	if err := rebuilder.RebuildVersion(ctx, expired); err != nil {
		t.Fatal(err)
	}
	// A second pass must replace the same stable chunk IDs rather than append
	// duplicates or mutate any Fact Plane version state.
	for _, versionID := range []string{pending, future, expired} {
		if err := rebuilder.RebuildVersion(ctx, versionID); err != nil {
			t.Fatalf("idempotent rebuild %s: %v", versionID, err)
		}
		if count, countErr := indexStore.CountByVersion(ctx, versionID); countErr != nil || count != 1 {
			t.Fatalf("idempotent rebuild count %s = %d, error = %v", versionID, count, countErr)
		}
	}

	candidateStore, _ := NewElasticsearchStore(esClient, indexName, "deterministic-integration-test-only", dimension)
	bm25Candidates, err := candidateStore.SearchBM25(ctx, "registration deadline",
		[]fact.DepartmentID{fact.DepartmentJWC}, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range bm25Candidates {
		if candidate.DepartmentID != fact.DepartmentJWC || candidate.DocumentID == documentIDs[1] {
			t.Fatalf("Elasticsearch department filter leaked candidate %#v", candidate)
		}
	}
	if len(bm25Candidates) < 4 {
		t.Fatalf("BM25 candidates = %d, want stale candidates present before validation", len(bm25Candidates))
	}
	if validated, err := facts.ValidateChunks(ctx, []string{"chunk_" + wrong}, fact.ValidationScope{
		AllowedDepartments: []fact.DepartmentID{fact.DepartmentJWC}, AsOf: now,
	}); err != nil || len(validated) != 0 {
		t.Fatalf("wrong-department validation = %#v, error = %v", validated, err)
	}
	composite, _ := rerank.NewComposite(nil, rerank.NewRuleBased())
	service, err := NewService(candidateStore, facts, embedder, composite, Config{Mode: ModeHybrid,
		BM25TopK: 20, DenseTopK: 20, FusionTopK: 20, RerankTopK: 20, FinalTopN: 10, RRFK: 60,
		EmbeddingModel: "deterministic-integration-test-only", EmbeddingDimension: dimension})
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.Retrieve(ctx, Request{Query: "registration deadline",
		AllowedDepartments: []fact.DepartmentID{fact.DepartmentJWC}, AsOf: now, Mode: ModeHybrid})
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Results) != 1 || response.Results[0].VersionID != v2 ||
		response.Results[0].Content != "registration deadline current authoritative policy" {
		t.Fatalf("validated results = %#v", response.Results)
	}
	if response.Stats.PreValidationCount < 4 || response.Stats.PostValidationCount != 1 {
		t.Fatalf("stats = %#v", response.Stats)
	}
}

func createRetrievalVersion(t *testing.T, service *fact.Service, created time.Time, documentID, versionID string,
	department fact.DepartmentID, filename, content, supersedes string, effectiveAt, expiresAt *time.Time) string {
	t.Helper()
	payload, _ := json.Marshal(fact.DocumentVersionIndexRequestedPayload{SchemaVersion: fact.OutboxIndexRequestedPayloadSchemaVersionV1,
		VersionID: versionID, DocumentID: documentID, DepartmentID: department, RequestedAt: created})
	digest := sha256.Sum256([]byte(versionID + "\x00" + content))
	hash := fmt.Sprintf("%x", digest)
	chunkID := "chunk_" + versionID
	var document *fact.Document
	if supersedes == "" {
		document = &fact.Document{ID: documentID, DepartmentID: department, Title: filename,
			DocumentType: "integration", SourceType: "integration", CreatedAt: created, UpdatedAt: created}
	}
	err := service.CommitPendingVersion(context.Background(), fact.PendingVersionInput{
		Document: document,
		Version: fact.DocumentVersion{ID: versionID, DocumentID: documentID, Version: versionID, Status: fact.VersionPending,
			SourceFilename: filename, SourceSHA256: hash, EffectiveAt: effectiveAt, ExpiresAt: expiresAt,
			SupersedesVersionID: supersedes, CreatedAt: created, UpdatedAt: created},
		Chunks: []fact.Chunk{{ID: chunkID, DocumentID: documentID, VersionID: versionID, DepartmentID: department,
			Title: filename, Content: content, ContentHash: hash, CharCount: len([]rune(content)),
			Metadata: map[string]any{"integration": true}, CreatedAt: created}},
		Outbox: fact.OutboxEvent{ID: "evt_" + versionID, AggregateType: fact.OutboxAggregateDocumentVersion,
			AggregateID: versionID, EventType: fact.OutboxEventDocumentVersionIndexRequested, Payload: payload,
			Status: fact.OutboxPending, CreatedAt: created, AvailableAt: created},
	})
	if err != nil {
		t.Fatal(err)
	}
	return versionID
}

func retrievalMessage(versionID, documentID string, department fact.DepartmentID) publishing.StreamMessage {
	return publishing.StreamMessage{ID: "1-0", EventID: "evt_" + versionID,
		EventType: fact.OutboxEventDocumentVersionIndexRequested, VersionID: versionID,
		DocumentID: documentID, DepartmentID: department, Attempt: 1}
}

func cleanupRetrievalFacts(db *sql.DB, documentIDs []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(documentIDs)), ",")
	arguments := make([]any, 0, len(documentIDs))
	for _, id := range documentIDs {
		arguments = append(arguments, id)
	}
	_, _ = db.ExecContext(ctx, "DELETE o FROM campus_outbox_events o JOIN campus_document_versions v ON v.id = o.aggregate_id WHERE v.document_id IN ("+placeholders+")", arguments...)
	_, _ = db.ExecContext(ctx, "DELETE FROM campus_documents WHERE id IN ("+placeholders+")", arguments...)
}
