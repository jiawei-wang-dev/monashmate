package conversation

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestRedisHistoryPaginationAndBoundedStorage(t *testing.T) {
	address := os.Getenv("WATCHOPS_CAMPUS_REDIS_TEST_ADDR")
	if address == "" {
		t.Skip("dedicated test Redis is not configured")
	}
	client := redis.NewClient(&redis.Options{Addr: address})
	defer client.Close()
	service, err := New(client, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id := fmt.Sprintf("pagination-%d", time.Now().UnixNano())
	defer service.Delete(ctx, "owner", id)
	for i := 0; i < maxStoredMessages/2+3; i++ {
		if err := service.Append(ctx, "owner", id, fmt.Sprint(i), map[string]any{"answer": "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := service.HistoryPage(ctx, "owner", id, 0, 100)
	if err != nil || len(first.Messages) != 100 || !first.HasMore || first.NextBefore != 1906 {
		t.Fatalf("first=%#v err=%v", first, err)
	}
	if err := service.Append(ctx, "owner", id, "new", map[string]any{"answer": "new"}); err != nil {
		t.Fatal(err)
	}
	older, err := service.HistoryPage(ctx, "owner", id, first.NextBefore, 100)
	if err != nil || len(older.Messages) != 100 || older.NextBefore != 1806 {
		t.Fatalf("older=%#v err=%v", older, err)
	}
	if string(older.Messages[len(older.Messages)-1]) == string(first.Messages[0]) {
		t.Fatal("overlapping pages")
	}
	if _, err := service.HistoryPage(ctx, "other", id, 0, 100); err != ErrNotFound {
		t.Fatalf("cross-user history error=%v", err)
	}
	messages, _, _ := service.keys("owner", id)
	if client.LLen(ctx, messages).Val() != maxStoredMessages {
		t.Fatal("history grew beyond bound")
	}
}
