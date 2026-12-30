package controller

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/model"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

// The dashboard and the overview share only today's unfiltered financial
// rows. Request counts, ordering and loss filters are applied independently.
var todayChannelProfits channelMonitorProfitCache

type channelMonitorProfitSnapshot struct {
	db       *gorm.DB
	day      int64
	settings channelMonitorProfitSettings
	response channelMonitorAnalyticsResponse
	expires  time.Time
}

type channelMonitorProfitCache struct {
	mu         sync.Mutex
	current    *channelMonitorProfitSnapshot
	generation uint64
	loads      singleflight.Group
}

func (cache *channelMonitorProfitCache) invalidate() {
	cache.mu.Lock()
	cache.generation++
	cache.current = nil
	cache.mu.Unlock()
}

func (cache *channelMonitorProfitCache) query(ctx context.Context, query channelMonitorAnalyticsQuery) (channelMonitorAnalyticsResponse, error) {
	db := model.DB
	for {
		if err := ctx.Err(); err != nil {
			return channelMonitorAnalyticsResponse{}, err
		}
		cache.mu.Lock()
		generation := cache.generation
		snapshot := cache.current
		if snapshot != nil && (query.ProfitSnapshot == "refresh" || snapshot.db != db ||
			snapshot.day != query.From || !time.Now().Before(snapshot.expires)) {
			cache.current = nil
			snapshot = nil
		}
		cache.mu.Unlock()

		reused := snapshot != nil
		if snapshot == nil {
			key := fmt.Sprintf("%p:%d:%d", db, query.From, generation)
			result := cache.loads.DoChan(key, func() (any, error) {
				// Closing one dialog must not cancel another reader's query.
				loadCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				full := query
				full.PageSize = channelMonitorAnalyticsMergeLimit
				loaded, err := loadChannelMonitorProfit(loadCtx, db, full)
				if err != nil {
					return nil, err
				}
				loaded.expires = time.Now().Add(10 * time.Second)
				cache.mu.Lock()
				if cache.generation == generation {
					cache.current = loaded
				}
				cache.mu.Unlock()
				return loaded, nil
			})
			select {
			case <-ctx.Done():
				return channelMonitorAnalyticsResponse{}, ctx.Err()
			case r := <-result:
				if r.Err != nil {
					return channelMonitorAnalyticsResponse{}, r.Err
				}
				snapshot = r.Val.(*channelMonitorProfitSnapshot)
			}
		}

		// A different node may have saved a new exclusion policy. Compare
		// against the policy read inside the financial transaction itself.
		settings, err := readChannelMonitorProfitSettings(ctx, db)
		if err != nil {
			return channelMonitorAnalyticsResponse{}, err
		}
		cache.mu.Lock()
		if generation != cache.generation || !slices.Equal(settings.CostOnlyAPIKeyIDs, snapshot.settings.CostOnlyAPIKeyIDs) {
			if cache.current == snapshot {
				cache.current = nil
			}
			cache.mu.Unlock()
			continue
		}
		cache.mu.Unlock()

		// The overview merges request fields into each row in place. Never
		// let these writes reach another reader or the shared snapshot.
		response := snapshot.response
		response.ProfitSnapshotSource = "fresh"
		if reused {
			response.ProfitSnapshotSource = "cached"
		}
		response.PageSize = query.PageSize
		response.Summary = maps.Clone(response.Summary)
		response.ScopeSummary = response.Summary
		response.Coverage.Reasons = slices.Clone(response.Coverage.Reasons)
		response.Items = make([]map[string]any, min(query.PageSize, len(snapshot.response.Items)))
		for i := range response.Items {
			response.Items[i] = maps.Clone(snapshot.response.Items[i])
		}
		return response, nil
	}
}
