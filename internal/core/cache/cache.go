package cache

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
)

// Cache Redis 缓存封装，提供 Agent 和 Plugin 共用的缓存接口。
type Cache struct {
	client *redis.Client
	prefix string
}

func NewCache(client *redis.Client, prefix string) *Cache {
	if prefix == "" {
		prefix = "juan:"
	}
	return &Cache{client: client, prefix: prefix}
}

func (c *Cache) key(k string) string { return c.prefix + k }

// Client 返回底层 Redis 客户端，供需要高级操作（如 PubSub）的模块使用。
func (c *Cache) Client() *redis.Client { return c.client }

// ---------- 基础 KV ----------

func (c *Cache) Get(ctx context.Context, key string, dest any) error {
	data, err := c.client.Get(ctx, c.key(key)).Bytes()
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dest)
}

func (c *Cache) Set(ctx context.Context, key string, val any, ttl time.Duration) error {
	data, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return c.client.Set(ctx, c.key(key), data, ttl).Err()
}

func (c *Cache) Del(ctx context.Context, keys ...string) error {
	full := make([]string, len(keys))
	for i, k := range keys {
		full[i] = c.key(k)
	}
	return c.client.Del(ctx, full...).Err()
}

// Expire 为业务 key 设置 TTL。调用方仍传不含全局 prefix 的 key。
func (c *Cache) Expire(ctx context.Context, key string, ttl time.Duration) error {
	return c.client.Expire(ctx, c.key(key), ttl).Err()
}

func (c *Cache) Exists(ctx context.Context, keys ...string) (int64, error) {
	full := make([]string, len(keys))
	for i, k := range keys {
		full[i] = c.key(k)
	}
	return c.client.Exists(ctx, full...).Result()
}

// SetNX 仅当 key 不存在时设置，返回 true 表示设置成功。
func (c *Cache) SetNX(ctx context.Context, key string, val any, ttl time.Duration) (bool, error) {
	data, err := json.Marshal(val)
	if err != nil {
		return false, err
	}
	return c.client.SetNX(ctx, c.key(key), data, ttl).Result()
}

// ---------- List 操作 (短期记忆滑动窗口) ----------

func (c *Cache) LPush(ctx context.Context, key string, vals ...any) error {
	full := make([]any, len(vals))
	for i, v := range vals {
		data, err := json.Marshal(v)
		if err != nil {
			return err
		}
		full[i] = data
	}
	return c.client.LPush(ctx, c.key(key), full...).Err()
}

func (c *Cache) RPush(ctx context.Context, key string, vals ...any) error {
	full := make([]any, len(vals))
	for i, v := range vals {
		data, err := json.Marshal(v)
		if err != nil {
			return err
		}
		full[i] = data
	}
	return c.client.RPush(ctx, c.key(key), full...).Err()
}

func (c *Cache) LRange(ctx context.Context, key string, start, stop int64, dest any) error {
	results, err := c.client.LRange(ctx, c.key(key), start, stop).Result()
	if err != nil {
		return err
	}

	items := make([]json.RawMessage, 0, len(results))
	for _, r := range results {
		items = append(items, json.RawMessage(r))
	}
	raw, _ := json.Marshal(items)
	return json.Unmarshal(raw, dest)
}

func (c *Cache) LTrim(ctx context.Context, key string, start, stop int64) error {
	return c.client.LTrim(ctx, c.key(key), start, stop).Err()
}

func (c *Cache) LLen(ctx context.Context, key string) (int64, error) {
	return c.client.LLen(ctx, c.key(key)).Result()
}

// AppendWorking 原子去重、追加、裁剪并设置工作窗口 TTL。
func (c *Cache) AppendWorking(ctx context.Context, key, encoded, observationID string, window int, ttl time.Duration) error {
	return appendWorkingScript.Run(ctx, c.client, []string{c.key(key)}, encoded, observationID, window, ttl.Milliseconds()).Err()
}

var appendWorkingScript = redis.NewScript(`
if ARGV[2] ~= "" then
  for _, message in ipairs(redis.call('LRANGE', KEYS[1], 0, -1)) do
    local ok, value = pcall(cjson.decode, message)
    if ok and type(value) == "table" and value.observation_id == ARGV[2] then return 0 end
  end
end
redis.call('RPUSH', KEYS[1], ARGV[1])
redis.call('LTRIM', KEYS[1], -tonumber(ARGV[3]), -1)
redis.call('PEXPIRE', KEYS[1], ARGV[4])
return 1
`)

// ---------- PubSub (任务结果通知) ----------

func (c *Cache) Publish(ctx context.Context, channel string, msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return c.client.Publish(ctx, c.key(channel), data).Err()
}

func (c *Cache) Subscribe(ctx context.Context, channels ...string) *redis.PubSub {
	full := make([]string, len(channels))
	for i, ch := range channels {
		full[i] = c.key(ch)
	}
	return c.client.Subscribe(ctx, full...)
}

// ---------- Hash 操作 ----------

func (c *Cache) HGet(ctx context.Context, key, field string, dest any) error {
	data, err := c.client.HGet(ctx, c.key(key), field).Bytes()
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dest)
}

func (c *Cache) HSet(ctx context.Context, key, field string, val any) error {
	data, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return c.client.HSet(ctx, c.key(key), field, data).Err()
}

func (c *Cache) HGetAll(ctx context.Context, key string) (map[string]string, error) {
	return c.client.HGetAll(ctx, c.key(key)).Result()
}

func (c *Cache) HDel(ctx context.Context, key string, fields ...string) error {
	return c.client.HDel(ctx, c.key(key), fields...).Err()
}

// RestoreListIfEmpty 仅在列表为空时原子恢复窗口，避免覆盖并发到达的新消息。
func (c *Cache) RestoreListIfEmpty(ctx context.Context, key string, values []string, ttl time.Duration) error {
	if len(values) == 0 {
		return nil
	}
	args := make([]any, 0, len(values)+1)
	args = append(args, int64(ttl.Seconds()))
	for _, value := range values {
		args = append(args, value)
	}
	return c.client.Eval(ctx, `
 if redis.call('LLEN', KEYS[1]) > 0 then return 0 end
 for i=2,#ARGV do redis.call('RPUSH', KEYS[1], ARGV[i]) end
 redis.call('EXPIRE', KEYS[1], ARGV[1])
 return 1
 `, []string{c.key(key)}, args...).Err()
}
