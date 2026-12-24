package cache

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	corecache "JuanNiang-Neo/internal/core/cache"
	"JuanNiang-Neo/internal/memory/modules"
)

func TestRedisWorkingAtomicReplayAndTTL(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR is not set")
	}
	client := redis.NewClient(&redis.Options{Addr: addr, Password: os.Getenv("TEST_REDIS_PASSWORD")})
	defer client.Close()
	ctx := context.Background()
	prefix := "memory-test:" + uuid.NewString() + ":"
	store := NewStore(corecache.NewCache(client, prefix))
	defer store.Clear(ctx, "area")
	message := modules.WorkingMessage{ObservationID: "evidence:1", Role: "user", Content: "原文", CreatedAt: time.Now()}
	if err := store.RestoreIfEmpty(ctx, "area", []modules.WorkingMessage{message}, time.Minute); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := store.Append(ctx, "area", message, 10, time.Minute); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	messages, err := store.List(ctx, "area")
	if err != nil || len(messages) != 1 {
		t.Fatalf("duplicate replay: %+v %v", messages, err)
	}
	other := message
	other.ObservationID = "evidence:2"
	if err := store.Append(ctx, "area", other, 10, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := store.RestoreIfEmpty(ctx, "area", []modules.WorkingMessage{message}, time.Minute); err != nil {
		t.Fatal(err)
	}
	messages, err = store.List(ctx, "area")
	if err != nil || len(messages) != 2 {
		t.Fatalf("restore replaced live data: %+v %v", messages, err)
	}
	if ttl := client.TTL(ctx, prefix+key("area")).Val(); ttl <= 0 || ttl > time.Minute {
		t.Fatalf("invalid TTL: %v", ttl)
	}
}
