package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cachex"
	"github.com/gin-gonic/gin"
)

const strictAffinityBindingKey = "strict_affinity_binding"

func selectSessionAffinity(c *gin.Context, modelName, usingGroup string, preferredID int, options model.ChannelSelectionOptions) (*model.Channel, string, bool) {
	groups := []string{usingGroup}
	if usingGroup == "auto" {
		groups = GetRequestAutoGroups(c, common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	}
	path := common.NormalizeRelayPath(c.Request.URL.Path)
	options.Filters = GetChannelConstraints(c).Filters
	exclusions := channelAffinityCooldownExclusions(modelName)
	if RequestPolicy(c).SessionMode == "strict" {
		observe := options.ObserveRouting
		options.ObserveRouting = func(decision model.ChannelRoutingDecision) {
			c.Set(strictAffinityBindingKey, decision)
			if observe != nil {
				observe(decision)
			}
		}
	}
	temporarilyUnavailable := false
	for _, group := range groups {
		selected, status, _ := model.SelectChannelSmartScheduleAffinity(group, modelName, preferredID, path, exclusions, options)
		if selected == nil {
			temporarilyUnavailable = temporarilyUnavailable || status == model.ChannelSmartScheduleAffinityTemporarilyUnavailable
			continue
		}
		if usingGroup == "auto" {
			common.SetContextKey(c, constant.ContextKeyAutoGroup, group)
		}
		MarkChannelAffinityUsed(c, group, selected.Id)
		return selected, group, false
	}
	return nil, "", temporarilyUnavailable
}

// Admission may need another member after the first choice saturates. Keep
// retries within the binding selected before admission, including its revision.
func reselectStrictAffinityMember(param *RetryParam, binding model.ChannelRoutingDecision, options model.ChannelSelectionOptions) (*model.Channel, string, error) {
	if param.TokenGroup != binding.Group && param.TokenGroup != "auto" {
		return nil, binding.Group, nil
	}
	var decision model.ChannelRoutingDecision
	options.ObserveRouting = func(d model.ChannelRoutingDecision) { decision = d }
	channel, _, _ := model.SelectChannelSmartScheduleAffinity(binding.Group, param.ModelName, binding.ChannelID,
		common.NormalizeRelayPath(param.RequestPath), channelAffinityCooldownExclusions(param.ModelName), options)
	if channel == nil || decision.LogicalChannelID != binding.LogicalChannelID || decision.LogicalRevision != binding.LogicalRevision {
		return nil, binding.Group, nil
	}
	observeChannelRouting(param.Ctx, param.IsRetry)(decision)
	MarkChannelAffinityUsed(param.Ctx, binding.Group, channel.Id)
	return channel, binding.Group, nil
}

// RecordLockedChannelAffinity never hands an existing binding back to an older
// connection. The attempt records its actual group even for auto-group callers.
func RecordLockedChannelAffinity(c *gin.Context, channelID int) {
	bound, observed := common.GetContextKeyType[cachex.VersionedID](c, ginKeyChannelAffinityBinding)
	if !observed || (bound.ID != 0 && bound.ID != channelID) {
		return
	}
	RecordChannelAffinity(c, channelID)
}

func channelAffinityEligibleAtCompletion(c *gin.Context, channelID int) bool {
	meta, ok := getChannelAffinityMeta(c)
	if !ok {
		return false
	}
	group := RequestPolicy(c).SelectedGroup
	decision, _ := common.GetContextKeyType[model.ChannelRoutingDecision](c, channelRoutingDecisionKey)
	if decision.ChannelID == channelID && decision.Group != "" && decision.Group != "auto" {
		group = decision.Group
	}
	if group == "auto" {
		group = common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
	}
	// Explicit cache operations without a dispatched request have no route.
	if group == "" {
		return RequestPolicy(c).Attempts == 0 && decision.ChannelID == 0
	}
	options := applyChannelRateLimitCooldowns(meta.ModelName, ChannelSelectionOptionsForRequest(c, 0))
	return model.ChannelSmartScheduleAffinityEligibility(group, meta.ModelName, channelID,
		common.NormalizeRelayPath(meta.RequestPath), options) == model.ChannelSmartScheduleAffinityEligible
}

func PreferredChannelAffinityStatus(
	group string,
	modelName string,
	channelId int,
	requestPath string,
	options ...model.ChannelSelectionOptions,
) model.ChannelSmartScheduleAffinityStatus {
	return model.ChannelSmartScheduleAffinityCandidateEligibilityExcluding(
		group, modelName, channelId, requestPath,
		channelAffinityCooldownExclusions(modelName), options...,
	)
}

func SelectPreferredChannelAffinityMember(
	group string,
	modelName string,
	preferredChannelID int,
	requestPath string,
	options ...model.ChannelSelectionOptions,
) (*model.Channel, error) {
	return model.SelectChannelSmartScheduleAffinityMemberExcluding(
		group, modelName, preferredChannelID, requestPath,
		channelAffinityCooldownExclusions(modelName), options...,
	)
}

func channelAffinityCooldownExclusions(modelName string) map[int]struct{} {
	channelIDs := channelRateLimitCooldownChannelIds(modelName, common.GetTimestamp())
	excluded := make(map[int]struct{}, len(channelIDs))
	for _, channelID := range channelIDs {
		excluded[channelID] = struct{}{}
	}
	return excluded
}
