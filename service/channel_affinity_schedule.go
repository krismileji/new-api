package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cachex"
	"github.com/gin-gonic/gin"
)

const strictAffinityBindingKey = "strict_affinity_binding"
const inferredAffinityGroupKey = "inferred_affinity_group"

func selectSessionAffinity(c *gin.Context, modelName, usingGroup string, preferredID int, options model.ChannelSelectionOptions) (*model.Channel, string, bool) {
	groups := []string{usingGroup}
	if usingGroup == "auto" {
		groups = GetRequestAutoGroups(c, common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	}
	path := common.NormalizeRelayPath(c.Request.URL.Path)
	binding, _ := common.GetContextKeyType[cachex.VersionedID](c, ginKeyChannelAffinityBinding)
	options.AffinityLogicalChannelID = binding.GroupID
	options.Filters = GetChannelConstraints(c).Filters
	if options.ObserveRouting == nil {
		options.ObserveRouting = observeChannelRouting(c, false)
	}
	if RequestPolicy(c).SessionMode == "strict" {
		observe := options.ObserveRouting
		options.ObserveRouting = func(decision model.ChannelRoutingDecision) {
			c.Set(strictAffinityBindingKey, decision)
			observe(decision)
		}
	}
	temporarilyUnavailable := false
	for _, group := range groups {
		groupOptions := applyChannelRateLimitCooldownsForGroup(group, modelName, options)
		selected, status, _ := model.SelectChannelSmartScheduleAffinity(group, modelName, preferredID, path, nil, groupOptions)
		if selected == nil {
			temporarilyUnavailable = temporarilyUnavailable || status == model.ChannelSmartScheduleAffinityTemporarilyUnavailable
			continue
		}
		if usingGroup == "auto" {
			common.SetContextKey(c, constant.ContextKeyAutoGroup, group)
		}
		// A legacy ID may resolve to a sibling. Keep the inferred group
		// separate from the exact version read for the conditional write.
		if binding.GroupID == 0 {
			c.Set(inferredAffinityGroupKey, ChannelRoutingLogicalID(c, selected.Id))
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
	options.AffinityLogicalChannelID = binding.LogicalChannelID
	options.ObserveRouting = func(d model.ChannelRoutingDecision) { decision = d }
	options = applyChannelRateLimitCooldownsForGroup(binding.Group, param.ModelName, options)
	channel, _, _ := model.SelectChannelSmartScheduleAffinity(binding.Group, param.ModelName, binding.ChannelID,
		common.NormalizeRelayPath(param.RequestPath), nil, options)
	if channel == nil || decision.LogicalChannelID != binding.LogicalChannelID || decision.LogicalRevision != binding.LogicalRevision {
		return nil, binding.Group, nil
	}
	observeChannelRouting(param.Ctx, param.IsRetry)(decision)
	MarkChannelAffinityUsed(param.Ctx, binding.Group, channel.Id)
	return channel, binding.Group, nil
}

// ChannelRoutingLogicalID returns the logical group used for this dispatch,
// even if the channel moves before the response finishes.
func ChannelRoutingLogicalID(c *gin.Context, channelID int) int64 {
	decision, _ := common.GetContextKeyType[model.ChannelRoutingDecision](c, channelRoutingDecisionKey)
	if decision.ChannelID != channelID {
		return 0
	}
	return decision.LogicalChannelID
}

func sameAffinityTarget(c *gin.Context, previous cachex.VersionedID, channelID int, logicalID int64) bool {
	groupID := previous.GroupID
	if groupID == 0 {
		groupID, _ = common.GetContextKeyType[int64](c, inferredAffinityGroupKey)
	}
	if groupID > 0 {
		return groupID == logicalID
	}
	return previous.ID == channelID
}

// RecordLockedChannelAffinity never hands an existing binding back to an older
// connection. The attempt records its actual group even for auto-group callers.
func RecordLockedChannelAffinity(c *gin.Context, channelID int, logicalID int64) {
	bound, observed := common.GetContextKeyType[cachex.VersionedID](c, ginKeyChannelAffinityBinding)
	if !observed || (bound.ID != 0 && bound.ID != channelID) || (bound.GroupID != 0 && logicalID != 0 && bound.GroupID != logicalID) {
		return
	}
	recordChannelAffinity(c, channelID, logicalID)
}

func channelAffinityEligibleAtCompletion(c *gin.Context, channelID int, logicalID int64) bool {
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
	options := applyChannelRateLimitCooldownsForGroup(group, meta.ModelName, ChannelSelectionOptionsForRequest(c, 0))
	options.AffinityLogicalChannelID = logicalID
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
		nil, channelAffinityCooldownOptions(group, modelName, options),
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
		nil, channelAffinityCooldownOptions(group, modelName, options),
	)
}

func channelAffinityCooldownOptions(group, modelName string, options []model.ChannelSelectionOptions) model.ChannelSelectionOptions {
	var selection model.ChannelSelectionOptions
	if len(options) > 0 {
		selection = options[len(options)-1]
	}
	return applyChannelRateLimitCooldownsForGroup(group, modelName, selection)
}
