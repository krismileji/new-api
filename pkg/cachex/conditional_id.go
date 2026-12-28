package cachex

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
)

// VersionedID distinguishes successive bindings to the same ID. A plain
// integer from an older deployment remains valid until the first handoff.
type VersionedID struct {
	ID      int
	Version string
}

// Keep the primary key readable by nodes that only understand integer IDs.
// Metadata expires with the binding and stays out of namespace scans.
type VersionedIDCache struct {
	*HybridCache[VersionedID]
	mu sync.Mutex
}

func NewVersionedIDCache(cfg HybridCacheConfig[VersionedID]) *VersionedIDCache {
	cfg.RedisCodec = bindingIDCodec{}
	return &VersionedIDCache{HybridCache: NewHybridCache(cfg)}
}

type bindingIDCodec struct{}

func (bindingIDCodec) Encode(v VersionedID) (string, error) {
	return strconv.Itoa(v.ID), nil
}

func (bindingIDCodec) Decode(raw string) (VersionedID, error) {
	n, err := strconv.Atoi(raw)
	return VersionedID{ID: n}, err
}

func bindingVersionKey(full string) string {
	return fmt.Sprintf("new-api:binding_revision:%x", sha256.Sum256([]byte(full)))
}

func (c *VersionedIDCache) Get(key string) (VersionedID, bool, error) {
	full := c.FullKey(key)
	if full == "" || !c.redisOn() {
		return c.HybridCache.Get(key)
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultRedisOpTimeout)
	defer cancel()
	pair, err := c.redis.MGet(ctx, full, bindingVersionKey(full)).Result()
	if err != nil || pair[0] == nil {
		return VersionedID{}, false, err
	}
	raw, _ := pair[0].(string)
	current, err := c.redisCodec.Decode(raw)
	if err != nil {
		return VersionedID{}, false, err
	}
	// Older writers can replace the primary key alone. Never attribute a
	// previous channel's version to a different channel.
	tag, _ := pair[1].(string)
	if version, ok := strings.CutPrefix(tag, raw+":"); ok {
		current.Version = version
	}
	return current, true, nil
}

var swapCachedID = redis.NewScript(`
local id = redis.call('GET', KEYS[1])
if (id or '0') ~= ARGV[1] then return 0 end
local tag = redis.call('GET', KEYS[2])
local version = ''
if id and tag and string.sub(tag, 1, #id+1) == id..':' then
  version = string.sub(tag, #id+2)
end
if version ~= ARGV[2] then return 0 end
if ARGV[3] == '0' then
  redis.call('DEL', KEYS[1], KEYS[2])
  return 1
end
redis.call('SET', KEYS[1], ARGV[3], 'PX', ARGV[5])
redis.call('SET', KEYS[2], ARGV[3]..':'..ARGV[4], 'PX', ARGV[5])
return 1
`)

// CompareAndSwap checks both ID and version in one operation. Zero denotes
// a missing key for expected and a deletion for next.
func (c *VersionedIDCache) CompareAndSwap(key string, expected, next VersionedID, ttl time.Duration) (bool, error) {
	full := c.FullKey(key)
	if full == "" || expected.ID == 0 && next.ID == 0 {
		return false, nil
	}
	if c.redisOn() {
		ctx, cancel := context.WithTimeout(context.Background(), defaultRedisOpTimeout)
		defer cancel()
		changed, err := swapCachedID.Run(ctx, c.redis, []string{full, bindingVersionKey(full)},
			expected.ID, expected.Version, next.ID, next.Version, ttl.Milliseconds()).Int()
		return changed == 1, err
	}
	mem := c.memCache()
	c.mu.Lock()
	defer c.mu.Unlock()
	current, found, err := mem.Get(full)
	if err != nil || found != (expected.ID != 0) || current != expected {
		return false, err
	}
	if next.ID == 0 {
		return mem.DeleteMany([]string{full})[full], nil
	}
	mem.SetWithTTL(full, next, ttl)
	return true, nil
}
