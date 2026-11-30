package controller

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

const (
	channelMonitorSmartScheduleTaskType                    = "channel_smart_schedule"
	channelSmartScheduleAdjustmentUpdated                  = "updated"
	channelSmartScheduleAdjustmentUnchanged                = "unchanged"
	channelSmartScheduleAdjustmentSkipped                  = "skipped"
	channelSmartScheduleAdjustmentFailed                   = "failed"
	channelMonitorSmartScheduleMinWeight                   = 10
	channelMonitorSmartScheduleMaxWeight                   = 100
	channelMonitorSmartScheduleAllocationWeightTotal       = 1000
	channelMonitorSmartScheduleTemporaryWeightTotal        = 10000
	channelMonitorSmartScheduleAllocationScoreFloor        = 0.01
	channelMonitorSmartScheduleFallbackMinSamples          = 5
	channelMonitorSmartScheduleBaselinePriority      int64 = 80
	channelMonitorSmartScheduleDegradedPriority      int64 = 0
	channelMonitorSmartScheduleDegradedWeight        uint  = 0
	maxChannelSmartScheduleTaskFailureDetails              = 100
)

type channelSmartScheduleTaskHandler struct {
	sendEmail func(subject, receiver, content string) error
}

type channelSmartScheduleTaskPayload struct {
	ForceReset           bool     `json:"force_reset,omitempty"`
	TriggerSource        string   `json:"trigger_source,omitempty"`
	TriggerCount         int      `json:"trigger_count,omitempty"`
	FirstRequestedAt     int64    `json:"first_requested_at,omitempty"`
	LastRequestedAt      int64    `json:"last_requested_at,omitempty"`
	DirtyReasons         []string `json:"dirty_reasons,omitempty"`
	ConflictRetryAttempt int      `json:"conflict_retry_attempt,omitempty"`
	RetryNotBefore       int64    `json:"retry_not_before,omitempty"`
}

const channelSmartScheduleTriggerFallback = "channel_monitor.unspecified"

func newChannelSmartScheduleTaskPayload(source string, dirtyReasons ...string) channelSmartScheduleTaskPayload {
	source = strings.TrimSpace(source)
	if source == "" {
		source = channelSmartScheduleTriggerFallback
	}
	reasons := normalizeChannelSmartScheduleDirtyReasons(dirtyReasons...)
	if len(reasons) == 0 {
		reasons = []string{"unspecified"}
	}
	now := common.GetTimestamp()
	return channelSmartScheduleTaskPayload{
		TriggerSource:    source,
		TriggerCount:     1,
		FirstRequestedAt: now,
		LastRequestedAt:  now,
		DirtyReasons:     reasons,
	}
}

func normalizeChannelSmartScheduleDirtyReasons(reasons ...string) []string {
	seen := make(map[string]struct{}, len(reasons))
	result := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		reason = strings.TrimSpace(reason)
		if reason == "" {
			continue
		}
		if _, exists := seen[reason]; exists {
			continue
		}
		seen[reason] = struct{}{}
		result = append(result, reason)
	}
	sort.Strings(result)
	return result
}

// MergeRequiredSystemTaskPayload is called by the required-task enqueue path
// while a pending smart-schedule task is locked. It merges trigger attribution,
// reset requests and conflict deadlines; calculations use current task inputs.
func (payload channelSmartScheduleTaskPayload) MergeRequiredSystemTaskPayload(existing string) (string, error) {
	merged := payload
	var previous channelSmartScheduleTaskPayload
	if strings.TrimSpace(existing) != "" {
		if err := common.UnmarshalJsonStr(existing, &previous); err != nil {
			return "", err
		}
	}
	if previous.TriggerCount < 0 {
		previous.TriggerCount = 0
	}
	if merged.TriggerCount <= 0 {
		merged.TriggerCount = 1
	}
	previous.ForceReset = previous.ForceReset || merged.ForceReset
	// Fresh input must not inherit a retry delay. Coalescing two retries keeps
	// the earliest deadline so repeated requests cannot postpone recovery.
	if previous.ConflictRetryAttempt > 0 && merged.ConflictRetryAttempt > 0 {
		previous.ConflictRetryAttempt = max(previous.ConflictRetryAttempt, merged.ConflictRetryAttempt)
		previous.RetryNotBefore = min(previous.RetryNotBefore, merged.RetryNotBefore)
	} else {
		previous.ConflictRetryAttempt = 0
		previous.RetryNotBefore = 0
	}
	if previous.TriggerSource == "" {
		previous.TriggerSource = merged.TriggerSource
	}
	if previous.TriggerSource == "" {
		previous.TriggerSource = channelSmartScheduleTriggerFallback
	}
	previous.TriggerCount += merged.TriggerCount
	if previous.FirstRequestedAt <= 0 || (merged.FirstRequestedAt > 0 && merged.FirstRequestedAt < previous.FirstRequestedAt) {
		previous.FirstRequestedAt = merged.FirstRequestedAt
	}
	if merged.LastRequestedAt > previous.LastRequestedAt {
		previous.LastRequestedAt = merged.LastRequestedAt
	}
	previous.DirtyReasons = normalizeChannelSmartScheduleDirtyReasons(append(previous.DirtyReasons, merged.DirtyReasons...)...)
	if len(previous.DirtyReasons) == 0 {
		previous.DirtyReasons = []string{"unspecified"}
	}
	encoded, err := common.Marshal(previous)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

type channelSmartSchedulePerformance struct {
	SampleGroupCount                     int
	FirstTokenSampleCount                int
	FirstTokenDurationSampleCount        int64
	TPSSampleCount                       int
	AverageFirstTokenMs                  *float64
	WinsorizedAverageFirstTokenMs        *float64
	FirstTokenP50Ms                      *float64
	FirstTokenP95Ms                      *float64
	FirstTokenDurationBuckets            []model.ChannelMonitorDurationBucket
	AverageTPS                           *float64
	LastUsedTime                         int64
	StabilitySampleCount                 int64
	Stability                            *float64
	StabilitySuccessCount                int64
	StabilityFailureCount                int64
	StabilityFinalFailureCount           int64
	StabilityRetryFailureCount           int64
	StabilityRetryFailureDurationTotalMs float64
	StabilityFailureDurationBuckets      []model.ChannelMonitorFailureDurationBucket
	JitterAvailable                      bool
	JitterThresholdMs                    *float64
	JitterSampleCount                    int64
	JitterSlowCount                      int64
	JitterAllowedCount                   int64
	JitterPenalty                        float64
}

type channelSmartScheduleCandidate struct {
	FirstTokenContextAdjusted             bool
	ChannelId                             int
	SampleGroupCount                      int
	CurrentPriority                       int64
	CurrentWeight                         uint
	Ratio                                 *float64
	CostRatio                             *float64
	GroupRatio                            *float64
	GrossMargin                           *float64
	EconomicRole                          string
	FirstTokenMs                          *float64
	TPS                                   *float64
	FirstTokenSampleCount                 int
	TPSSampleCount                        int
	StabilitySampleCount                  int64
	Stability                             *float64
	StabilityAvailable                    bool
	ManualPrimary                         bool
	PreviousBaseRank                      int
	ManualTargetPriority                  int64
	HealthState                           string
	HealthPressure                        float64
	HealthErrorPressure                   float64
	HealthLatencyPressure                 float64
	HealthEvidence                        bool
	HealthSampleCount                     int64
	HealthLastSampleAt                    int64
	SampleDebt                            int
	MinComparableChannels                 int
	HealthErrorRequestPercent             float64
	HealthRiskRequestPercent              float64
	HealthFirstTokenWarningRequestPercent float64
	HealthHealthyRequestPercent           float64
	HealthWindowMinutes                   int
	HealthWindowRequests                  int
}

type channelSmartSchedulePlanItem struct {
	ChannelId        int
	Score            float64
	ScoreDetails     *model.ChannelSmartScheduleScoreDetails
	ScoringEligible  bool
	CurrentPriority  int64
	CurrentWeight    uint
	TargetPriority   int64
	TargetWeight     uint
	Scored           bool
	SkipReason       string
	BaseRank         int
	BasePriority     int64
	BaseWeight       uint
	PreviousBaseRank int
}

type channelSmartSchedulePlan struct {
	Items           []channelSmartSchedulePlanItem
	Skipped         map[int]string
	Details         map[int]*model.ChannelSmartScheduleScoreDetails
	RawWinnerId     int
	ActualPrimaryId int
}

type channelSmartScheduleTaskFailure struct {
	ChannelId   int    `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	Group       string `json:"group"`
	Model       string `json:"model"`
	Stage       string `json:"failure_stage"`
	Error       string `json:"error"`
}

type channelSmartScheduleTaskAdjustment struct {
	ChannelId                          int                                     `json:"channel_id"`
	ChannelName                        string                                  `json:"channel_name"`
	Group                              string                                  `json:"group"`
	Model                              string                                  `json:"model"`
	Action                             string                                  `json:"action"`
	OldPriority                        int64                                   `json:"old_priority"`
	NewPriority                        int64                                   `json:"new_priority"`
	OldWeight                          uint                                    `json:"old_weight"`
	NewWeight                          uint                                    `json:"new_weight"`
	Score                              *float64                                `json:"score,omitempty"`
	ScoreDetails                       *model.ChannelSmartScheduleScoreDetails `json:"score_details,omitempty"`
	Reason                             string                                  `json:"reason"`
	ManualPrimary                      bool                                    `json:"manual_primary,omitempty"`
	ManualPrimaryUntil                 int64                                   `json:"manual_primary_until,omitempty"`
	ManualPrimaryAllowStabilityDegrade bool                                    `json:"manual_primary_allow_stability_degrade,omitempty"`
	FailureStage                       string                                  `json:"failure_stage,omitempty"`
	PreviousEffectiveTime              int64                                   `json:"previous_effective_time,omitempty"`
	PreviousEffectivePriority          int64                                   `json:"previous_effective_priority"`
	PreviousEffectiveWeight            uint                                    `json:"previous_effective_weight"`
}

type channelSmartScheduleTaskResult struct {
	ForceReset               bool                                 `json:"force_reset"`
	GroupPolicies            smartScheduleGroupPolicies           `json:"group_policies,omitempty"`
	GroupPolicyCount         int                                  `json:"group_policy_count,omitempty"`
	PerformanceWindowMinutes int                                  `json:"performance_window_minutes"`
	StabilityWindowMinutes   int                                  `json:"stability_window_minutes"`
	Total                    int                                  `json:"total"`
	Planned                  int                                  `json:"planned"`
	Updated                  int                                  `json:"updated"`
	Unchanged                int                                  `json:"unchanged"`
	Skipped                  int                                  `json:"skipped"`
	Failed                   int                                  `json:"failed"`
	Failures                 []channelSmartScheduleTaskFailure    `json:"failures,omitempty"`
	FailureDetailsTruncated  bool                                 `json:"failure_details_truncated,omitempty"`
	Adjustments              []channelSmartScheduleTaskAdjustment `json:"adjustments,omitempty"`
	retryRequired            bool
}

func init() {
	service.RegisterSystemTaskHandler(channelSmartScheduleTaskHandler{})
}

func (channelSmartScheduleTaskHandler) Type() string {
	return channelMonitorSmartScheduleTaskType
}

func (handler channelSmartScheduleTaskHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	var summary channelSmartScheduleTaskResult
	var runErr error
	notifyFailure := true
	defer func() {
		if !notifyFailure || ctx.Err() != nil || (runErr == nil && summary.Failed == 0) {
			return
		}
		if err := channelSmartScheduleFailureNotifications.notify(
			ctx, getChannelMonitorSettings(), task.TaskID, summary, runErr, time.Now(), handler.sendEmail,
		); err != nil {
			common.SysError(err.Error())
		}
	}()
	payload := channelSmartScheduleTaskPayload{}
	if err := task.DecodePayload(&payload); err != nil {
		runErr = fmt.Errorf("读取智能调度任务参数失败: %w", err)
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, channelSmartScheduleTaskResult{}, err)
		return
	}
	if delay := time.Until(time.Unix(payload.RetryNotBefore, 0)); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			runErr = ctx.Err()
			finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, summary, runErr)
			return
		case <-timer.C:
		}
	}
	summary, runErr = runChannelSmartScheduleOnce(
		ctx,
		service.NewSystemTaskProgressReporter(task, runnerID),
		payload.ForceReset,
	)
	if summary.retryRequired && ctx.Err() == nil {
		retry := newChannelSmartScheduleConflictRetry(payload, time.Now())
		if _, _, err := service.EnqueueRequiredSystemTask(channelMonitorSmartScheduleTaskType, retry); err != nil {
			runErr = fmt.Errorf("%w；安排智能调度冲突重试失败：%v", runErr, err)
		}
	}
	detailInputs := make([]model.ChannelSmartScheduleExecutionDetailInput, 0, len(summary.Adjustments))
	for index, adjustment := range summary.Adjustments {
		detailInputs = append(detailInputs, model.ChannelSmartScheduleExecutionDetailInput{
			AdjustmentIndex: index,
			Payload:         adjustment,
		})
	}
	storedSummary := summary
	storedSummary.Adjustments = nil
	status := model.SystemTaskStatusSucceeded
	errorMessage := ""
	if runErr != nil {
		status = model.SystemTaskStatusFailed
		errorMessage = runErr.Error()
	}
	if err := model.FinishChannelSmartScheduleTaskWithExecutionDetails(
		task.TaskID,
		runnerID,
		status,
		storedSummary,
		errorMessage,
		detailInputs,
	); err == nil {
		if runErr == nil {
			for _, adjustment := range summary.Adjustments {
				enqueueChannelSmartScheduleAdaptiveRefresh(adjustment.ChannelId, adjustment.Model)
			}
		}
		return
	} else if errors.Is(err, model.ErrSystemTaskLockLost) {
		notifyFailure = false
		common.SysLog(fmt.Sprintf("system task %s failed to persist result: %v", task.TaskID, err))
		return
	} else if runErr == nil {
		runErr = fmt.Errorf("保存智能调度任务结果和执行评分明细失败: %w", err)
	} else {
		runErr = fmt.Errorf("%w（保存智能调度任务结果和执行评分明细失败：%v）", runErr, err)
	}
	finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, storedSummary, runErr)
}

func RunChannelMonitorSmartSchedule(c *gin.Context) {
	settings := getChannelMonitorSettings()
	if len(settings.SmartScheduleGroupPolicies) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "智能调度已禁用，请先配置至少一个完整的分组策略"})
		return
	}
	if !settings.SmartScheduleEnabled {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "智能调度已禁用"})
		return
	}
	payload := newChannelSmartScheduleTaskPayload("manual_run", "manual_request")
	task, created, err := service.EnqueueSystemTask(channelMonitorSmartScheduleTaskType, payload)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"created": created,
			"task":    task.ToResponse(),
		},
	})
}

func (result *channelSmartScheduleTaskResult) recordFailure(
	channelId int,
	channelName string,
	group string,
	modelName string,
	stage string,
	failure error,
) string {
	result.Failed++
	message := "智能调度更新失败"
	if failure != nil && failure.Error() != "" {
		message = failure.Error()
	}
	messageRunes := []rune(message)
	if len(messageRunes) > 255 {
		message = string(messageRunes[:255])
	}
	nameRunes := []rune(channelName)
	if len(nameRunes) > 128 {
		channelName = string(nameRunes[:128])
	}
	if len(result.Failures) >= maxChannelSmartScheduleTaskFailureDetails {
		result.FailureDetailsTruncated = true
		return message
	}
	result.Failures = append(result.Failures, channelSmartScheduleTaskFailure{
		ChannelId:   channelId,
		ChannelName: channelName,
		Group:       group,
		Model:       modelName,
		Stage:       stage,
		Error:       message,
	})
	return message
}

func (result *channelSmartScheduleTaskResult) recordAdjustment(adjustment channelSmartScheduleTaskAdjustment) {
	nameRunes := []rune(adjustment.ChannelName)
	if len(nameRunes) > 128 {
		adjustment.ChannelName = string(nameRunes[:128])
	}
	groupRunes := []rune(adjustment.Group)
	if len(groupRunes) > 128 {
		adjustment.Group = string(groupRunes[:128])
	}
	modelRunes := []rune(adjustment.Model)
	if len(modelRunes) > 128 {
		adjustment.Model = string(modelRunes[:128])
	}
	reasonRunes := []rune(adjustment.Reason)
	if len(reasonRunes) > 255 {
		adjustment.Reason = string(reasonRunes[:255])
	}
	result.Adjustments = append(result.Adjustments, adjustment)
}

func (result *channelSmartScheduleTaskResult) finalizeAdjustments() {
	sort.SliceStable(result.Adjustments, func(i int, j int) bool {
		left := result.Adjustments[i]
		right := result.Adjustments[j]
		if left.Action != right.Action {
			return channelSmartScheduleAdjustmentActionOrder(left.Action) < channelSmartScheduleAdjustmentActionOrder(right.Action)
		}
		if left.Group != right.Group {
			return left.Group < right.Group
		}
		if left.Model != right.Model {
			return left.Model < right.Model
		}
		return left.ChannelId < right.ChannelId
	})
}

func channelSmartScheduleAdjustmentActionOrder(action string) int {
	switch action {
	case channelSmartScheduleAdjustmentFailed:
		return 0
	case channelSmartScheduleAdjustmentUpdated:
		return 1
	case channelSmartScheduleAdjustmentSkipped:
		return 2
	case channelSmartScheduleAdjustmentUnchanged:
		return 3
	default:
		return 4
	}
}

func runChannelSmartScheduleOnce(ctx context.Context, reportProgress func(processed, total int), forceReset bool) (channelSmartScheduleTaskResult, error) {
	if reportProgress == nil {
		reportProgress = func(int, int) {}
	}
	settings := getChannelMonitorSettings()
	result := channelSmartScheduleTaskResult{
		ForceReset:               forceReset,
		GroupPolicies:            settings.SmartScheduleGroupPolicies,
		PerformanceWindowMinutes: settings.SmartSchedulePerformanceWindowMinutes,
		StabilityWindowMinutes:   settings.SmartScheduleGroupPolicies.maxStabilityWindowMinutes(),
	}
	if len(settings.SmartScheduleGroupPolicies) == 0 {
		return result, fmt.Errorf("智能调度已禁用，请先配置至少一个完整的分组策略")
	}
	if !settings.SmartScheduleEnabled {
		return result, fmt.Errorf("智能调度已禁用")
	}
	result, err := runChannelSmartScheduleByRouteOnce(ctx, reportProgress, forceReset, settings, result)
	result.finalizeAdjustments()
	return result, err
}
func channelSmartScheduleSavedTarget(priority int64, weight uint) (int64, uint) {
	if priority <= channelMonitorSmartScheduleDegradedPriority {
		priority = channelMonitorSmartScheduleBaselinePriority
	}
	if weight == 0 {
		weight = channelMonitorSmartScheduleMinWeight
	}
	return priority, weight
}

func planChannelSmartSchedule(candidates []channelSmartScheduleCandidate, strategy string, stabilityEnabled bool, applyMode string, minSamples int, forceReset bool) channelSmartSchedulePlan {
	return planChannelSmartScheduleWithScoring(
		candidates,
		strategy,
		stabilityEnabled,
		applyMode,
		minSamples,
		forceReset,
		defaultChannelSmartScheduleScoring(),
	)
}

func planChannelSmartScheduleWithScoring(candidates []channelSmartScheduleCandidate, strategy string, stabilityEnabled bool, applyMode string, minSamples int, forceReset bool, scoring channelSmartScheduleScoring) channelSmartSchedulePlan {
	if applyMode == channelMonitorSmartScheduleApplyPriorityWeight {
		return planChannelSmartSchedulePriorityWeight(
			candidates, strategy, stabilityEnabled, minSamples, forceReset, scoring,
		)
	}
	plan := channelSmartSchedulePlan{
		Skipped: make(map[int]string),
		Details: make(map[int]*model.ChannelSmartScheduleScoreDetails),
	}
	if minSamples <= 0 {
		minSamples = channelMonitorSmartScheduleFallbackMinSamples
	}
	if validateChannelSmartScheduleScoring(scoring) != nil {
		scoring = defaultChannelSmartScheduleScoring()
	}
	type cohort struct {
		Candidates     []channelSmartScheduleCandidate
		TargetPriority int64
	}
	manualPrimaryPriority := int64(0)
	normalCandidates := make([]channelSmartScheduleCandidate, 0, len(candidates))
	fallbackCandidates := make([]channelSmartScheduleCandidate, 0, len(candidates))
	candidateByChannel := make(map[int]channelSmartScheduleCandidate, len(candidates))
	minimumNormalPriority := int64(math.MaxInt64)
	for _, candidate := range candidates {
		candidateByChannel[candidate.ChannelId] = candidate
		if candidate.CurrentPriority > manualPrimaryPriority {
			manualPrimaryPriority = candidate.CurrentPriority
		}
		if candidate.EconomicRole == channelSmartScheduleEconomicRoleBreakEvenFallback {
			fallbackCandidates = append(fallbackCandidates, candidate)
			continue
		}
		normalCandidates = append(normalCandidates, candidate)
		if !candidate.ManualPrimary && candidate.CurrentPriority < minimumNormalPriority {
			minimumNormalPriority = candidate.CurrentPriority
		}
	}
	normalPriorityOffset := int64(0)
	if len(fallbackCandidates) > 0 && minimumNormalPriority < 2 {
		normalPriorityOffset = 2 - minimumNormalPriority
	}
	targetPriorityByChannel := make(map[int]int64, len(normalCandidates))
	cohorts := make(map[int64]*cohort)
	for _, candidate := range normalCandidates {
		details := channelSmartScheduleNewScoreDetails(
			candidate, strategy, stabilityEnabled, applyMode, minSamples, forceReset, scoring,
		)
		plan.Details[candidate.ChannelId] = details
		targetPriority := candidate.CurrentPriority
		if !candidate.ManualPrimary && normalPriorityOffset > 0 {
			if targetPriority > math.MaxInt64-normalPriorityOffset {
				targetPriority = math.MaxInt64
			} else {
				targetPriority += normalPriorityOffset
			}
		}
		targetPriorityByChannel[candidate.ChannelId] = targetPriority
		if reason := channelSmartScheduleCandidateSkipReasonWithScoring(candidate, strategy, stabilityEnabled, minSamples, scoring); reason != "" && !candidate.ManualPrimary {
			if targetPriority != candidate.CurrentPriority {
				channelSmartScheduleSetAdjustmentReason(
					details,
					reason+"；为保留 P1 保本兜底层，已统一抬升正常路由优先级",
				)
				details.Decision.AppliedPriority = targetPriority
				details.Decision.AppliedWeight = candidate.CurrentWeight
				plan.Items = append(plan.Items, channelSmartSchedulePlanItem{
					ChannelId: candidate.ChannelId, ScoreDetails: details,
					CurrentPriority: candidate.CurrentPriority, CurrentWeight: candidate.CurrentWeight,
					TargetPriority: targetPriority, TargetWeight: candidate.CurrentWeight,
					SkipReason: reason,
				})
				continue
			}
			plan.Skipped[candidate.ChannelId] = reason
			channelSmartScheduleSetAdjustmentReason(details, reason)
			continue
		}
		var key int64
		if applyMode == channelMonitorSmartScheduleApplyWeight {
			key = targetPriority
		}
		scheduleCohort := cohorts[key]
		if scheduleCohort == nil {
			scheduleCohort = &cohort{TargetPriority: targetPriority}
			cohorts[key] = scheduleCohort
		}
		scheduleCohort.Candidates = append(scheduleCohort.Candidates, candidate)
	}

	for _, scheduleCohort := range cohorts {
		minimumComparable := channelSmartScheduleMinimumComparableChannels(scheduleCohort.Candidates)
		cohortHasManualPrimary := false
		for _, candidate := range scheduleCohort.Candidates {
			if candidate.ManualPrimary {
				cohortHasManualPrimary = true
				break
			}
		}
		normalization := channelSmartScheduleBuildNormalization(scheduleCohort.Candidates, minSamples)

		items := make([]channelSmartSchedulePlanItem, 0, len(scheduleCohort.Candidates))
		invalidCandidates := make([]channelSmartScheduleCandidate, 0)
		for _, candidate := range scheduleCohort.Candidates {
			score, details, valid := channelSmartScheduleScoreCandidate(
				candidate, strategy, stabilityEnabled, applyMode, minSamples, forceReset, scoring, normalization,
			)
			if applyMode == channelMonitorSmartScheduleApplyWeight {
				priority := scheduleCohort.TargetPriority
				details.Cohort.Priority = &priority
			}
			plan.Details[candidate.ChannelId] = details
			if !valid {
				invalidCandidates = append(invalidCandidates, candidate)
				continue
			}
			targetPriority := targetPriorityByChannel[candidate.ChannelId]
			if candidate.ManualPrimary && applyMode == channelMonitorSmartScheduleApplyWeight {
				targetPriority = manualPrimaryPriority
			}
			items = append(items, channelSmartSchedulePlanItem{
				ChannelId:       candidate.ChannelId,
				Score:           score,
				ScoreDetails:    details,
				Scored:          true,
				CurrentPriority: candidate.CurrentPriority,
				CurrentWeight:   candidate.CurrentWeight,
				TargetPriority:  targetPriority,
				TargetWeight:    candidate.CurrentWeight,
			})
		}
		if !cohortHasManualPrimary && len(items) < minimumComparable {
			reason := fmt.Sprintf(
				"可比渠道不足（%d/%d），暂不产生相对评分",
				len(scheduleCohort.Candidates), minimumComparable,
			)
			for _, candidate := range scheduleCohort.Candidates {
				details := plan.Details[candidate.ChannelId]
				details.ComparisonState = model.ChannelSmartScheduleComparisonInsufficient
				details.BusinessScore = nil
				details.FinalScore = nil
				channelSmartScheduleSetAdjustmentReason(details, reason)
				targetPriority := targetPriorityByChannel[candidate.ChannelId]
				if targetPriority == candidate.CurrentPriority {
					plan.Skipped[candidate.ChannelId] = reason
					continue
				}
				plan.Items = append(plan.Items, channelSmartSchedulePlanItem{
					ChannelId: candidate.ChannelId, ScoreDetails: details,
					CurrentPriority: candidate.CurrentPriority, CurrentWeight: candidate.CurrentWeight,
					TargetPriority: targetPriority, TargetWeight: candidate.CurrentWeight,
					SkipReason: reason,
				})
			}
			continue
		}
		for _, candidate := range invalidCandidates {
			reason := "评分计算结果不可用"
			plan.Skipped[candidate.ChannelId] = reason
			channelSmartScheduleSetAdjustmentReason(plan.Details[candidate.ChannelId], reason)
		}

		currentPrimaryId := channelSmartScheduleCurrentPrimaryId(items)
		cohortManualPrimaryId := 0
		for _, candidate := range scheduleCohort.Candidates {
			if candidate.ManualPrimary {
				cohortManualPrimaryId = candidate.ChannelId
				break
			}
		}
		rawWinnerId := 0
		if ranked := channelSmartScheduleRankedItemIndexes(items, currentPrimaryId); len(ranked) > 0 {
			rawWinnerId = items[ranked[0]].ChannelId
		}
		effectivePrimaryId := channelSmartScheduleEffectivePrimaryId(
			items,
			currentPrimaryId,
			scoring.PrimarySwitchThresholdPercent/channelMonitorScorePercentageTotal,
			forceReset,
		)
		if cohortManualPrimaryId > 0 {
			effectivePrimaryId = cohortManualPrimaryId
		}
		if applyMode == channelMonitorSmartScheduleApplyWeight {
			channelSmartScheduleAssignPrimaryTrafficWeights(
				items,
				effectivePrimaryId,
				scoring.PrimaryTrafficPercent,
			)
		} else if applyMode == channelMonitorSmartScheduleApplyPriorityWeight {
			channelSmartScheduleAssignPriorityWeightTargets(items, effectivePrimaryId)
		}
		selectionReason := channelSmartScheduleSelectionReason(
			items, currentPrimaryId, rawWinnerId, effectivePrimaryId, cohortManualPrimaryId,
			scoring.PrimarySwitchThresholdPercent, forceReset,
		)
		for index := range items {
			details := items[index].ScoreDetails
			details.Decision.CurrentPrimaryChannelId = currentPrimaryId
			details.Decision.RawWinnerChannelId = rawWinnerId
			details.Decision.SelectedPrimaryChannelId = effectivePrimaryId
			details.Decision.ActualPrimaryChannelId = effectivePrimaryId
			details.Decision.SelectedPrimary = items[index].ChannelId == effectivePrimaryId
			details.Decision.AppliedPriority = items[index].TargetPriority
			details.Decision.AppliedWeight = items[index].TargetWeight
			details.Decision.ManualPrimaryChannelId = cohortManualPrimaryId
			details.Decision.SelectionReason = selectionReason
			channelSmartScheduleSetAdjustmentReason(details, details.Decision.AdjustmentReason)
		}
		plan.Items = append(plan.Items, items...)
	}

	if len(fallbackCandidates) > 0 {
		normalization := channelSmartScheduleBuildNormalization(fallbackCandidates, minSamples)
		fallbackItems := make([]channelSmartSchedulePlanItem, 0, len(fallbackCandidates))
		scoredFallbackItems := make([]channelSmartSchedulePlanItem, 0, len(fallbackCandidates))
		manualFallbackId := 0
		for _, candidate := range fallbackCandidates {
			if candidate.ManualPrimary {
				manualFallbackId = candidate.ChannelId
			}
			reason := channelSmartScheduleCandidateSkipReasonWithScoring(
				candidate, strategy, stabilityEnabled, minSamples, scoring,
			)
			item := channelSmartSchedulePlanItem{
				ChannelId: candidate.ChannelId, CurrentPriority: candidate.CurrentPriority,
				CurrentWeight: candidate.CurrentWeight, TargetPriority: 1,
				PreviousBaseRank: candidate.PreviousBaseRank, SkipReason: reason,
			}
			if reason == "" {
				score, details, valid := channelSmartScheduleScoreCandidate(
					candidate, strategy, stabilityEnabled, applyMode, minSamples, forceReset, scoring, normalization,
				)
				if valid {
					item.Score = score
					item.ScoreDetails = details
					item.Scored = true
				}
			}
			if item.ScoreDetails == nil {
				item.ScoreDetails = channelSmartScheduleNewScoreDetails(
					candidate, strategy, stabilityEnabled, applyMode, minSamples, forceReset, scoring,
				)
			}
			priority := int64(1)
			item.ScoreDetails.Cohort.Priority = &priority
			plan.Details[candidate.ChannelId] = item.ScoreDetails
			fallbackItems = append(fallbackItems, item)
			if item.Scored {
				scoredFallbackItems = append(scoredFallbackItems, item)
			}
		}
		fallbackIndexes := make([]int, len(fallbackItems))
		for index := range fallbackIndexes {
			fallbackIndexes[index] = index
		}
		channelSmartScheduleAssignProportionalWeights(
			fallbackItems,
			fallbackIndexes,
			channelMonitorSmartScheduleAllocationWeightTotal,
		)
		currentFallbackId := channelSmartScheduleCurrentPrimaryId(fallbackItems)
		rawFallbackId := 0
		if ranked := channelSmartScheduleRankedItemIndexes(scoredFallbackItems, currentFallbackId); len(ranked) > 0 {
			rawFallbackId = scoredFallbackItems[ranked[0]].ChannelId
		}
		selectedFallbackId := 0
		if len(normalCandidates) == 0 && len(fallbackItems) > 0 {
			if len(scoredFallbackItems) > 0 {
				selectedFallbackId = channelSmartScheduleEffectivePrimaryId(
					scoredFallbackItems,
					currentFallbackId,
					scoring.PrimarySwitchThresholdPercent/channelMonitorScorePercentageTotal,
					forceReset,
				)
			} else {
				selectedFallbackId = currentFallbackId
			}
			if selectedFallbackId == 0 {
				selectedFallbackId = fallbackItems[channelSmartScheduleRankedItemIndexes(fallbackItems, currentFallbackId)[0]].ChannelId
			}
			plan.RawWinnerId = rawFallbackId
			plan.ActualPrimaryId = selectedFallbackId
		}
		if manualFallbackId > 0 {
			plan.ActualPrimaryId = manualFallbackId
		}
		rankedFallbackIndexes := channelSmartScheduleRankedItemIndexes(fallbackItems, currentFallbackId)
		for rank, index := range rankedFallbackIndexes {
			item := &fallbackItems[index]
			item.BaseRank = len(normalCandidates) + rank + 1
			item.BasePriority = 1
			item.BaseWeight = item.TargetWeight
			candidate := candidateByChannel[item.ChannelId]
			if candidate.ManualPrimary {
				item.TargetPriority = max(manualPrimaryPriority, candidate.ManualTargetPriority, int64(2))
				item.TargetWeight = channelMonitorSmartScheduleAllocationWeightTotal
			}
			details := item.ScoreDetails
			details.Decision.CurrentPrimaryChannelId = currentFallbackId
			details.Decision.RawWinnerChannelId = rawFallbackId
			details.Decision.SelectedPrimaryChannelId = plan.ActualPrimaryId
			details.Decision.ActualPrimaryChannelId = plan.ActualPrimaryId
			details.Decision.SelectedPrimary = item.ChannelId == plan.ActualPrimaryId
			details.Decision.ManualPrimaryChannelId = manualFallbackId
			details.Decision.BaseRank = item.BaseRank
			details.Decision.BasePriority = item.BasePriority
			details.Decision.BaseWeight = item.BaseWeight
			details.Decision.AppliedPriority = item.TargetPriority
			details.Decision.AppliedWeight = item.TargetWeight
			details.Decision.SelectionReason = "正常路由可用时，P1 保本兜底层不承接正常流量"
			reason := "成本倍率与分组倍率相等，自动调度已放入 P1 保本兜底层"
			if candidate.ManualPrimary {
				details.Decision.SelectionReason = "管理员固定主渠道优先于自动经济分层"
				reason = "成本倍率与分组倍率相等，管理员固定结果覆盖 P1 保本兜底层"
			} else if len(normalCandidates) == 0 {
				details.Decision.SelectionReason = "当前没有正常盈利候选，P1 保本兜底层接管请求"
				reason = "成本倍率与分组倍率相等，当前没有正常盈利候选，P1 保本兜底层正在接管"
			}
			if item.SkipReason != "" {
				reason += "；" + item.SkipReason + "，层内按上一轮基础排名和渠道 ID 保持确定顺序"
			}
			channelSmartScheduleSetAdjustmentReason(details, reason)
		}
		plan.Items = append(plan.Items, fallbackItems...)
	}

	sort.Slice(plan.Items, func(i int, j int) bool {
		return plan.Items[i].ChannelId < plan.Items[j].ChannelId
	})
	return plan
}

type channelSmartScheduleRankedLayer struct {
	ScoredItems       []channelSmartSchedulePlanItem
	RankedItems       []channelSmartSchedulePlanItem
	CurrentPrimaryId  int
	RawWinnerId       int
	SelectedPrimaryId int
	Comparable        bool
}

func channelSmartScheduleRankCandidateLayer(
	candidates []channelSmartScheduleCandidate,
	strategy string,
	stabilityEnabled bool,
	minSamples int,
	forceReset bool,
	scoring channelSmartScheduleScoring,
	detailsByChannel map[int]*model.ChannelSmartScheduleScoreDetails,
) channelSmartScheduleRankedLayer {
	normalization := channelSmartScheduleBuildNormalization(candidates, minSamples)
	scoredItems := make([]channelSmartSchedulePlanItem, 0, len(candidates))
	pendingItems := make([]channelSmartSchedulePlanItem, 0, len(candidates))
	manualPrimaryId := 0
	eligibleCount := 0
	for _, candidate := range candidates {
		if candidate.ManualPrimary {
			manualPrimaryId = candidate.ChannelId
		}
		reason := channelSmartScheduleCandidateSkipReasonWithScoring(
			candidate, strategy, stabilityEnabled, minSamples, scoring,
		)
		item := channelSmartSchedulePlanItem{
			ChannelId:        candidate.ChannelId,
			CurrentPriority:  candidate.CurrentPriority,
			CurrentWeight:    candidate.CurrentWeight,
			TargetPriority:   candidate.CurrentPriority,
			PreviousBaseRank: candidate.PreviousBaseRank,
			SkipReason:       reason,
		}
		if reason == "" {
			item.ScoringEligible = true
			eligibleCount++
			score, details, valid := channelSmartScheduleScoreCandidate(
				candidate, strategy, stabilityEnabled, channelMonitorSmartScheduleApplyPriorityWeight,
				minSamples, forceReset, scoring, normalization,
			)
			if valid {
				item.Score = score
				item.ScoreDetails = details
				item.Scored = true
				scoredItems = append(scoredItems, item)
				detailsByChannel[candidate.ChannelId] = details
				continue
			}
			item.ScoreDetails = details
			reason = "评分计算结果不可用"
			item.SkipReason = reason
		}
		details := item.ScoreDetails
		if details == nil {
			details = channelSmartScheduleNewScoreDetails(
				candidate, strategy, stabilityEnabled, channelMonitorSmartScheduleApplyPriorityWeight,
				minSamples, forceReset, scoring,
			)
		}
		channelSmartScheduleSetAdjustmentReason(details, reason)
		item.ScoreDetails = details
		pendingItems = append(pendingItems, item)
		detailsByChannel[candidate.ChannelId] = details
	}
	minimumComparable := channelSmartScheduleMinimumComparableChannels(candidates)
	comparable := eligibleCount >= minimumComparable && len(scoredItems) >= minimumComparable
	if manualPrimaryId == 0 && !comparable {
		comparableCount := eligibleCount
		if comparableCount >= minimumComparable {
			comparableCount = len(scoredItems)
		}
		reason := fmt.Sprintf("可比渠道不足（%d/%d），暂不产生相对评分", comparableCount, minimumComparable)
		for index := range pendingItems {
			if pendingItems[index].SkipReason != "" {
				pendingItems[index].SkipReason = reason + "；" + pendingItems[index].SkipReason
			} else {
				pendingItems[index].SkipReason = reason
			}
			pendingItems[index].ScoreDetails.ComparisonState = model.ChannelSmartScheduleComparisonInsufficient
			channelSmartScheduleSetAdjustmentReason(pendingItems[index].ScoreDetails, pendingItems[index].SkipReason)
			detailsByChannel[pendingItems[index].ChannelId] = pendingItems[index].ScoreDetails
		}
		for _, item := range scoredItems {
			item.Scored = false
			item.SkipReason = reason
			item.ScoreDetails.ComparisonState = model.ChannelSmartScheduleComparisonInsufficient
			item.ScoreDetails.BusinessScore = nil
			item.ScoreDetails.FinalScore = nil
			channelSmartScheduleSetAdjustmentReason(item.ScoreDetails, reason)
			pendingItems = append(pendingItems, item)
			detailsByChannel[item.ChannelId] = item.ScoreDetails
		}
		scoredItems = nil
	}

	allCurrentItems := append(append([]channelSmartSchedulePlanItem(nil), scoredItems...), pendingItems...)
	currentPrimaryId := 0
	for _, item := range allCurrentItems {
		if item.PreviousBaseRank == 1 {
			currentPrimaryId = item.ChannelId
			break
		}
	}
	if currentPrimaryId == 0 {
		currentItems := allCurrentItems
		if manualPrimaryId > 0 {
			currentItems = make([]channelSmartSchedulePlanItem, 0, len(allCurrentItems)-1)
			for _, item := range allCurrentItems {
				if item.ChannelId != manualPrimaryId {
					currentItems = append(currentItems, item)
				}
			}
		}
		currentPrimaryId = channelSmartScheduleCurrentPrimaryId(currentItems)
	}
	rawWinnerId := 0
	if comparable {
		if ranked := channelSmartScheduleRankedItemIndexes(scoredItems, currentPrimaryId); len(ranked) > 0 {
			rawWinnerId = scoredItems[ranked[0]].ChannelId
		}
	}
	selectedPrimaryId := 0
	if len(scoredItems) > 0 {
		selectedPrimaryId = channelSmartScheduleEffectivePrimaryId(
			scoredItems,
			currentPrimaryId,
			scoring.PrimarySwitchThresholdPercent/channelMonitorScorePercentageTotal,
			forceReset,
		)
	} else if currentPrimaryId > 0 {
		selectedPrimaryId = currentPrimaryId
	}

	rankedItems := make([]channelSmartSchedulePlanItem, 0, len(candidates))
	if selectedPrimaryId > 0 {
		for _, item := range allCurrentItems {
			if item.ChannelId == selectedPrimaryId {
				rankedItems = append(rankedItems, item)
				break
			}
		}
	}
	for _, index := range channelSmartScheduleRankedItemIndexes(scoredItems, currentPrimaryId) {
		item := scoredItems[index]
		if item.ChannelId != selectedPrimaryId {
			rankedItems = append(rankedItems, item)
		}
	}
	sort.SliceStable(pendingItems, func(i int, j int) bool {
		if pendingItems[i].ScoringEligible != pendingItems[j].ScoringEligible {
			return pendingItems[i].ScoringEligible
		}
		leftRank := pendingItems[i].PreviousBaseRank
		rightRank := pendingItems[j].PreviousBaseRank
		if leftRank > 0 || rightRank > 0 {
			if leftRank <= 0 {
				return false
			}
			if rightRank <= 0 {
				return true
			}
			if leftRank != rightRank {
				return leftRank < rightRank
			}
		}
		return pendingItems[i].ChannelId < pendingItems[j].ChannelId
	})
	for _, item := range pendingItems {
		if item.ChannelId != selectedPrimaryId {
			rankedItems = append(rankedItems, item)
		}
	}
	if selectedPrimaryId == 0 && len(rankedItems) > 0 {
		selectedPrimaryId = rankedItems[0].ChannelId
	}
	return channelSmartScheduleRankedLayer{
		ScoredItems:       scoredItems,
		RankedItems:       rankedItems,
		CurrentPrimaryId:  currentPrimaryId,
		RawWinnerId:       rawWinnerId,
		SelectedPrimaryId: selectedPrimaryId,
		Comparable:        comparable,
	}
}

func planChannelSmartSchedulePriorityWeight(
	candidates []channelSmartScheduleCandidate,
	strategy string,
	stabilityEnabled bool,
	minSamples int,
	forceReset bool,
	scoring channelSmartScheduleScoring,
) channelSmartSchedulePlan {
	plan := channelSmartSchedulePlan{
		Skipped: make(map[int]string),
		Details: make(map[int]*model.ChannelSmartScheduleScoreDetails, len(candidates)),
	}
	if minSamples <= 0 {
		minSamples = channelMonitorSmartScheduleFallbackMinSamples
	}
	if validateChannelSmartScheduleScoring(scoring) != nil {
		scoring = defaultChannelSmartScheduleScoring()
	}

	normalCandidates := make([]channelSmartScheduleCandidate, 0, len(candidates))
	fallbackCandidates := make([]channelSmartScheduleCandidate, 0, len(candidates))
	manualPrimaryId := 0
	candidateByChannel := make(map[int]channelSmartScheduleCandidate, len(candidates))
	for _, candidate := range candidates {
		candidateByChannel[candidate.ChannelId] = candidate
		if candidate.ManualPrimary {
			manualPrimaryId = candidate.ChannelId
		}
		if candidate.EconomicRole == channelSmartScheduleEconomicRoleBreakEvenFallback {
			fallbackCandidates = append(fallbackCandidates, candidate)
			continue
		}
		normalCandidates = append(normalCandidates, candidate)
	}
	normalLayer := channelSmartScheduleRankCandidateLayer(
		normalCandidates, strategy, stabilityEnabled, minSamples, forceReset, scoring, plan.Details,
	)
	fallbackLayer := channelSmartScheduleRankCandidateLayer(
		fallbackCandidates, strategy, stabilityEnabled, minSamples, forceReset, scoring, plan.Details,
	)

	automaticLayer := normalLayer
	usingFallbackLayer := len(normalLayer.RankedItems) == 0
	if usingFallbackLayer {
		automaticLayer = fallbackLayer
	}
	actualPrimaryId := automaticLayer.SelectedPrimaryId
	if manualPrimaryId > 0 {
		actualPrimaryId = manualPrimaryId
	}

	selectionReason := "本轮没有可选主渠道"
	switch {
	case manualPrimaryId > 0:
		selectionReason = "管理员固定主渠道优先于本轮评分结果"
	case usingFallbackLayer && actualPrimaryId > 0:
		selectionReason = "当前没有正常盈利候选，选择 P1 保本兜底层接管请求"
	case automaticLayer.RawWinnerId > 0:
		selectionReason = channelSmartScheduleSelectionReason(
			automaticLayer.ScoredItems,
			automaticLayer.CurrentPrimaryId,
			automaticLayer.RawWinnerId,
			actualPrimaryId,
			0,
			scoring.PrimarySwitchThresholdPercent,
			forceReset,
		)
	case actualPrimaryId > 0:
		selectionReason = "当前没有足够的评分样本，按上一轮基础排名和渠道 ID 选择实际主渠道"
	}

	plan.Items = make([]channelSmartSchedulePlanItem, 0, len(candidates))
	normalPriorityOffset := int64(0)
	if len(fallbackLayer.RankedItems) > 0 {
		normalPriorityOffset = 1
	}
	for index, item := range normalLayer.RankedItems {
		item.BaseRank = index + 1
		item.BasePriority = int64(len(normalLayer.RankedItems)-index) + normalPriorityOffset
		item.BaseWeight = channelMonitorSmartScheduleAllocationWeightTotal
		item.TargetPriority = item.BasePriority
		item.TargetWeight = item.BaseWeight
		plan.Items = append(plan.Items, item)
	}
	fallbackIndexes := make([]int, 0, len(fallbackLayer.RankedItems))
	for index, item := range fallbackLayer.RankedItems {
		item.BaseRank = len(normalLayer.RankedItems) + index + 1
		item.BasePriority = 1
		item.TargetPriority = 1
		item.BaseWeight = item.CurrentWeight
		item.TargetWeight = item.CurrentWeight
		priority := int64(1)
		item.ScoreDetails.Cohort.Priority = &priority
		fallbackIndexes = append(fallbackIndexes, len(plan.Items))
		plan.Items = append(plan.Items, item)
	}
	if fallbackLayer.Comparable {
		channelSmartScheduleAssignProportionalWeights(
			plan.Items,
			fallbackIndexes,
			channelMonitorSmartScheduleAllocationWeightTotal,
		)
		for _, index := range fallbackIndexes {
			plan.Items[index].BaseWeight = plan.Items[index].TargetWeight
		}
	}

	manualPrimaryFloor := int64(1)
	for _, item := range plan.Items {
		manualPrimaryFloor = max(manualPrimaryFloor, item.BasePriority)
	}
	if manualPrimaryFloor < math.MaxInt64 {
		manualPrimaryFloor++
	}
	for index := range plan.Items {
		item := &plan.Items[index]
		candidate := candidateByChannel[item.ChannelId]
		if candidate.ManualPrimary {
			item.TargetPriority = max(item.TargetPriority, manualPrimaryFloor, candidate.ManualTargetPriority)
			item.TargetWeight = channelMonitorSmartScheduleAllocationWeightTotal
		}
		details := item.ScoreDetails
		details.Decision.CurrentPrimaryChannelId = automaticLayer.CurrentPrimaryId
		details.Decision.RawWinnerChannelId = automaticLayer.RawWinnerId
		details.Decision.SelectedPrimaryChannelId = actualPrimaryId
		details.Decision.ActualPrimaryChannelId = actualPrimaryId
		details.Decision.SelectedPrimary = item.ChannelId == actualPrimaryId
		details.Decision.ManualPrimaryChannelId = manualPrimaryId
		details.Decision.BaseRank = item.BaseRank
		details.Decision.BasePriority = item.BasePriority
		details.Decision.BaseWeight = item.BaseWeight
		details.Decision.AppliedPriority = item.TargetPriority
		details.Decision.AppliedWeight = item.TargetWeight
		details.Decision.SelectionReason = selectionReason
		if candidate.EconomicRole == channelSmartScheduleEconomicRoleBreakEvenFallback {
			reason := "成本倍率与分组倍率相等，自动调度已放入 P1 保本兜底层"
			if manualPrimaryId == item.ChannelId {
				reason = "成本倍率与分组倍率相等，管理员固定结果覆盖 P1 保本兜底层"
			} else if usingFallbackLayer {
				reason = "成本倍率与分组倍率相等，当前没有正常盈利候选，P1 保本兜底层正在接管"
			}
			if item.SkipReason != "" {
				reason += "；" + item.SkipReason + "，层内按上一轮基础排名和渠道 ID 保持确定顺序"
			}
			channelSmartScheduleSetAdjustmentReason(details, reason)
		} else if item.SkipReason != "" {
			reason := item.SkipReason + "，按当前主渠道、样本有效性和上一轮顺序生成唯一基础优先级"
			if normalPriorityOffset > 0 {
				reason += "；为保留 P1 保本兜底层，正常路由从 P2 开始编号"
			}
			channelSmartScheduleSetAdjustmentReason(
				details,
				reason,
			)
		} else {
			channelSmartScheduleSetAdjustmentReason(details, details.Decision.AdjustmentReason)
		}
	}
	plan.RawWinnerId = automaticLayer.RawWinnerId
	plan.ActualPrimaryId = actualPrimaryId
	sort.Slice(plan.Items, func(i int, j int) bool {
		return plan.Items[i].ChannelId < plan.Items[j].ChannelId
	})
	return plan
}

func channelSmartScheduleCurrentPrimaryId(items []channelSmartSchedulePlanItem) int {
	if len(items) == 0 {
		return 0
	}
	primary := items[0]
	matchingRoutingValues := 1
	for _, item := range items[1:] {
		if item.CurrentPriority > primary.CurrentPriority ||
			(item.CurrentPriority == primary.CurrentPriority && item.CurrentWeight > primary.CurrentWeight) {
			primary = item
			matchingRoutingValues = 1
			continue
		}
		if item.CurrentPriority == primary.CurrentPriority && item.CurrentWeight == primary.CurrentWeight {
			matchingRoutingValues++
		}
	}
	if matchingRoutingValues > 1 {
		return 0
	}
	return primary.ChannelId
}

func channelSmartScheduleEffectivePrimaryId(
	items []channelSmartSchedulePlanItem,
	currentPrimaryId int,
	switchThreshold float64,
	forceReset bool,
) int {
	ranked := channelSmartScheduleRankedItemIndexes(items, currentPrimaryId)
	if len(ranked) == 0 {
		return 0
	}
	rawWinner := items[ranked[0]]
	if forceReset || rawWinner.ChannelId == currentPrimaryId {
		return rawWinner.ChannelId
	}
	currentIndex := -1
	for index := range items {
		if items[index].ChannelId == currentPrimaryId {
			currentIndex = index
			break
		}
	}
	if currentIndex < 0 {
		return rawWinner.ChannelId
	}
	if math.IsNaN(switchThreshold) || math.IsInf(switchThreshold, 0) || switchThreshold < 0 {
		switchThreshold = 0
	}
	if rawWinner.Score-items[currentIndex].Score+channelMonitorRatioEpsilon >= switchThreshold {
		return rawWinner.ChannelId
	}
	return currentPrimaryId
}

func channelSmartScheduleConfirmedPrimaryId(
	items []channelSmartSchedulePlanItem,
	candidateByChannel map[int]channelSmartScheduleCandidate,
	currentPrimaryId int,
	switchThreshold float64,
	switchConfirmPercent float64,
) int {
	if len(items) == 0 || currentPrimaryId <= 0 {
		return currentPrimaryId
	}
	if math.IsNaN(switchThreshold) || math.IsInf(switchThreshold, 0) || switchThreshold < 0 {
		switchThreshold = 0
	}
	if math.IsNaN(switchConfirmPercent) || math.IsInf(switchConfirmPercent, 0) || switchConfirmPercent < 0 {
		switchConfirmPercent = 0
	}
	currentScore := 0.0
	currentScored := false
	for _, item := range items {
		if item.ChannelId == currentPrimaryId {
			currentScore = item.Score
			currentScored = true
			break
		}
	}
	for _, index := range channelSmartScheduleRankedItemIndexes(items, currentPrimaryId) {
		item := items[index]
		if item.ChannelId == currentPrimaryId {
			return currentPrimaryId
		}
		if currentScored && item.Score-currentScore+channelMonitorRatioEpsilon < switchThreshold {
			return currentPrimaryId
		}
		candidate, exists := candidateByChannel[item.ChannelId]
		if !exists || candidate.SampleDebt > 0 || !candidate.HealthEvidence ||
			candidate.HealthState != channelSmartScheduleHealthHealthy ||
			math.IsNaN(candidate.HealthHealthyRequestPercent) ||
			math.IsInf(candidate.HealthHealthyRequestPercent, 0) ||
			candidate.HealthHealthyRequestPercent+channelMonitorRatioEpsilon < switchConfirmPercent {
			continue
		}
		return item.ChannelId
	}
	return currentPrimaryId
}

func channelSmartScheduleRankedItemIndexes(items []channelSmartSchedulePlanItem, preferredChannelId int) []int {
	ranked := make([]int, len(items))
	for index := range items {
		ranked[index] = index
	}
	sort.Slice(ranked, func(i int, j int) bool {
		left := items[ranked[i]]
		right := items[ranked[j]]
		if math.Abs(left.Score-right.Score) > channelMonitorRatioEpsilon {
			return left.Score > right.Score
		}
		if left.ChannelId == preferredChannelId || right.ChannelId == preferredChannelId {
			return left.ChannelId == preferredChannelId
		}
		if left.PreviousBaseRank > 0 || right.PreviousBaseRank > 0 {
			if left.PreviousBaseRank <= 0 {
				return false
			}
			if right.PreviousBaseRank <= 0 {
				return true
			}
			if left.PreviousBaseRank != right.PreviousBaseRank {
				return left.PreviousBaseRank < right.PreviousBaseRank
			}
		}
		return left.ChannelId < right.ChannelId
	})
	return ranked
}

func channelSmartScheduleAssignPrimaryTrafficWeights(
	items []channelSmartSchedulePlanItem,
	primaryChannelId int,
	primaryTrafficPercent float64,
) {
	primaryIndex := -1
	otherIndexes := make([]int, 0, len(items)-1)
	for index := range items {
		if items[index].ChannelId == primaryChannelId {
			primaryIndex = index
			continue
		}
		otherIndexes = append(otherIndexes, index)
	}
	if primaryIndex < 0 {
		return
	}
	if math.IsNaN(primaryTrafficPercent) || math.IsInf(primaryTrafficPercent, 0) {
		primaryTrafficPercent = 0
	}
	primaryTrafficPercent = min(max(primaryTrafficPercent, 0), channelMonitorScorePercentageTotal)
	primaryWeight := uint(math.Round(
		channelMonitorSmartScheduleAllocationWeightTotal * primaryTrafficPercent / channelMonitorScorePercentageTotal,
	))
	items[primaryIndex].TargetWeight = primaryWeight
	channelSmartScheduleAssignProportionalWeights(
		items,
		otherIndexes,
		uint(channelMonitorSmartScheduleAllocationWeightTotal)-primaryWeight,
	)
}

func channelSmartScheduleAssignPriorityWeightTargets(items []channelSmartSchedulePlanItem, primaryChannelId int) {
	ranked := channelSmartScheduleRankedItemIndexes(items, primaryChannelId)
	if len(ranked) == 0 {
		return
	}
	ordered := make([]int, 0, len(ranked))
	for _, index := range ranked {
		if items[index].ChannelId == primaryChannelId {
			ordered = append(ordered, index)
			break
		}
	}
	for _, index := range ranked {
		if items[index].ChannelId != primaryChannelId {
			ordered = append(ordered, index)
		}
	}
	for rank, index := range ordered {
		items[index].TargetPriority = int64(len(ordered) - rank)
		items[index].TargetWeight = channelMonitorSmartScheduleAllocationWeightTotal
	}
}

func channelSmartSchedulePromoteConfirmedPrimary(
	items []channelSmartSchedulePlanItem,
	candidateByChannel map[int]channelSmartScheduleCandidate,
	primaryChannelId int,
) {
	primaryCandidate, exists := candidateByChannel[primaryChannelId]
	if !exists {
		return
	}
	primaryIsFallback := primaryCandidate.EconomicRole == channelSmartScheduleEconomicRoleBreakEvenFallback
	type routingSlot struct {
		BaseRank       int
		BasePriority   int64
		BaseWeight     uint
		TargetPriority int64
		TargetWeight   uint
	}
	layerItems := make([]channelSmartSchedulePlanItem, 0, len(items))
	slots := make([]routingSlot, 0, len(items))
	itemIndexByChannel := make(map[int]int, len(items))
	for index, item := range items {
		candidate, exists := candidateByChannel[item.ChannelId]
		if !exists ||
			(candidate.EconomicRole == channelSmartScheduleEconomicRoleBreakEvenFallback) != primaryIsFallback {
			continue
		}
		layerItems = append(layerItems, item)
		slots = append(slots, routingSlot{
			BaseRank: item.BaseRank, BasePriority: item.BasePriority, BaseWeight: item.BaseWeight,
			TargetPriority: item.TargetPriority, TargetWeight: item.TargetWeight,
		})
		itemIndexByChannel[item.ChannelId] = index
	}
	if len(layerItems) == 0 {
		return
	}
	if _, exists := itemIndexByChannel[primaryChannelId]; !exists {
		return
	}
	sort.Slice(slots, func(i int, j int) bool {
		if slots[i].TargetPriority != slots[j].TargetPriority {
			return slots[i].TargetPriority > slots[j].TargetPriority
		}
		if slots[i].TargetWeight != slots[j].TargetWeight {
			return slots[i].TargetWeight > slots[j].TargetWeight
		}
		return slots[i].BaseRank < slots[j].BaseRank
	})
	orderedChannels := make([]int, 0, len(layerItems))
	orderedChannels = append(orderedChannels, primaryChannelId)
	for _, index := range channelSmartScheduleRankedItemIndexes(layerItems, primaryChannelId) {
		channelId := layerItems[index].ChannelId
		if channelId != primaryChannelId {
			orderedChannels = append(orderedChannels, channelId)
		}
	}
	for index, channelId := range orderedChannels {
		itemIndex, exists := itemIndexByChannel[channelId]
		if !exists || index >= len(slots) {
			continue
		}
		slot := slots[index]
		items[itemIndex].BaseRank = slot.BaseRank
		items[itemIndex].BasePriority = slot.BasePriority
		items[itemIndex].BaseWeight = slot.BaseWeight
		items[itemIndex].TargetPriority = slot.TargetPriority
		items[itemIndex].TargetWeight = slot.TargetWeight
	}
}

func channelSmartScheduleAssignProportionalWeights(
	items []channelSmartSchedulePlanItem,
	indexes []int,
	totalWeight uint,
) {
	if len(indexes) == 0 {
		return
	}
	type remainder struct {
		Index     int
		Fraction  float64
		ChannelId int
	}
	effectiveScores := make([]float64, len(indexes))
	scoreTotal := 0.0
	for position, index := range indexes {
		score := items[index].Score
		if math.IsNaN(score) || math.IsInf(score, 0) || score < channelMonitorSmartScheduleAllocationScoreFloor {
			score = channelMonitorSmartScheduleAllocationScoreFloor
		}
		effectiveScores[position] = score
		scoreTotal += score
	}
	remainders := make([]remainder, 0, len(indexes))
	assignedWeight := uint(0)
	for position, index := range indexes {
		exactWeight := float64(totalWeight) * effectiveScores[position] / scoreTotal
		weight := uint(math.Floor(exactWeight))
		items[index].TargetWeight = weight
		assignedWeight += weight
		remainders = append(remainders, remainder{
			Index: index, Fraction: exactWeight - float64(weight), ChannelId: items[index].ChannelId,
		})
	}
	sort.Slice(remainders, func(i int, j int) bool {
		if math.Abs(remainders[i].Fraction-remainders[j].Fraction) > channelMonitorRatioEpsilon {
			return remainders[i].Fraction > remainders[j].Fraction
		}
		return remainders[i].ChannelId < remainders[j].ChannelId
	})
	remainingWeight := uint(0)
	if assignedWeight < totalWeight {
		remainingWeight = totalWeight - assignedWeight
	}
	for index := uint(0); index < remainingWeight; index++ {
		items[remainders[index%uint(len(remainders))].Index].TargetWeight++
	}
}

func channelSmartScheduleCandidateSkipReason(candidate channelSmartScheduleCandidate, strategy string, stabilityEnabled bool, minSamples int) string {
	return channelSmartScheduleCandidateSkipReasonWithScoring(
		candidate,
		strategy,
		stabilityEnabled,
		minSamples,
		defaultChannelSmartScheduleScoring(),
	)
}

func channelSmartScheduleCandidateSkipReasonWithScoring(candidate channelSmartScheduleCandidate, strategy string, stabilityEnabled bool, minSamples int, scoring channelSmartScheduleScoring) string {
	if stabilityEnabled && !candidate.StabilityAvailable {
		return "稳定性统计不可用，请开启消费日志和 ERROR_LOG_ENABLED"
	}
	usesBusinessScore := channelSmartScheduleUsesBusinessScore(stabilityEnabled, scoring)
	needsRatio := usesBusinessScore && (strategy == channelMonitorSmartScheduleStrategyRatio ||
		(strategy == channelMonitorSmartScheduleStrategySmart && scoring.Smart.CostRatioPercent > 0))
	if needsRatio {
		if candidate.Ratio == nil {
			return "未记录成本倍率"
		}
	}
	needsFirstToken := usesBusinessScore && (strategy == channelMonitorSmartScheduleStrategyFirstToken ||
		(strategy == channelMonitorSmartScheduleStrategySmart && scoring.Smart.FirstTokenPercent > 0))
	if needsFirstToken {
		if candidate.FirstTokenMs == nil || candidate.FirstTokenSampleCount < minSamples {
			return fmt.Sprintf("首字样本不足（%d/%d）", candidate.FirstTokenSampleCount, minSamples)
		}
	}
	needsTPS := usesBusinessScore && (strategy == channelMonitorSmartScheduleStrategyTPS ||
		(strategy == channelMonitorSmartScheduleStrategySmart && scoring.Smart.TPSPercent > 0))
	if needsTPS {
		if candidate.TPS == nil || candidate.TPSSampleCount < minSamples {
			return fmt.Sprintf("TPS 样本不足（%d/%d）", candidate.TPSSampleCount, minSamples)
		}
	}
	if stabilityEnabled {
		if candidate.Stability == nil || candidate.StabilitySampleCount < int64(minSamples) {
			return fmt.Sprintf("稳定性样本不足（%d/%d）", candidate.StabilitySampleCount, minSamples)
		}
	}
	return ""
}

func channelSmartScheduleCandidateNeedsExploration(candidate channelSmartScheduleCandidate, strategy string, stabilityEnabled bool, minSamples int) bool {
	return channelSmartScheduleCandidateNeedsExplorationWithScoring(
		candidate,
		strategy,
		stabilityEnabled,
		minSamples,
		defaultChannelSmartScheduleScoring(),
	)
}

func channelSmartScheduleCandidateNeedsExplorationWithScoring(candidate channelSmartScheduleCandidate, strategy string, stabilityEnabled bool, minSamples int, scoring channelSmartScheduleScoring) bool {
	if minSamples <= 0 {
		minSamples = channelMonitorSmartScheduleFallbackMinSamples
	}
	if stabilityEnabled && candidate.StabilityAvailable &&
		(candidate.Stability == nil || candidate.StabilitySampleCount < int64(minSamples)) {
		return true
	}
	usesBusinessScore := channelSmartScheduleUsesBusinessScore(stabilityEnabled, scoring)
	needsFirstToken := usesBusinessScore && (strategy == channelMonitorSmartScheduleStrategyFirstToken ||
		(strategy == channelMonitorSmartScheduleStrategySmart && scoring.Smart.FirstTokenPercent > 0))
	if needsFirstToken {
		if candidate.FirstTokenMs == nil || candidate.FirstTokenSampleCount < minSamples {
			return true
		}
	}
	needsTPS := usesBusinessScore && (strategy == channelMonitorSmartScheduleStrategyTPS ||
		(strategy == channelMonitorSmartScheduleStrategySmart && scoring.Smart.TPSPercent > 0))
	if needsTPS {
		if candidate.TPS == nil || candidate.TPSSampleCount < minSamples {
			return true
		}
	}
	return false
}

func channelSmartScheduleCandidateSampleDebt(
	candidate channelSmartScheduleCandidate,
	strategy string,
	stabilityEnabled bool,
	scoring channelSmartScheduleScoring,
	minSamples int,
) int {
	if minSamples <= 0 {
		minSamples = channelMonitorSmartScheduleFallbackMinSamples
	}
	debt := 0
	usesBusinessScore := channelSmartScheduleUsesBusinessScore(stabilityEnabled, scoring)
	needsFirstToken := usesBusinessScore && (strategy == channelMonitorSmartScheduleStrategyFirstToken ||
		(strategy == channelMonitorSmartScheduleStrategySmart && scoring.Smart.FirstTokenPercent > 0) ||
		(strategy == channelMonitorSmartScheduleStrategyRatio && scoring.Ratio.FirstTokenPercent > 0))
	if needsFirstToken {
		debt += max(minSamples-candidate.FirstTokenSampleCount, 0)
	}
	needsTPS := usesBusinessScore && (strategy == channelMonitorSmartScheduleStrategyTPS ||
		(strategy == channelMonitorSmartScheduleStrategySmart && scoring.Smart.TPSPercent > 0) ||
		(strategy == channelMonitorSmartScheduleStrategyRatio && scoring.Ratio.TPSPercent > 0))
	if needsTPS {
		debt += max(minSamples-candidate.TPSSampleCount, 0)
	}
	if stabilityEnabled {
		debt += max(minSamples-int(candidate.StabilitySampleCount), 0)
	}
	return debt
}

func channelSmartScheduleAdaptiveSamplingBudget(
	primary channelSmartScheduleCandidate,
	candidates []channelSmartScheduleCandidate,
	policy channelSmartSchedulePolicy,
) float64 {
	if !policy.AdaptiveSamplingEnabled || primary.ChannelId <= 0 {
		return 0
	}
	maxDebt := 0
	for _, candidate := range candidates {
		if candidate.ChannelId == primary.ChannelId || candidate.SampleDebt <= 0 {
			continue
		}
		maxDebt = max(maxDebt, candidate.SampleDebt)
	}
	if maxDebt <= 0 {
		return 0
	}
	demand := min(max(float64(maxDebt)/float64(max(policy.MinSamples, 1)), 0), 1)
	basePercent := policy.AdaptiveSamplingBasePercent
	if policy.SampleMode == channelMonitorSmartScheduleSampleTraffic {
		basePercent = min(basePercent, policy.ExplorationTrafficPercent)
	} else if primary.HealthState == channelSmartScheduleHealthHealthy ||
		primary.HealthState == channelSmartScheduleHealthUnknown || primary.HealthState == "" {
		return 0
	}
	if basePercent < 0 {
		basePercent = 0
	}
	maxPercent := max(policy.AdaptiveSamplingMaxPercent, basePercent)
	pressure := min(max(primary.HealthPressure, 0), 1)
	budget := demand * (basePercent + pressure*(maxPercent-basePercent))
	return min(max(budget, 0), maxPercent)
}

func channelSmartScheduleAdaptiveCandidateRank(candidate channelSmartScheduleCandidate) int {
	switch candidate.HealthState {
	case channelSmartScheduleHealthHealthy:
		return 0
	case channelSmartScheduleHealthUnknown, "":
		return 1
	default:
		if severity := channelSmartScheduleHealthSeverity(candidate.HealthState); severity > 0 {
			return severity + 1
		}
		return 5
	}
}

// channelSmartScheduleApplySwitchConfirmation selects the highest-scoring
// challenger that passes the configured adaptive health confirmation. Hard
// stability protection is handled before scoring and bypasses this check.
func channelSmartScheduleApplySwitchConfirmation(
	plan *channelSmartSchedulePlan,
	candidates []channelSmartScheduleCandidate,
	policy channelSmartSchedulePolicy,
	forceReset bool,
) {
	if plan == nil || len(candidates) == 0 || forceReset {
		return
	}
	candidateByChannel := make(map[int]channelSmartScheduleCandidate, len(candidates))
	for _, candidate := range candidates {
		candidateByChannel[candidate.ChannelId] = candidate
	}
	activeLayerIsFallback := false
	activeLayerKnown := false
	for _, channelId := range []int{plan.ActualPrimaryId, plan.RawWinnerId} {
		candidate, exists := candidateByChannel[channelId]
		if !exists {
			continue
		}
		activeLayerIsFallback = candidate.EconomicRole == channelSmartScheduleEconomicRoleBreakEvenFallback
		activeLayerKnown = true
		break
	}
	currentPrimaryId := 0
	manualPrimary := false
	activeLayerItems := make([]channelSmartSchedulePlanItem, 0, len(plan.Items))
	for _, item := range plan.Items {
		if item.ScoreDetails != nil {
			manualPrimary = manualPrimary || item.ScoreDetails.Decision.ManualPrimaryChannelId > 0
		}
		candidate, exists := candidateByChannel[item.ChannelId]
		if !exists || (activeLayerKnown &&
			(candidate.EconomicRole == channelSmartScheduleEconomicRoleBreakEvenFallback) != activeLayerIsFallback) {
			continue
		}
		activeLayerItems = append(activeLayerItems, item)
		if currentPrimaryId == 0 && item.ScoreDetails != nil {
			currentPrimaryId = item.ScoreDetails.Decision.CurrentPrimaryChannelId
		}
	}
	routingSnapshotMismatch := false
	if !manualPrimary && currentPrimaryId > 0 {
		routedPrimaryId := channelSmartScheduleCurrentPrimaryId(activeLayerItems)
		if routedPrimaryId > 0 && routedPrimaryId != currentPrimaryId {
			currentPrimaryId = routedPrimaryId
			routingSnapshotMismatch = true
			for index := range plan.Items {
				if plan.Items[index].ScoreDetails != nil {
					plan.Items[index].ScoreDetails.Decision.CurrentPrimaryChannelId = currentPrimaryId
				}
			}
		}
	}
	if manualPrimary || plan.RawWinnerId <= 0 || plan.RawWinnerId == currentPrimaryId || currentPrimaryId <= 0 ||
		plan.ActualPrimaryId == currentPrimaryId {
		if routingSnapshotMismatch {
			plan.ActualPrimaryId = currentPrimaryId
			channelSmartSchedulePromoteConfirmedPrimary(plan.Items, candidateByChannel, currentPrimaryId)
			const selectionReason = "当前应用路由与基础快照不一致，已按当前实际主渠道修正基础路由"
			for index := range plan.Items {
				item := &plan.Items[index]
				if item.ScoreDetails == nil {
					continue
				}
				item.ScoreDetails.Decision.SelectedPrimaryChannelId = currentPrimaryId
				item.ScoreDetails.Decision.ActualPrimaryChannelId = currentPrimaryId
				item.ScoreDetails.Decision.SelectedPrimary = item.ChannelId == currentPrimaryId
				item.ScoreDetails.Decision.BaseRank = item.BaseRank
				item.ScoreDetails.Decision.BasePriority = item.BasePriority
				item.ScoreDetails.Decision.BaseWeight = item.BaseWeight
				item.ScoreDetails.Decision.AppliedPriority = item.TargetPriority
				item.ScoreDetails.Decision.AppliedWeight = item.TargetWeight
				item.ScoreDetails.Decision.SelectionReason = selectionReason
				channelSmartScheduleSetAdjustmentReason(item.ScoreDetails, selectionReason)
			}
		}
		return
	}
	rawWinner, exists := candidateByChannel[plan.RawWinnerId]
	if !exists {
		return
	}
	rawWinnerIsFallback := rawWinner.EconomicRole == channelSmartScheduleEconomicRoleBreakEvenFallback
	scoredItems := make([]channelSmartSchedulePlanItem, 0, len(plan.Items))
	for _, item := range plan.Items {
		candidate, exists := candidateByChannel[item.ChannelId]
		if !item.Scored || !exists ||
			(candidate.EconomicRole == channelSmartScheduleEconomicRoleBreakEvenFallback) != rawWinnerIsFallback {
			continue
		}
		scoredItems = append(scoredItems, item)
	}
	confirmedPrimaryId := channelSmartScheduleConfirmedPrimaryId(
		scoredItems,
		candidateByChannel,
		currentPrimaryId,
		policy.Scoring.PrimarySwitchThresholdPercent/channelMonitorScorePercentageTotal,
		policy.AdaptiveSamplingSwitchConfirmRequestPercent,
	)
	if confirmedPrimaryId != currentPrimaryId {
		if confirmedPrimaryId == plan.RawWinnerId {
			return
		}
		plan.ActualPrimaryId = confirmedPrimaryId
		channelSmartSchedulePromoteConfirmedPrimary(plan.Items, candidateByChannel, confirmedPrimaryId)
		selectionReason := fmt.Sprintf(
			"评分第一渠道 ID %d 未通过备用健康确认，选择评分顺序中首个已确认健康的渠道 ID %d",
			plan.RawWinnerId,
			confirmedPrimaryId,
		)
		for index := range plan.Items {
			item := &plan.Items[index]
			if item.ScoreDetails == nil {
				continue
			}
			item.ScoreDetails.Decision.SelectedPrimaryChannelId = confirmedPrimaryId
			item.ScoreDetails.Decision.ActualPrimaryChannelId = confirmedPrimaryId
			item.ScoreDetails.Decision.SelectedPrimary = item.ChannelId == confirmedPrimaryId
			item.ScoreDetails.Decision.BaseRank = item.BaseRank
			item.ScoreDetails.Decision.BasePriority = item.BasePriority
			item.ScoreDetails.Decision.BaseWeight = item.BaseWeight
			item.ScoreDetails.Decision.AppliedPriority = item.TargetPriority
			item.ScoreDetails.Decision.AppliedWeight = item.TargetWeight
			item.ScoreDetails.Decision.SelectionReason = selectionReason
			channelSmartScheduleSetAdjustmentReason(item.ScoreDetails, selectionReason)
		}
		return
	}
	// An unverified or already deteriorating backup is only eligible for
	// sampling; it cannot become the primary on a relative score alone.
	plan.ActualPrimaryId = currentPrimaryId
	channelSmartSchedulePromoteConfirmedPrimary(plan.Items, candidateByChannel, currentPrimaryId)
	invalidHealthyPercent := math.IsNaN(rawWinner.HealthHealthyRequestPercent) ||
		math.IsInf(rawWinner.HealthHealthyRequestPercent, 0)
	for index := range plan.Items {
		item := &plan.Items[index]
		if item.ScoreDetails == nil {
			continue
		}
		item.ScoreDetails.Decision.SelectedPrimaryChannelId = currentPrimaryId
		item.ScoreDetails.Decision.ActualPrimaryChannelId = currentPrimaryId
		item.ScoreDetails.Decision.SelectedPrimary = item.ChannelId == currentPrimaryId
		item.ScoreDetails.Decision.BaseRank = item.BaseRank
		item.ScoreDetails.Decision.BasePriority = item.BasePriority
		item.ScoreDetails.Decision.BaseWeight = item.BaseWeight
		item.ScoreDetails.Decision.AppliedPriority = item.TargetPriority
		item.ScoreDetails.Decision.AppliedWeight = item.TargetWeight
		if rawWinner.SampleDebt > 0 || !rawWinner.HealthEvidence ||
			rawWinner.HealthState != channelSmartScheduleHealthHealthy || invalidHealthyPercent {
			item.ScoreDetails.Decision.SelectionReason =
				"备用渠道样本不足或健康状态未确认，仅允许自适应采样，继续保留当前主渠道"
		} else {
			item.ScoreDetails.Decision.SelectionReason = fmt.Sprintf(
				"备用渠道窗口内健康请求占比 %.1f%%，低于切换确认要求 %.1f%%，继续保留当前主渠道",
				rawWinner.HealthHealthyRequestPercent,
				policy.AdaptiveSamplingSwitchConfirmRequestPercent,
			)
		}
		channelSmartScheduleSetAdjustmentReason(item.ScoreDetails, item.ScoreDetails.Decision.SelectionReason)
	}
}

func channelSmartScheduleLowerIsBetterScore(value float64, minimum float64, maximum float64) float64 {
	if maximum-minimum <= channelMonitorRatioEpsilon {
		return 1
	}
	return (maximum - value) / (maximum - minimum)
}

func channelSmartScheduleHigherIsBetterScore(value float64, minimum float64, maximum float64) float64 {
	if maximum-minimum <= channelMonitorRatioEpsilon {
		return 1
	}
	return (value - minimum) / (maximum - minimum)
}
