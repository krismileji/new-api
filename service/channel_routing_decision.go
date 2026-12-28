package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const channelRoutingDecisionKey = "channel_routing_decision"
const channelRoutingAttemptsKey = "channel_routing_attempts"
const channelAffinityProtectedSelectionsKey = "channel_affinity_protected_selections"

func observeChannelRouting(c *gin.Context, retry bool) func(model.ChannelRoutingDecision) {
	return func(decision model.ChannelRoutingDecision) {
		decision.Retry = retry
		if retry {
			decision.Source = "retry"
		} else if decision.SkipAffinityBinding {
			// Admission can replace the initial choice before the first
			// attempt is recorded. Keep protected choices across reselection.
			protected, _ := common.GetContextKeyType[map[int]bool](c, channelAffinityProtectedSelectionsKey)
			if protected == nil {
				protected = make(map[int]bool)
				c.Set(channelAffinityProtectedSelectionsKey, protected)
			}
			protected[decision.ChannelID] = true
		}
		c.Set(channelRoutingDecisionKey, decision)
	}
}

// HTTP can bind the initial channel even after a successful retry. WebSocket
// calls pass their locked channel. Check the matching selection's snapshot.
func skipChannelAffinityBinding(c *gin.Context, channelID int, switchOnSuccess bool) bool {
	if !switchOnSuccess {
		protected, _ := common.GetContextKeyType[map[int]bool](c, channelAffinityProtectedSelectionsKey)
		if protected[channelID] {
			return true
		}
	}
	return ChannelRoutingSkipsAffinityBinding(c, channelID)
}

// ChannelRoutingSkipsAffinityBinding also applies to later generations on the
// same connection. Callers retain only the flag, never the request context.
func ChannelRoutingSkipsAffinityBinding(c *gin.Context, channelID int) bool {
	selected, _ := common.GetContextKeyType[model.ChannelRoutingDecision](c, channelRoutingDecisionKey)
	return selected.ChannelID == channelID && selected.SkipAffinityBinding
}

// ChannelRoutingPoolModel preserves an explicit route with model modifiers
// and resolves a base model or wildcard only when that pool was selected.
func ChannelRoutingPoolModel(c *gin.Context, group string, channelID int) string {
	selected, _ := common.GetContextKeyType[model.ChannelRoutingDecision](c, channelRoutingDecisionKey)
	if selected.ChannelID != channelID || selected.Group != group {
		return ""
	}
	return selected.MatchedPoolModel()
}

// A same-channel retry revalidates the route without running the selector.
// Do not let a trial that began during the retry delay bind the next request.
func MarkChannelRoutingTemporaryRetry(c *gin.Context, channelID int) {
	if c == nil {
		return
	}
	decision, _ := common.GetContextKeyType[model.ChannelRoutingDecision](c, channelRoutingDecisionKey)
	if decision.ChannelID == channelID {
		decision.SkipAffinityBinding = true
		c.Set(channelRoutingDecisionKey, decision)
	}
}

func MarkChannelRoutingConcurrencyFallback(c *gin.Context) {
	if value, exists := c.Get(channelRoutingDecisionKey); exists {
		if decision, ok := value.(model.ChannelRoutingDecision); ok {
			decision.Source = "concurrency_fallback"
			c.Set(channelRoutingDecisionKey, decision)
		}
	}
}

func channelRoutingDecisionForAttempt(c *gin.Context, channelID int) *model.ChannelRoutingDecision {
	if c == nil || channelID <= 0 {
		return nil
	}
	var decision model.ChannelRoutingDecision
	if value, exists := c.Get(channelRoutingDecisionKey); exists {
		decision, _ = value.(model.ChannelRoutingDecision)
	}
	if decision.ChannelID != channelID {
		decision = model.ChannelRoutingDecision{
			Source: "other", ChannelID: channelID, CandidateChannelID: channelID,
			Group: channelMonitorUsingGroup(c), Model: common.GetContextKeyString(c, constant.ContextKeyOriginalModel),
		}
	}
	_, specific := c.Get("specific_channel_id")
	if pin, found, _ := GetChannelConstraints(c).ResolvedPin(); specific || found && pin.ChannelId == channelID {
		decision.Source, decision.CandidateChannelID = "specific_channel", channelID
		decision.LogicalChannelID, decision.LogicalRevision = 0, 0
		decision.SnapshotRevision, decision.SnapshotGeneratedAt = 0, 0
	}
	return &decision
}

func beginChannelRoutingAttempt(c *gin.Context) {
	if c == nil {
		return
	}
	decision := channelRoutingDecisionForAttempt(c, common.GetContextKeyInt(c, constant.ContextKeyChannelId))
	if decision == nil {
		return
	}
	var attempts []model.ChannelRoutingDecision
	if value, exists := c.Get(channelRoutingAttemptsKey); exists {
		attempts, _ = value.([]model.ChannelRoutingDecision)
	}
	if len(attempts) > 0 && decision.AttemptNumber > 0 && decision.Source != "specific_channel" {
		decision.Source = "retry"
	}
	decision.AttemptNumber = len(attempts) + 1
	decision.Retry = decision.Retry || len(attempts) > 0
	c.Set(channelRoutingDecisionKey, *decision)
	c.Set(channelRoutingAttemptsKey, append(attempts, *decision))
}

func appendChannelRoutingAdminInfo(c *gin.Context, adminInfo map[string]interface{}) {
	if c == nil || adminInfo == nil {
		return
	}
	if attempts, exists := c.Get(channelRoutingAttemptsKey); exists {
		adminInfo["channel_routing"] = attempts
		return
	}
	if decision := channelRoutingDecisionForAttempt(c, common.GetContextKeyInt(c, constant.ContextKeyChannelId)); decision != nil {
		adminInfo["channel_routing"] = []model.ChannelRoutingDecision{*decision}
	}
}
