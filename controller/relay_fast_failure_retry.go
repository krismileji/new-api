package controller

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type relayRetryDecision uint8

const (
	relayRetryNone relayRetryDecision = iota
	relayRetryFastFailureSameChannel
	relayRetryOrdinary
)

type relayFastFailureRetryBudget struct {
	loaded                bool
	enabled               bool
	policies              smartScheduleGroupPolicies
	channelID             int
	used                  int
	rateLimitUsed         int
	rateLimitRetryCount   int
	rateLimitRetryDelayMs int
}

func (budget *relayFastFailureRetryBudget) decide(
	group string,
	modelName string,
	channelID int,
	attemptDuration time.Duration,
	fastFailureRetryable bool,
	ordinaryRetryable bool,
	statusCode int,
) (relayRetryDecision, time.Duration) {
	if fastFailureRetryable {
		if retryDelay, ok := budget.take(group, modelName, channelID, attemptDuration, statusCode); ok {
			return relayRetryFastFailureSameChannel, retryDelay
		}
	}
	if ordinaryRetryable {
		budget.resetChannelVisit()
		return relayRetryOrdinary, 0
	}
	return relayRetryNone, 0
}

func (budget *relayFastFailureRetryBudget) take(
	group string,
	modelName string,
	channelID int,
	attemptDuration time.Duration,
	statusCode int,
) (time.Duration, bool) {
	if channelID <= 0 || attemptDuration < 0 {
		return 0, false
	}
	if budget.channelID != channelID {
		budget.channelID = channelID
		budget.used = 0
		budget.rateLimitUsed = 0
	}
	if !budget.loaded {
		settings := getChannelMonitorSettings()
		budget.loaded = true
		budget.enabled = settings.SmartScheduleEnabled
		budget.policies = settings.SmartScheduleGroupPolicies
		budget.rateLimitRetryCount = settings.SmartScheduleRateLimitRetryCount
		budget.rateLimitRetryDelayMs = settings.SmartScheduleRateLimitRetryDelayMs
	}
	if !budget.enabled {
		return 0, false
	}

	for _, configured := range budget.policies {
		if configured.Group != group {
			continue
		}
		policy := configured.policy()
		if len(policy.Models) > 0 && !slices.Contains(policy.Models, modelName) {
			return 0, false
		}
		count, delayMs, used := policy.FastFailureSameChannelRetryCount, policy.FastFailureRetryDelayMs, &budget.used
		if statusCode == http.StatusTooManyRequests {
			count, delayMs, used = budget.rateLimitRetryCount, budget.rateLimitRetryDelayMs, &budget.rateLimitUsed
		}
		if count <= 0 || *used >= count {
			return 0, false
		}
		fastFailureThreshold := time.Duration(policy.FastFailureSeconds * float64(time.Second))
		if statusCode != http.StatusTooManyRequests && attemptDuration > fastFailureThreshold {
			return 0, false
		}
		*used++
		return time.Duration(delayMs) * time.Millisecond, true
	}
	return 0, false
}

func waitForRelayFastFailureRetry(ctx context.Context, delay time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	if delay <= 0 {
		return true
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (budget *relayFastFailureRetryBudget) resetChannelVisit() {
	budget.channelID = 0
	budget.used = 0
	budget.rateLimitUsed = 0
}

func resolveUnavailableSameChannelRetry(
	routing *relayRetryRouting,
	retryParam *service.RetryParam,
	budget *relayFastFailureRetryBudget,
	ordinaryRetryable bool,
) (bool, bool) {
	if routing == nil || !routing.takeSameChannelRetryUnavailable() {
		return false, false
	}
	if retryParam == nil || !ordinaryRetryable {
		return true, false
	}
	retryParam.IncreaseRetry()
	if budget != nil {
		budget.resetChannelVisit()
	}
	return true, true
}

func relayRetryGroup(c *gin.Context, tokenGroup string) string {
	if tokenGroup == "auto" {
		return common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
	}
	return tokenGroup
}

func isFastFailureSameChannelRetryable(c *gin.Context, err *types.NewAPIError) bool {
	if err == nil || types.IsSkipRetryError(err) || types.IsClientGoneError(err) {
		return false
	}
	switch err.GetErrorCode() {
	case types.ErrorCodeChannelInvalidBaseURL,
		types.ErrorCodeChannelParamOverrideInvalid,
		types.ErrorCodeChannelHeaderOverrideInvalid,
		types.ErrorCodeChannelModelMappedError:
		// These failures are deterministic for the selected channel. Retrying the
		// same channel only delays the ordinary retry that can select another one.
		return false
	}
	if service.ShouldIncludeErrorInRetry(err.ErrorWithStatusCode()) {
		return false
	}
	if _, specificChannel := c.Get("specific_channel_id"); specificChannel {
		return false
	}
	return shouldRetry(c, err, 1)
}
