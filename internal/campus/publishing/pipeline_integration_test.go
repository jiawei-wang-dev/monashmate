package publishing

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	elasticsearchplatform "github.com/jiawei-wang-dev/WatchOps-Lite/internal/platform/elasticsearch"
	mysqlmigrations "github.com/jiawei-wang-dev/WatchOps-Lite/migrations/mysql"
	"github.com/redis/go-redis/v9"
)

func TestReliableCampusPublishingPipelineWithRealDependencies(t *testing.T) {
	dsn := os.Getenv("WATCHOPS_CAMPUS_MYSQL_TEST_DSN")
	redisAddress := os.Getenv("WATCHOPS_CAMPUS_REDIS_TEST_ADDR")
	elasticsearchAddress := os.Getenv("WATCHOPS_CAMPUS_ES_TEST_URL")
	if dsn == "" || redisAddress == "" || elasticsearchAddress == "" {
		t.Skip("real pipeline requires WATCHOPS_CAMPUS_MYSQL_TEST_DSN, WATCHOPS_CAMPUS_REDIS_TEST_ADDR, and WATCHOPS_CAMPUS_ES_TEST_URL")
	}
	configuration, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(configuration.DBName), "test") {
		t.Fatalf("integration database %q must contain test", configuration.DBName)
	}
	configuration.ParseTime = true
	db, err := sql.Open("mysql", configuration.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(10)
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	resetPublishingSchema(t, ctx, db)
	t.Cleanup(func() { resetPublishingSchema(t, context.Background(), db) })
	if err := mysqlmigrations.Apply(ctx, db); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}

	redisClient := redis.NewClient(&redis.Options{Addr: redisAddress, DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second})
	t.Cleanup(func() { _ = redisClient.Close() })
	if err := redisClient.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	suffix := time.Now().UnixNano()
	config := testConfig()
	config.StreamKey = fmt.Sprintf("campus:test:pipeline:%d", suffix)
	config.DeadLetterKey = fmt.Sprintf("campus:test:pipeline:dlq:%d", suffix)
	config.ConsumerGroup = fmt.Sprintf("campus-test-pipeline-%d", suffix)
	config.ConsumerName = "crashed-worker"
	config.ClaimIdle = 20 * time.Millisecond
	config.WorkerBlock = 100 * time.Millisecond
	config.MaxAttempts = 5
	config.ShutdownTimeout = 10 * time.Second
	t.Cleanup(func() { _ = redisClient.Del(context.Background(), config.StreamKey, config.DeadLetterKey).Err() })

	// Cold shard allocation in shared CI containers can exceed five seconds.
	// This test-only dependency deadline does not change runtime limits or assertions.
	esClient, err := elasticsearchplatform.New(elasticsearchplatform.Config{Addresses: []string{elasticsearchAddress}, RequestTimeout: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = esClient.Close(context.Background()) })
	indexName := fmt.Sprintf("monashmate-campus-pipeline-test-%d", suffix)
	t.Cleanup(func() {
		response, deleteErr := esClient.Do(context.Background(), elasticsearchplatform.Request{Method: http.MethodDelete, Path: "/" + indexName})
		if deleteErr == nil {
			response.Body.Close()
		}
	})
	indexStore, err := NewElasticsearchStore(esClient, indexName)
	if err != nil {
		t.Fatal(err)
	}
	if err := indexStore.EnsureIndex(ctx); err != nil {
		t.Fatalf("EnsureIndex() error = %v", err)
	}

	factStore, err := fact.NewMySQLStore(db)
	if err != nil {
		t.Fatal(err)
	}
	factService, err := fact.NewService(factStore)
	if err != nil {
		t.Fatal(err)
	}
	base := pipelinePendingInput(t, "pipeline_doc", "pipeline_v1", "1.0", "", true, 1)
	if err := factService.CommitPendingVersion(ctx, base); err != nil {
		t.Fatal(err)
	}
	if err := factService.ActivateVersion(ctx, base.Version.DocumentID, base.Version.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE campus_outbox_events SET status = 'processed', processed_at = UTC_TIMESTAMP(6) WHERE id = ?`, base.Outbox.ID); err != nil {
		t.Fatal(err)
	}
	target := pipelinePendingInput(t, "pipeline_doc", "pipeline_v2", "2.0", base.Version.ID, false, 2)
	if err := factService.CommitPendingVersion(ctx, target); err != nil {
		t.Fatal(err)
	}

	publishingStore, err := NewMySQLStore(db)
	if err != nil {
		t.Fatal(err)
	}
	failureMessage := StreamMessage{EventID: target.Outbox.ID, EventType: fact.OutboxEventDocumentVersionIndexRequested,
		VersionID: target.Version.ID, DocumentID: target.Version.DocumentID, DepartmentID: fact.DepartmentJWC}
	for _, failureIndex := range []IndexStore{
		&indexFake{bulkErr: errors.New("Elasticsearch unavailable"), count: int64(len(target.Chunks))},
		&indexFake{count: int64(len(target.Chunks) - 1)},
	} {
		failureProcessor, processorErr := NewProcessor(publishingStore, failureIndex, factService, config.BulkSize)
		if processorErr != nil {
			t.Fatal(processorErr)
		}
		if err := failureProcessor.Process(ctx, failureMessage); err == nil {
			t.Fatal("failure-path Process() error = nil")
		}
		assertOldActiveAndTargetPending(t, ctx, factService, base.Version.ID, target.Version.ID)
	}
	claimAt := time.Now().UTC()
	start := make(chan struct{})
	results := make(chan []fact.OutboxEvent, 2)
	errorsChannel := make(chan error, 2)
	var group sync.WaitGroup
	for index := 0; index < 2; index++ {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			events, claimErr := publishingStore.Claim(ctx, claimAt, 1, config.MaxAttempts, config.ClaimIdle)
			results <- events
			errorsChannel <- claimErr
		}()
	}
	close(start)
	group.Wait()
	close(results)
	close(errorsChannel)
	claimed := 0
	for claimErr := range errorsChannel {
		if claimErr != nil {
			t.Fatalf("concurrent Claim() error = %v", claimErr)
		}
	}
	for events := range results {
		claimed += len(events)
	}
	if claimed != 1 {
		t.Fatalf("concurrent claimed events = %d, want 1", claimed)
	}
	if events, err := publishingStore.Claim(ctx, claimAt.Add(10*time.Millisecond), 1, config.MaxAttempts, config.ClaimIdle); err != nil || len(events) != 0 {
		t.Fatalf("claim before lease expiry = %#v, error = %v", events, err)
	}
	recovered, err := publishingStore.Claim(ctx, claimAt.Add(config.ClaimIdle+time.Millisecond), 1, config.MaxAttempts, config.ClaimIdle)
	if err != nil || len(recovered) != 1 || recovered[0].Attempts != 2 {
		t.Fatalf("lease recovery = %#v, error = %v", recovered, err)
	}
	if err := publishingStore.Retry(ctx, target.Outbox.ID, time.Now().UTC(), "release integration claim"); err != nil {
		t.Fatal(err)
	}

	streamA, err := NewRedisStream(redisClient, config)
	if err != nil {
		t.Fatal(err)
	}
	if err := streamA.EnsureGroup(ctx); err != nil {
		t.Fatal(err)
	}
	relay, err := NewRelay(publishingStore, streamA, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := relay.RunOnce(ctx); err != nil {
		t.Fatalf("Relay.RunOnce() error = %v", err)
	}
	crashedMessages, err := streamA.Read(ctx, 1, config.WorkerBlock)
	if err != nil || len(crashedMessages) != 1 {
		t.Fatalf("crashed worker Read() = %#v, error = %v", crashedMessages, err)
	}
	time.Sleep(config.ClaimIdle + 10*time.Millisecond)

	config.ConsumerName = "recovery-worker"
	streamB, err := NewRedisStream(redisClient, config)
	if err != nil {
		t.Fatal(err)
	}
	processor, err := NewProcessor(publishingStore, indexStore, factService, config.BulkSize)
	if err != nil {
		t.Fatal(err)
	}
	worker, err := NewWorker(streamB, publishingStore, processor, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOnce(ctx); err != nil {
		t.Fatalf("recovery Worker.RunOnce() error = %v", err)
	}

	assertPipelineState(t, ctx, db, factService, indexStore, streamB, base, target)
	duplicate := publishingMessage()
	duplicate.ID = ""
	duplicate.EventID = target.Outbox.ID
	duplicate.VersionID = target.Version.ID
	duplicate.DocumentID = target.Version.DocumentID
	if _, err := streamB.Publish(ctx, duplicate); err != nil {
		t.Fatal(err)
	}
	if err := worker.RunOnce(ctx); err != nil {
		t.Fatalf("duplicate Worker.RunOnce() error = %v", err)
	}
	assertPipelineState(t, ctx, db, factService, indexStore, streamB, base, target)

	if _, err := db.ExecContext(ctx, `
		INSERT INTO campus_outbox_events (
			id, aggregate_type, aggregate_id, event_type, payload, status,
			attempts, created_at, available_at, processed_at, last_error
		) VALUES (?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(6), UTC_TIMESTAMP(6), NULL, '')`,
		"event_exhausted", fact.OutboxAggregateDocumentVersion, target.Version.ID,
		fact.OutboxEventDocumentVersionIndexRequested, target.Outbox.Payload,
		fact.OutboxPending, config.MaxAttempts,
	); err != nil {
		t.Fatal(err)
	}
	if events, err := publishingStore.Claim(ctx, time.Now().UTC(), 1, config.MaxAttempts, config.ClaimIdle); err != nil || len(events) != 0 {
		t.Fatalf("exhausted Claim() = %#v, error = %v", events, err)
	}
	var exhaustedStatus fact.OutboxStatus
	if err := db.QueryRowContext(ctx, `SELECT status FROM campus_outbox_events WHERE id = 'event_exhausted'`).Scan(&exhaustedStatus); err != nil {
		t.Fatal(err)
	}
	if exhaustedStatus != fact.OutboxFailed {
		t.Fatalf("exhausted outbox status = %s", exhaustedStatus)
	}
}

func assertOldActiveAndTargetPending(t *testing.T, ctx context.Context, service *fact.Service, oldID, targetID string) {
	t.Helper()
	oldVersion, err := service.GetVersion(ctx, oldID)
	if err != nil {
		t.Fatal(err)
	}
	targetVersion, err := service.GetVersion(ctx, targetID)
	if err != nil {
		t.Fatal(err)
	}
	if oldVersion.Status != fact.VersionActive || targetVersion.Status != fact.VersionPending {
		t.Fatalf("failure path changed versions: old=%s target=%s", oldVersion.Status, targetVersion.Status)
	}
}

func assertPipelineState(
	t *testing.T,
	ctx context.Context,
	db *sql.DB,
	service *fact.Service,
	index IndexStore,
	stream Stream,
	base fact.PendingVersionInput,
	target fact.PendingVersionInput,
) {
	t.Helper()
	oldVersion, err := service.GetVersion(ctx, base.Version.ID)
	if err != nil {
		t.Fatal(err)
	}
	newVersion, err := service.GetVersion(ctx, target.Version.ID)
	if err != nil {
		t.Fatal(err)
	}
	if oldVersion.Status != fact.VersionArchived || newVersion.Status != fact.VersionActive {
		t.Fatalf("old status = %s, new status = %s", oldVersion.Status, newVersion.Status)
	}
	count, err := index.CountByVersion(ctx, target.Version.ID)
	if err != nil || count != int64(len(target.Chunks)) {
		t.Fatalf("indexed count = %d, error = %v", count, err)
	}
	var outboxStatus fact.OutboxStatus
	if err := db.QueryRowContext(ctx, `SELECT status FROM campus_outbox_events WHERE id = ?`, target.Outbox.ID).Scan(&outboxStatus); err != nil {
		t.Fatal(err)
	}
	if outboxStatus != fact.OutboxProcessed {
		t.Fatalf("outbox status = %s", outboxStatus)
	}
	if pending, err := stream.PendingCount(ctx); err != nil || pending != 0 {
		t.Fatalf("stream pending = %d, error = %v", pending, err)
	}
}

func pipelinePendingInput(
	t *testing.T,
	documentID, versionID, label, supersedes string,
	includeDocument bool,
	chunkCount int,
) fact.PendingVersionInput {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Microsecond)
	sourceHash := sha256.Sum256([]byte("source " + versionID))
	payload, err := json.Marshal(fact.DocumentVersionIndexRequestedPayload{
		SchemaVersion: fact.OutboxIndexRequestedPayloadSchemaVersionV1,
		VersionID:     versionID, DocumentID: documentID, DepartmentID: fact.DepartmentJWC, RequestedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	input := fact.PendingVersionInput{
		Version: fact.DocumentVersion{ID: versionID, DocumentID: documentID, Version: label, Status: fact.VersionPending,
			SourceFilename: versionID + ".docx", SourceSHA256: hex.EncodeToString(sourceHash[:]),
			SupersedesVersionID: supersedes, CreatedAt: now, UpdatedAt: now},
		Outbox: fact.OutboxEvent{ID: "event_" + versionID, AggregateType: fact.OutboxAggregateDocumentVersion,
			AggregateID: versionID, EventType: fact.OutboxEventDocumentVersionIndexRequested,
			Payload: payload, Status: fact.OutboxPending, CreatedAt: now, AvailableAt: now},
	}
	if includeDocument {
		input.Document = &fact.Document{ID: documentID, DepartmentID: fact.DepartmentJWC, Title: "Pipeline Policy",
			DocumentType: "regulation", SourceType: "integration_test", CreatedAt: now, UpdatedAt: now}
	}
	for index := 0; index < chunkCount; index++ {
		content := fmt.Sprintf("authoritative campus content %s %d", versionID, index)
		hash := sha256.Sum256([]byte(content))
		input.Chunks = append(input.Chunks, fact.Chunk{ID: fmt.Sprintf("chunk_%s_%d", versionID, index),
			DocumentID: documentID, VersionID: versionID, DepartmentID: fact.DepartmentJWC,
			ChunkIndex: index, Title: "Policy", Content: content, SectionPath: []string{"Policy"},
			ContentHash: hex.EncodeToString(hash[:]), CharCount: len([]rune(content)),
			Metadata: map[string]any{"integration": true}, CreatedAt: now})
	}
	return input
}

func resetPublishingSchema(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	for _, statement := range []string{
		"DROP TABLE IF EXISTS campus_hitl_cases",
		"DROP TABLE IF EXISTS campus_release_candidates",
		"DROP TABLE IF EXISTS campus_regression_results",
		"DROP TABLE IF EXISTS campus_regression_jobs",
		"DROP TABLE IF EXISTS campus_regression_runs",
		"DROP TABLE IF EXISTS campus_strategy_candidates",
		"DROP TABLE IF EXISTS campus_replay_cases",
		"DROP TABLE IF EXISTS campus_feedback_attributions",
		"DROP TABLE IF EXISTS campus_feedback",
		"DROP TABLE IF EXISTS campus_business_trace_events",
		"DROP TABLE IF EXISTS campus_business_traces",
		"DROP TABLE IF EXISTS campus_memories",
		"DROP TABLE IF EXISTS campus_user_department_scopes",
		"DROP TABLE IF EXISTS campus_users",
		"DROP TABLE IF EXISTS campus_document_relations",
		"DROP TABLE IF EXISTS campus_chunks",
		"DROP TABLE IF EXISTS campus_outbox_events",
		"DROP TABLE IF EXISTS campus_document_versions",
		"DROP TABLE IF EXISTS campus_documents",
		"DROP TABLE IF EXISTS campus_departments",
		"DROP TABLE IF EXISTS schema_migrations",
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("reset schema with %q: %v", statement, err)
		}
	}
}
