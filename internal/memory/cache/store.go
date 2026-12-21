// Package cache 适配现有 Redis 封装为 Memory V2 工作窗口。
package cache

import (
	"context"
	"time"

	corecache "JuanNiang-Neo/internal/core/cache"
	"JuanNiang-Neo/internal/memory/modules"
)

type Store struct {
	cache *corecache.Cache
}

func NewStore(c *corecache.Cache) *Store { return &Store{cache: c} }

func key(chatAreaID string) string { return "memory:v2:working:" + chatAreaID }

func (s *Store) Append(ctx context.Context, chatAreaID string, message modules.WorkingMessage, window int, ttl time.Duration) error {
	if s == nil || s.cache == nil {
		return nil
	}
	if window <= 0 {
		window = 100
	}
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	k := key(chatAreaID)
	if err := s.cache.RPush(ctx, k, message); err != nil {
		return err
	}
	if err := s.cache.LTrim(ctx, k, int64(-window), -1); err != nil {
		return err
	}
	return s.cache.Expire(ctx, k, ttl)
}

func (s *Store) List(ctx context.Context, chatAreaID string) ([]modules.WorkingMessage, error) {
	if s == nil || s.cache == nil {
		return nil, nil
	}
	var messages []modules.WorkingMessage
	if err := s.cache.LRange(ctx, key(chatAreaID), 0, -1, &messages); err != nil {
		return nil, err
	}
	return messages, nil
}

func (s *Store) Len(ctx context.Context, chatAreaID string) (int, error) {
	if s == nil || s.cache == nil {
		return 0, nil
	}
	n, err := s.cache.LLen(ctx, key(chatAreaID))
	return int(n), err
}

func (s *Store) Clear(ctx context.Context, chatAreaID string) error {
	if s == nil || s.cache == nil {
		return nil
	}
	return s.cache.Del(ctx, key(chatAreaID))
}
