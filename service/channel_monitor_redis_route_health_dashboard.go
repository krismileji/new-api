package service

import (
	"context"
	"time"

	"github.com/go-redis/redis/v8"
)

// Read whole windows atomically. Stop before the next window would exceed
// the batch budget. A single large window gets its own batch, bounded by
// both the sample count and the byte limit. A false entry means unavailable.
var channelMonitorDashboardWindows = redis.NewScript(`
local from, through = ARGV[1], ARGV[2]
local maxSamples, maxBytes, maxFields = tonumber(ARGV[3]), tonumber(ARGV[4]), tonumber(ARGV[5])
local target = math.min(maxSamples, 20000)
local result = {}
local samples, bytes = 0, 0
for i = 1, #KEYS, 2 do
  local count = redis.pcall('ZCOUNT', KEYS[i], from, through)
  local fields = redis.pcall('HLEN', KEYS[i+1])
  if type(count) ~= 'number' or type(fields) ~= 'number' or count > maxSamples or fields > maxFields then
    result[#result+1] = false
  else
    if #result > 0 and samples + count > target then break end
    local meta = redis.call('HGETALL', KEYS[i+1])
    local size = 0
    for _, value in ipairs(meta) do size = size + #value end
    local rows = {}
    -- Rank-based pages avoid repeatedly skipping every previous row.
    local offset = 0
    if count > 0 then offset = redis.call('ZCOUNT', KEYS[i], '-inf', '(' .. from) end
    for first = offset, offset + count - 1, 512 do
      local page = redis.call('ZRANGE', KEYS[i], first, math.min(first + 511, offset + count - 1))
      for _, row in ipairs(page) do
        size = size + #row
        rows[#rows+1] = row
      end
      if bytes + size > maxBytes then break end
    end
    if bytes + size > maxBytes then
      if #result > 0 then break end
      result[1] = false
      break
    end
    result[#result+1] = {meta, rows}
    samples = samples + count
    bytes = bytes + size
    if samples >= target then break end
  end
end
return result
`)

// VisitDashboardWindows reports each normalized route once. Invalid or oversized
// windows are skipped. Empty windows are visited with the shared coverage floor.
// Reading a historical cutoff must never prune samples from a newer projection.
func (projection *ChannelMonitorRedisRouteHealthProjection) VisitDashboardWindows(
	ctx context.Context, routes []ChannelMonitorRedisRouteHealthRouteKey, through int64,
	consume func(ChannelMonitorRedisRouteHealthRouteKey, ChannelMonitorRedisRouteHealthWindow),
) error {
	if len(routes) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if projection == nil || projection.client == nil {
		return ErrChannelMonitorRedisRouteHealthUnavailable
	}
	now, err := projection.now(ctx)
	if err != nil {
		return err
	}
	settings := projection.settingsFn()
	limits := projection.batchLimitsFn()
	cutoff := now.Add(-time.Duration(settings.RetentionMinutes) * time.Minute).Unix()
	startedAt, err := projection.client.Get(ctx, channelMonitorRedisRouteHealthStartedAtKey).Int64()
	if err != nil && err != redis.Nil {
		return err
	}
	seen := make(map[ChannelMonitorRedisRouteHealthRouteKey]struct{}, len(routes))
	pending := make([]ChannelMonitorRedisRouteHealthRouteKey, 0, len(routes))
	for _, route := range routes {
		key, valid := NewChannelMonitorRedisRouteHealthRouteKey(route.ChannelID, route.ModelName)
		if _, exists := seen[key]; !valid || exists {
			continue
		}
		pending = append(pending, key)
		seen[key] = struct{}{}
	}
	for len(pending) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		count := min(len(pending), limits.maxRoutes, 128)
		keys := make([]string, 0, count*2)
		for _, key := range pending[:count] {
			keys = append(keys,
				ChannelMonitorRedisRouteHealthWindowKey(key.ChannelID, key.ModelName),
				channelMonitorRedisRouteHealthMetaKey(key.ChannelID, key.ModelName),
			)
		}
		rows, err := channelMonitorDashboardWindows.Run(
			ctx, projection.client, keys, cutoff, through, limits.maxSamples, limits.maxPayloadBytes, limits.maxMetaFields,
		).Slice()
		if err != nil {
			return err
		}
		if len(rows) == 0 || len(rows) > count {
			return ErrChannelMonitorRedisRouteHealthUnavailable
		}
	windows:
		for i, raw := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			pair, ok := raw.([]any)
			if !ok || len(pair) != 2 {
				continue
			}
			fields, ok := pair[0].([]any)
			members, valid := pair[1].([]any)
			if !ok || !valid || len(fields)%2 != 0 {
				continue
			}
			meta := make(map[string]string, len(fields)/2)
			for j := 0; j < len(fields); j += 2 {
				field, fieldOK := fields[j].(string)
				value, valueOK := fields[j+1].(string)
				if !fieldOK || !valueOK {
					continue windows
				}
				meta[field] = value
			}
			stored := make([]string, len(members))
			for j, member := range members {
				var valid bool
				stored[j], valid = member.(string)
				if !valid {
					continue windows
				}
			}
			key := pending[i]
			batch := ChannelMonitorRedisRouteHealthWindowBatch{
				RetentionStart: cutoff, ProjectionStartedAt: startedAt, CoverageStart: max(cutoff, startedAt),
				Windows: make(map[ChannelMonitorRedisRouteHealthRouteKey]ChannelMonitorRedisRouteHealthWindow, 1),
			}
			if _, err := batch.decodeWindow(key, meta, stored, now, startedAt, settings); err != nil {
				continue
			}
			window, found := batch.Windows[key]
			if !found {
				window.Snapshot.CoverageStart = batch.CoverageStart
				window.Snapshot.ProjectionStartedAt = batch.ProjectionStartedAt
			}
			consume(key, window)
		}
		pending = pending[len(rows):]
	}
	return nil
}
