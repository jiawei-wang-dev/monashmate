package session

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestRedisSessionFocusIntegration(t *testing.T) {
	address := os.Getenv("WATCHOPS_CAMPUS_REDIS_TEST_ADDR")
	if address == "" {
		t.Skip("WATCHOPS_CAMPUS_REDIS_TEST_ADDR is not set; real Redis session test not run")
	}
	client := redis.NewClient(&redis.Options{Addr: address, DialTimeout: time.Second})
	t.Cleanup(func() { _ = client.Close() })
	ctx := context.Background()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	store, err := NewRedisStore(client, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	service, _ := NewService(store)
	sessionID := "phase7-session-focus"
	_ = client.Del(ctx, focusKey(sessionID)).Err()
	t.Cleanup(func() { _ = client.Del(context.Background(), focusKey(sessionID)).Err() })

	saved, err := service.Save(ctx, Focus{SessionID: sessionID, UserID: "user-a", Slots: map[string]string{"initial": "yes"},
		CurrentEntities: map[string]string{}, Metadata: map[string]string{}})
	if err != nil || saved.Version != 1 {
		t.Fatalf("Save() = %#v, %v", saved, err)
	}
	loaded, err := service.Load(ctx, sessionID, "user-a")
	if err != nil || loaded.Slots["initial"] != "yes" {
		t.Fatalf("Load() = %#v, %v", loaded, err)
	}
	if ttl := client.TTL(ctx, focusKey(sessionID)).Val(); ttl <= 0 || ttl > 2*time.Second {
		t.Fatalf("TTL = %v", ttl)
	}
	if _, err := service.Load(ctx, sessionID, "user-b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user Load() error = %v", err)
	}
	stale := loaded
	if _, err := service.Merge(ctx, sessionID, "user-a", Patch{}, Patch{Slots: map[string]string{"new": "value"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Save(ctx, stale); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("stale Save() error = %v", err)
	}

	var wg sync.WaitGroup
	errorsSeen := make(chan error, 2)
	for _, patch := range []Patch{{Slots: map[string]string{"course": "FIT"}}, {Slots: map[string]string{"semester": "S2"}}} {
		wg.Add(1)
		go func(value Patch) {
			defer wg.Done()
			_, mergeErr := service.Merge(ctx, sessionID, "user-a", Patch{}, value)
			errorsSeen <- mergeErr
		}(patch)
	}
	wg.Wait()
	close(errorsSeen)
	for mergeErr := range errorsSeen {
		if mergeErr != nil {
			t.Fatal(mergeErr)
		}
	}
	loaded, err = service.Load(ctx, sessionID, "user-a")
	if err != nil || loaded.Slots["course"] != "FIT" || loaded.Slots["semester"] != "S2" {
		t.Fatalf("concurrent merge lost update: %#v, %v", loaded, err)
	}

	if err := client.HSet(ctx, focusKey("phase7-corrupt"), ownerField, "user-a", versionField, 1, dataField, "{bad").Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Load(ctx, "phase7-corrupt", "user-a"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("corrupt Load() error = %v", err)
	}
	_ = client.Del(ctx, focusKey("phase7-corrupt")).Err()

	expiring, _ := NewRedisStore(client, time.Second)
	if _, err := expiring.Save(ctx, Empty("phase7-expiring", "user-a")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && client.Exists(ctx, focusKey("phase7-expiring")).Val() != 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if client.Exists(ctx, focusKey("phase7-expiring")).Val() != 0 {
		t.Fatal("session focus did not expire")
	}
	if err := service.Clear(ctx, sessionID, "user-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Load(ctx, sessionID, "user-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Load() after Clear error = %v", err)
	}
}

func TestRedisUnavailableIsReported(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 20 * time.Millisecond, ReadTimeout: 20 * time.Millisecond})
	store, _ := NewRedisStore(client, time.Minute)
	if _, err := store.Load(context.Background(), "session", "user"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Load() error = %v", err)
	}
}
