package conversation

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/session"
	"github.com/redis/go-redis/v9"
)

func TestDeletePreservesAnotherUsersFocus(t *testing.T) {
	addr := os.Getenv("WATCHOPS_CAMPUS_REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("requires test Redis")
	}
	ctx := context.Background()
	client := redis.NewClient(&redis.Options{Addr: addr})
	defer client.Close()
	service, err := New(client, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("conversation-test-%d", time.Now().UnixNano())
	if _, err := service.focus.Save(ctx, session.Focus{UserID: "owner", SessionID: id}); err != nil {
		t.Fatal(err)
	}
	defer service.focus.Clear(ctx, id, "owner")
	if err := service.Delete(ctx, "other", id); err != nil {
		t.Fatal(err)
	}
	if _, err := service.focus.Load(ctx, id, "owner"); err != nil {
		t.Fatalf("owner's focus was lost: %v", err)
	}
}
