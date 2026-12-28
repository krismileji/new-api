package cachex

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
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
	GroupID int64
}

// Keep the group in the version tag so existing integer readers still see
// the physical member. A pre-group tag contains only the opaque version.
func (v VersionedID) tag() string {
	if v.GroupID == 0 {
		return v.Version
	}
	return v.Version + ":" + strconv.FormatInt(v.GroupID, 10)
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
	if value, ok := strings.CutPrefix(tag, raw+":"); ok {
		version, group, grouped := strings.Cut(value, ":")
		current.Version = version
		if grouped {
			current.GroupID, err = strconv.ParseInt(group, 10, 64)
			if err != nil || current.GroupID <= 0 {
				return VersionedID{}, false, fmt.Errorf("invalid binding group")
			}
		}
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
			expected.ID, expected.tag(), next.ID, next.tag(), ttl.Milliseconds()).Int()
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

// DeleteMany clears each binding together with its version. A legacy writer
// may have set only the primary ID, or already deleted it. Only deleted IDs
// count, never metadata. Bound the amount of work in a Redis transaction.
func (c *VersionedIDCache) DeleteMany(keys []string) (map[string]bool, error) {
	if !c.redisOn() {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.HybridCache.DeleteMany(keys)
	}
	deleted := make(map[string]bool, len(keys))
	ctx, cancel := context.WithTimeout(context.Background(), defaultRedisDelTimeout)
	defer cancel()
	for batch := range slices.Chunk(keys, 512) {
		pipe := c.redis.TxPipeline()
		ids := make(map[string]*redis.IntCmd, len(batch))
		for _, key := range batch {
			full := c.FullKey(key)
			if _, seen := deleted[full]; full == "" || seen {
				continue
			}
			deleted[full] = false
			ids[full] = pipe.Del(ctx, full)
			pipe.Del(ctx, bindingVersionKey(full))
		}
		if _, err := pipe.Exec(ctx); err != nil {
			return deleted, err
		}
		for full, id := range ids {
			deleted[full] = id.Val() > 0
		}
	}
	return deleted, nil
}

// DeleteByPrefix matches a literal rule name, including any Redis glob
// characters. SCAN can return a key more than once during a resize.
func (c *VersionedIDCache) DeleteByPrefix(prefix string) (int, error) {
	return c.DeleteMatchingPrefix(prefix, nil)
}

// DeleteMatchingPrefix applies accept to fully qualified keys before deleting
// the matching bindings and their versions. A nil predicate accepts all keys.
func (c *VersionedIDCache) DeleteMatchingPrefix(prefix string, accept func(string) bool) (int, error) {
	full := c.FullKey(prefix)
	if full == "" {
		return 0, nil
	}
	full += ":"
	var keys []string
	if c.redisOn() {
		escape := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`, "]", `\]`)
		var err error
		keys, err = c.scanKeys(escape.Replace(full) + "*")
		if err != nil {
			return 0, err
		}
	} else {
		keys = c.memCache().Keys()
	}
	matches := keys[:0]
	for _, key := range keys {
		if strings.HasPrefix(key, full) && (accept == nil || accept(key)) {
			matches = append(matches, key)
		}
	}
	deleted, err := c.DeleteMany(matches)
	count := 0
	for _, ok := range deleted {
		if ok {
			count++
		}
	}
	return count, err
}
