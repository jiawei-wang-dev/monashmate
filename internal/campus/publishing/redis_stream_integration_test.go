package publishing

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestRedisStreamConsumerGroupRecoveryAndDuplicates(t *testing.T) {
	address := os.Getenv("WATCHOPS_CAMPUS_REDIS_TEST_ADDR")
	if address == "" {
		t.Skip("WATCHOPS_CAMPUS_REDIS_TEST_ADDR is not set; real Redis integration test not run")
	}
	client := redis.NewClient(&redis.Options{Addr: address, DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second})
	t.Cleanup(func() { _ = client.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("Redis Ping() error = %v", err)
	}
	suffix := time.Now().UnixNano()
	config := testConfig()
	config.StreamKey = fmt.Sprintf("campus:test:index:%d", suffix)
	config.DeadLetterKey = fmt.Sprintf("campus:test:dlq:%d", suffix)
	config.ConsumerGroup = fmt.Sprintf("campus-test-%d", suffix)
	config.ConsumerName = "worker-a"
	t.Cleanup(func() { _ = client.Del(context.Background(), config.StreamKey, config.DeadLetterKey).Err() })

	workerA, err := NewRedisStream(client, config)
	if err != nil {
		t.Fatal(err)
	}
	if err := workerA.EnsureGroup(ctx); err != nil {
		t.Fatalf("EnsureGroup() error = %v", err)
	}
	if err := workerA.EnsureGroup(ctx); err != nil {
		t.Fatalf("idempotent EnsureGroup() error = %v", err)
	}
	message := publishingMessage()
	message.ID = ""
	if _, err := workerA.Publish(ctx, message); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	if _, err := workerA.Publish(ctx, message); err != nil {
		t.Fatalf("duplicate Publish() error = %v", err)
	}
	messages, err := workerA.Read(ctx, 2, 100*time.Millisecond)
	if err != nil || len(messages) != 2 || messages[0].EventID != messages[1].EventID {
		t.Fatalf("Read() messages = %#v, error = %v", messages, err)
	}
	if pending, err := workerA.PendingCount(ctx); err != nil || pending != 2 {
		t.Fatalf("PendingCount() = %d, error = %v", pending, err)
	}
	if err := workerA.Ack(ctx, messages[0].ID); err != nil {
		t.Fatalf("Ack() error = %v", err)
	}

	config.ConsumerName = "worker-b"
	workerB, err := NewRedisStream(client, config)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	reclaimed, err := workerB.Reclaim(ctx, 10*time.Millisecond, 10)
	if err != nil || len(reclaimed) != 1 || reclaimed[0].ID != messages[1].ID {
		t.Fatalf("Reclaim() messages = %#v, error = %v", reclaimed, err)
	}
	if count, err := workerB.DeliveryCount(ctx, reclaimed[0].ID); err != nil || count < 2 {
		t.Fatalf("DeliveryCount() = %d, error = %v", count, err)
	}
	if err := workerB.Ack(ctx, reclaimed[0].ID); err != nil {
		t.Fatalf("reclaimed Ack() error = %v", err)
	}
	if pending, err := workerB.PendingCount(ctx); err != nil || pending != 0 {
		t.Fatalf("final PendingCount() = %d, error = %v", pending, err)
	}

	if _, err := workerB.Publish(ctx, message); err != nil {
		t.Fatal(err)
	}
	restarted, err := workerB.Read(ctx, 1, 100*time.Millisecond)
	if err != nil || len(restarted) != 1 {
		t.Fatalf("consumer restart Read() = %#v, error = %v", restarted, err)
	}
	if err := workerB.Ack(ctx, restarted[0].ID); err != nil {
		t.Fatal(err)
	}
}
