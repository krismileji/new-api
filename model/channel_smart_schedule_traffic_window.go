package model

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
)

// ChannelSmartScheduleTrafficWindow identifies the uninterrupted first-choice
// distribution of a pool. Scores and global route revisions are not boundaries.
type ChannelSmartScheduleTrafficWindow struct {
	Distribution string
	SinceMs      int64
	RecheckAt    int64                                `json:",omitempty"`
	FixedOrder   *channelSmartScheduleFixedOrderState `json:",omitempty"`
}

type channelSmartScheduleTrafficWindows map[string]map[string]ChannelSmartScheduleTrafficWindow

// Compare relative weights, including logical members. Scaling all weights,
// reordering candidates or moving an entire layer must not restart the window.
func channelSmartScheduleDistribution(routes []channelSmartScheduleCachedRoute, now int64) string {
	if len(routes) == 0 {
		return ""
	}
	routes = bestChannelSmartScheduleDegradedRoute(routes, now)
	highest, _ := channelSmartScheduleCachedRouteRouting(routes[0], true)
	var top []channelSmartScheduleLogicalMember
	var groups []string
	for _, route := range routes {
		priority, weight := channelSmartScheduleCachedRouteRouting(route, true)
		if priority < highest {
			continue
		}
		if priority > highest {
			top, groups = top[:0], groups[:0]
			highest = priority
		}
		top = append(top, channelSmartScheduleLogicalMember{channelID: route.channelId, weight: weight})
		if len(route.logicalMembers) > 0 {
			groups = append(groups, trafficWeights(route.logicalMembers, nil))
		} else {
			groups = append(groups, strconv.Itoa(route.channelId)+"=1")
		}
	}
	sum := sha256.Sum256([]byte(trafficWeights(top, groups)))
	return hex.EncodeToString(sum[:12])
}

func trafficWeights(members []channelSmartScheduleLogicalMember, groups []string) string {
	var divisor uint
	for _, member := range members {
		for n := member.weight; n != 0; {
			divisor, n = n, divisor%n
		}
	}
	parts := make([]string, 0, len(members))
	for i, member := range members {
		weight := uint(1)
		if divisor != 0 {
			weight = member.weight / divisor
		}
		if weight == 0 {
			continue
		}
		var name string
		if groups == nil {
			name = strconv.Itoa(member.channelID)
		} else {
			name = "(" + groups[i] + ")"
		}
		parts = append(parts, name+"="+strconv.FormatUint(uint64(weight), 10))
	}
	slices.Sort(parts)
	return strings.Join(parts, ",")
}

// Request-specific filters, saturation and previous attempts must not redefine
// the baseline distribution. Only pool-wide exclusions belong here.
func channelSmartSchedulePoolDistribution(
	routes []channelSmartScheduleCachedRoute, runtime *LogicalChannelRuntimeSnapshot,
	pool channelSmartScheduleRoutePool, overlays map[channelLogicalSmartScheduleRouteKey]channelLogicalSmartScheduleRouteOverlay,
	policy *channelSmartScheduleTrafficPolicy, cooling []int, now int64,
) string {
	available := matchingChannelSmartScheduleRoutes(routes, func(route *channelSmartScheduleCachedRoute) bool {
		return route.participates && route.trafficPausedUntil <= now
	})
	if len(cooling) > 0 {
		outside := matchingChannelSmartScheduleRoutes(available, func(route *channelSmartScheduleCachedRoute) bool {
			return !slices.Contains(cooling, route.channelId)
		})
		if eligible := channelSmartScheduleMonitorEligibleCandidates(outside, runtime, pool, overlays, policy, nil); len(eligible) > 0 {
			return channelSmartScheduleDistribution(eligible, now)
		}
	}
	eligible := channelSmartScheduleMonitorEligibleCandidates(available, runtime, pool, overlays, policy, nil)
	return channelSmartScheduleDistribution(eligible, now)
}

// Publish the boundary with the monitor companion, leaving the routing payload
// and its checksum unchanged. The previous map is immutable after publication.
func buildChannelSmartScheduleTrafficWindows(
	cache map[string]map[string][]channelSmartScheduleCachedRoute, runtime *LogicalChannelRuntimeSnapshot,
	overlays map[channelLogicalSmartScheduleRouteKey]channelLogicalSmartScheduleRouteOverlay,
	previous channelSmartScheduleTrafficWindows, atMs int64,
) channelSmartScheduleTrafficWindows {
	live := currentChannelSmartScheduleTrafficPolicy()
	// A Redis lease, a concurrent write or a stale revision can still reject
	// this build. Share the immutable configuration, never its live incumbents.
	policy := &channelSmartScheduleTrafficPolicy{
		enabled: live.enabled, faulted: live.faulted,
		allModels: live.allModels, modelsByGroup: live.modelsByGroup, orders: live.orders,
	}
	windows := make(channelSmartScheduleTrafficWindows)
	for group, models := range cache {
		for name, routes := range models {
			if !policy.managesPool(group, name) {
				continue
			}
			pool := channelSmartScheduleRoutePool{group, name}
			now := atMs / 1000
			window := previous[group][name]
			if policy.fixedOrder(pool).keepIncumbent() {
				policy.restoreFixedOrder(pool, live.fixedOrderState(pool))
				policy.restoreFixedOrder(pool, window.FixedOrder)
				available := matchingChannelSmartScheduleRoutes(routes, func(route *channelSmartScheduleCachedRoute) bool {
					return route.participates && route.trafficPausedUntil <= now
				})
				candidates := coalesceChannelSmartScheduleLogicalRoutesWithRouting(available, runtime, group, name, overlays)
				candidates = filterChannelSmartScheduleParticipatingCachedRoutes(candidates, group, name, policy)
				observeChannelSmartScheduleFixedOrder(candidates, runtime, pool, policy, now)
			}
			key := channelSmartSchedulePoolDistribution(routes, runtime, pool, overlays, policy, nil, now)
			if window.Distribution != key || window.SinceMs == 0 {
				window = ChannelSmartScheduleTrafficWindow{Distribution: key, SinceMs: atMs}
			}
			window.FixedOrder = policy.fixedOrderState(pool)
			// A timed pause can expire without another publication. Degraded
			// rankings can also expire independently of the snapshot.
			window.RecheckAt = 0
			for _, route := range routes {
				if route.stabilityState == ChannelSmartScheduleStabilityDegraded {
					window.RecheckAt = atMs / 1000
					break
				}
				for _, until := range [...]int64{route.trafficPausedUntil, route.manualPrimaryUntil} {
					if until > atMs/1000 && (window.RecheckAt == 0 || until < window.RecheckAt) {
						window.RecheckAt = until
					}
				}
			}
			// With failback disabled a cooldown can change the incumbent
			// independently of a snapshot publication.
			if window.FixedOrder != nil {
				window.RecheckAt = now
			}
			if windows[group] == nil {
				windows[group] = make(map[string]ChannelSmartScheduleTrafficWindow)
			}
			windows[group][name] = window
		}
	}
	return windows
}
