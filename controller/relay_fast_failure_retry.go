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

// Keep attempt measurement separate from the request-wide retry deadline.
var relayAttemptElapsed = time.Since

const (
	relayRetryNone relayRetryDecision = iota
	relayRetryFastFailureSameChannel
	relayRetrySlowFailureSameChannel
	relayRetryOrdinary
)

type relayFastFailureRetryBudget struct {
	ctx                   *gin.Context
	loaded                bool
	enabled               bool
	policies              smartScheduleGroupPolicies
	channelID             int
	used                  int
	slowUsed              int
	firstAttemptAt        time.Time
	slowRetryDeadline     time.Time
	rateLimitUsed         int
	rateLimitRetryCount   int
	rateLimitRetryDelayMs int
}

// Time spent on earlier channels, admission and retry delays counts against
// the slow retry window. Only a new request gets a fresh clock.
func (budget *relayFastFailureRetryBudget) beginAttempt() time.Time {
	now := time.Now()
	if budget.firstAttemptAt.IsZero() {
		budget.firstAttemptAt = now
	}
	return now
}

// Preserve the existing fast and 429 paths. A synthetic gateway error (for
// example an empty 200 response) must never opt a request into slow replay.
func sameChannelRetryStatus(c *gin.Context, status int, allowSlow bool) int {
	if status == http.StatusTooManyRequests {
		return status
	}
	if !allowSlow || !service.WasChannelDailyCostRequestDispatched(c) {
		return 0
	}
	// Retry eligibility uses the mapped error. Only the original upstream
	// status may match the slow retry list.
	upstream := common.GetContextKeyInt(c, service.UpstreamResponseStatusContextKey)
	if upstream < 500 || upstream > 599 {
		return 0
	}
	return upstream
}

func (budget *relayFastFailureRetryBudget) decide(
	group string,
	modelName string,
	channelID int,
	attemptDuration time.Duration,
	sameChannelRetryable bool,
	ordinaryRetryable bool,
	statusCode int,
) (relayRetryDecision, time.Duration) {
	budget.slowRetryDeadline = time.Time{}
	if sameChannelRetryable {
		if decision, delay := budget.take(group, modelName, channelID, attemptDuration, statusCode); decision != relayRetryNone {
			return decision, delay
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
) (relayRetryDecision, time.Duration) {
	if channelID <= 0 || attemptDuration < 0 {
		return relayRetryNone, 0
	}
	if budget.channelID != channelID {
		budget.resetChannelVisit()
		budget.channelID = channelID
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
		return relayRetryNone, 0
	}

	for _, configured := range budget.policies {
		if configured.Group != group {
			continue
		}
		policy := configured.policy()
		fastFailureThreshold := time.Duration(policy.FastFailureSeconds * float64(time.Second))
		if budget.ctx != nil && statusCode >= 500 && attemptDuration > fastFailureThreshold &&
			policy.SlowFailureSameChannelRetryCount > 0 && len(policy.Models) > 0 {
			if matched := service.ChannelRoutingPoolModel(budget.ctx, group, channelID); matched != "" {
				modelName = matched
			}
		}
		if len(policy.Models) > 0 && !slices.Contains(policy.Models, modelName) {
			return relayRetryNone, 0
		}
		if statusCode == http.StatusTooManyRequests {
			if budget.rateLimitUsed >= budget.rateLimitRetryCount {
				return relayRetryNone, 0
			}
			budget.rateLimitUsed++
			return relayRetryFastFailureSameChannel, time.Duration(budget.rateLimitRetryDelayMs) * time.Millisecond
		}
		// Alternating fast and slow failures cannot stack both allowances.
		fast, slow := policy.FastFailureSameChannelRetryCount, policy.SlowFailureSameChannelRetryCount
		if budget.used+budget.slowUsed >= max(fast, slow) {
			return relayRetryNone, 0
		}
		if attemptDuration <= fastFailureThreshold {
			if budget.used >= fast {
				return relayRetryNone, 0
			}
			budget.used++
			return relayRetryFastFailureSameChannel, time.Duration(policy.FastFailureRetryDelayMs) * time.Millisecond
		}
		if budget.slowUsed >= slow || !slices.Contains(policy.SlowFailureRetryStatusCodes, statusCode) {
			return relayRetryNone, 0
		}
		delay := time.Duration(policy.SlowFailureRetryDelayMs) * time.Millisecond
		window := time.Duration(policy.SlowFailureRetryMaxSeconds) * time.Second
		deadline := budget.firstAttemptAt.Add(window)
		if !time.Now().Add(delay).Before(deadline) {
			return relayRetryNone, 0
		}
		budget.slowRetryDeadline = deadline
		budget.slowUsed++
		return relayRetrySlowFailureSameChannel, delay
	}
	return relayRetryNone, 0
}

func (budget *relayFastFailureRetryBudget) waitForSameChannelRetry(ctx context.Context, delay time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	if !budget.slowRetryDeadline.IsZero() {
		delay = min(delay, time.Until(budget.slowRetryDeadline))
	}
	if delay <= 0 {
		return true
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

func (budget *relayFastFailureRetryBudget) resetChannelVisit() {
	budget.channelID = 0
	budget.used = 0
	budget.slowUsed = 0
	budget.slowRetryDeadline = time.Time{}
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
	return true, budget.useOrdinaryRetry(retryParam, ordinaryRetryable)
}

func (budget *relayFastFailureRetryBudget) useOrdinaryRetry(retryParam *service.RetryParam, allowed bool) bool {
	if retryParam == nil || !allowed {
		return false
	}
	retryParam.IncreaseRetry()
	if budget != nil {
		budget.resetChannelVisit()
	}
	return true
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
