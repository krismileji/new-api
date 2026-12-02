package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
)

const (
	channelGroupMonitorDefaultScanIntervalMillis = 1000
	channelGroupMonitorMinScanIntervalMillis     = 200
	channelGroupMonitorMaxScanIntervalMillis     = 30000
	channelGroupMonitorLeaseRenewEvery           = 2 * time.Minute
)

type channelGroupMonitorTestContextKey struct{}

type channelGroupMonitorAttemptLogContextKey struct{}
type channelGroupMonitorAttemptResultContextKey struct{}

type channelGroupMonitorAttemptLogInfo struct {
	RunId               string
	Attempt             int
	AttemptedChannelIds []int
}

var (
	channelGroupMonitorWorkerOnce sync.Once
	channelGroupMonitorWake       = make(chan struct{}, 1)
)

func withChannelGroupMonitorTestContext(ctx context.Context, groupName string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, channelGroupMonitorTestContextKey{}, strings.TrimSpace(groupName))
}

func isChannelGroupMonitorTest(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	groupName, _ := ctx.Value(channelGroupMonitorTestContextKey{}).(string)
	return groupName != ""
}

func withChannelGroupMonitorAttemptLogInfo(
	ctx context.Context,
	info channelGroupMonitorAttemptLogInfo,
) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	info.AttemptedChannelIds = append([]int(nil), info.AttemptedChannelIds...)
	return context.WithValue(ctx, channelGroupMonitorAttemptLogContextKey{}, info)
}

func channelGroupMonitorAttemptLogInfoFromContext(
	ctx context.Context,
) (channelGroupMonitorAttemptLogInfo, bool) {
	if ctx == nil {
		return channelGroupMonitorAttemptLogInfo{}, false
	}
	info, ok := ctx.Value(channelGroupMonitorAttemptLogContextKey{}).(channelGroupMonitorAttemptLogInfo)
	if !ok {
		return channelGroupMonitorAttemptLogInfo{}, false
	}
	info.AttemptedChannelIds = append([]int(nil), info.AttemptedChannelIds...)
	return info, true
}

func appendChannelGroupMonitorAttemptLogInfo(
	other map[string]interface{},
	info channelGroupMonitorAttemptLogInfo,
	result string,
) {
	if other == nil {
		return
	}
	other[model.ChannelMonitorGroupProbeLogKey] = true
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	if adminInfo == nil {
		adminInfo = make(map[string]interface{})
		other["admin_info"] = adminInfo
	}
	if info.RunId != "" {
		other["channel_monitor_probe_run_id"] = info.RunId
	}
	if info.Attempt > 0 {
		other["channel_monitor_probe_attempt"] = info.Attempt
	}
	if len(info.AttemptedChannelIds) > 0 {
		other["channel_monitor_probe_attempted_channels"] = info.AttemptedChannelIds
	}
	if result != "" {
		other["channel_monitor_probe_result"] = result
	}
}

func withChannelGroupMonitorAttemptResult(ctx context.Context, result string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, channelGroupMonitorAttemptResultContextKey{}, result)
}

func channelGroupMonitorAttemptResultFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	result, _ := ctx.Value(channelGroupMonitorAttemptResultContextKey{}).(string)
	return result
}

func applyChannelGroupMonitorAttemptLogContext(c *gin.Context) {
	if c == nil || c.Request == nil {
		return
	}
	info, ok := channelGroupMonitorAttemptLogInfoFromContext(c.Request.Context())
	if !ok || len(info.AttemptedChannelIds) == 0 {
		return
	}
	useChannel := make([]string, 0, len(info.AttemptedChannelIds))
	for _, channelID := range info.AttemptedChannelIds {
		useChannel = append(useChannel, fmt.Sprintf("%d", channelID))
	}
	c.Set("use_channel", useChannel)
}

func appendChannelGroupMonitorAttemptLogInfoFromContext(c *gin.Context, other map[string]interface{}, result string) {
	if c == nil || c.Request == nil {
		return
	}
	info, ok := channelGroupMonitorAttemptLogInfoFromContext(c.Request.Context())
	if ok {
		appendChannelGroupMonitorAttemptLogInfo(other, info, result)
	}
}

func applyChannelGroupMonitorTestContext(source context.Context, target *gin.Context) {
	if source == nil || target == nil {
		return
	}
	groupName, _ := source.Value(channelGroupMonitorTestContextKey{}).(string)
	if groupName == "" {
		return
	}
	common.SetContextKey(target, constant.ContextKeyUsingGroup, groupName)
}

func channelGroupMonitorScanIntervalDuration() time.Duration {
	intervalMillis := common.GetEnvOrDefault(
		"CHANNEL_GROUP_MONITOR_SCAN_INTERVAL_MS",
		channelGroupMonitorDefaultScanIntervalMillis,
	)
	if intervalMillis < channelGroupMonitorMinScanIntervalMillis || intervalMillis > channelGroupMonitorMaxScanIntervalMillis {
		intervalMillis = channelGroupMonitorDefaultScanIntervalMillis
	}
	return time.Duration(intervalMillis) * time.Millisecond
}

func wakeChannelGroupMonitorWorker() {
	select {
	case channelGroupMonitorWake <- struct{}{}:
	default:
	}
}

func startChannelGroupMonitorWorker() {
	channelGroupMonitorWorkerOnce.Do(func() {
		gopool.Go(func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				if common.RedisEnabled {
					if err := refreshChannelGroupMonitorSnapshot(context.Background()); err != nil {
						common.SysError("生成分组监控快照失败: " + err.Error())
					}
				}
				<-ticker.C
			}
		})
		if !common.IsMasterNode {
			return
		}
		gopool.Go(func() {
			ticker := time.NewTicker(channelGroupMonitorScanIntervalDuration())
			defer ticker.Stop()
			for {
				if err := runChannelGroupMonitorScanOnce(context.Background()); err != nil {
					common.SysError("扫描分组监控任务失败: " + err.Error())
				}
				select {
				case <-ticker.C:
				case <-channelGroupMonitorWake:
				}
			}
		})
	})
}

func runChannelGroupMonitorScanOnce(ctx context.Context) error {
	now := common.GetTimestamp()
	if _, err := model.TimeoutOverdueChannelGroupMonitor(now, 0); err != nil {
		return err
	}
	claim, err := model.ClaimDueChannelGroupMonitor(now)
	if err != nil || claim == nil {
		return err
	}
	gopool.Go(func() {
		if err := runChannelGroupMonitorClaim(ctx, *claim); err != nil {
			common.SysError(fmt.Sprintf("执行分组监控失败: run_id=%s err=%s", claim.RunId, err.Error()))
		}
	})
	return nil
}

func runChannelGroupMonitorClaim(parent context.Context, claim model.ChannelGroupMonitorClaim) error {
	if parent == nil {
		parent = context.Background()
	}
	ctx := parent
	var cancel context.CancelFunc
	if claim.DeadlineAt > 0 {
		ctx, cancel = context.WithDeadline(parent, time.Unix(claim.DeadlineAt, 0))
	} else {
		ctx, cancel = context.WithCancel(parent)
	}
	done := make(chan struct{})
	gopool.Go(func() {
		ticker := time.NewTicker(channelGroupMonitorLeaseRenewEvery)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				renewed, err := model.RenewChannelGroupMonitorLease(claim, common.GetTimestamp())
				if err != nil {
					common.SysError(fmt.Sprintf("续租分组监控失败: run_id=%s err=%s", claim.RunId, err.Error()))
					cancel()
					return
				}
				if !renewed {
					cancel()
					return
				}
			}
		}
	})
	defer func() {
		close(done)
		cancel()
		if err := model.CompleteChannelGroupMonitorClaim(claim, common.GetTimestamp()); err != nil {
			common.SysError(fmt.Sprintf("完成分组监控租约失败: run_id=%s err=%s", claim.RunId, err.Error()))
		}
	}()

	testUserId, testUserErr := resolveChannelTestUserID(nil)
	validCandidates, err := getChannelGroupMonitorCandidateModels(ctx, false)
	if err != nil {
		return err
	}
	var groups sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex
	for _, group := range claim.Groups {
		group := group
		groups.Add(1)
		go func() {
			defer groups.Done()
			if err := ctx.Err(); err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
				return
			}
			current, err := model.IsChannelGroupMonitorLeaseCurrent(claim, common.GetTimestamp())
			if err == nil && !current {
				err = errors.New("分组监控配置已变化，本轮任务已取消")
			}
			if err == nil {
				err = runChannelGroupMonitorGroup(ctx, claim, group, validCandidates, testUserId, testUserErr)
			}
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
			}
		}()
	}
	groups.Wait()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		if _, err := model.TimeoutOverdueChannelGroupMonitor(common.GetTimestamp(), 0); err != nil {
			errMu.Lock()
			if firstErr == nil {
				firstErr = err
			}
			errMu.Unlock()
		}
	}
	return firstErr
}

func runChannelGroupMonitorGroup(
	ctx context.Context,
	claim model.ChannelGroupMonitorClaim,
	group model.ChannelGroupMonitorGroup,
	validCandidates map[string][]string,
	testUserId int,
	testUserErr error,
) error {
	now := common.GetTimestamp()
	ctx = service.WithChannelProbeTrigger(ctx, claim.Trigger)
	execution := model.ChannelGroupMonitorExecution{
		RunId: claim.RunId, GroupName: group.GroupName, ConfigRevision: claim.Config.Revision,
		Trigger: claim.Trigger, ProbeModel: group.ProbeModel, StartedAt: now, FinishedAt: now, CreatedAt: now,
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		applyChannelGroupMonitorTimeout(&execution, claim)
		_, saveErr := model.SaveChannelGroupMonitorExecution(&execution)
		return saveErr
	}
	if !groupMonitorModelIsCandidate(validCandidates, group.GroupName, group.ProbeModel) {
		execution.Result = model.ChannelGroupMonitorResultSkipped
		execution.ErrorCode = "probe_model_invalid"
		execution.ErrorMessage = "探测模型已失效，本轮未发送请求"
		_, saveErr := model.SaveChannelGroupMonitorExecution(&execution)
		return saveErr
	}
	probeRoutingContext := newChannelGroupMonitorRoutingContext(ctx, testUserId, group.GroupName)
	probeRequestID := common.NewRequestId()
	probeStartedAt := time.Now()
	probeRoutingContext.Set(common.RequestIdKey, probeRequestID)
	common.SetContextKey(probeRoutingContext, constant.ContextKeyRequestStartTime, probeStartedAt)
	probeRoutingContext.Set(channelTestContextKey, true)
	selection := &service.RetryParam{
		Ctx: probeRoutingContext, TokenGroup: group.GroupName, ModelName: group.ProbeModel,
		RequestPath:      "/v1/responses",
		SelectionOptions: service.ChannelSelectionOptionsForRequest(probeRoutingContext, 0),
	}
	routing := newRelayRetryRouting()
	probeCtx := withChannelGroupMonitorTestContext(ctx, group.GroupName)
	probeCtx = context.WithValue(probeCtx, common.RequestIdKey, probeRequestID)
	probeCtx = context.WithValue(probeCtx, constant.ContextKeyRequestStartTime, probeStartedAt)
	var finalOutcome *channelStatusProbeOutcome
	var checkedGroupPolicy, routeBlocked bool
	var attemptedChannelIds []int
	for {
		channel, _, selectionErr := routing.selectChannelCurrentRound(selection)
		if selectionErr != nil {
			execution.Result = model.ChannelGroupMonitorResultLocalFailure
			execution.ErrorCode = "route_selection_failed"
			execution.ErrorMessage = truncateChannelGroupMonitorText(common.MaskSensitiveInfo(selectionErr.Error()), 512)
			execution.FinishedAt = common.GetTimestamp()
			break
		}
		if channel == nil {
			if finalOutcome == nil || routeBlocked {
				execution.Result = model.ChannelGroupMonitorResultUnavailable
				execution.ErrorCode = "no_available_route"
				execution.ErrorMessage = "当前没有可分配的探测路由"
				execution.FinishedAt = common.GetTimestamp()
			}
			break
		}

		// Resolve business availability before skipping active probes. A group
		// with no route is unavailable even when its members use passive data.
		if !checkedGroupPolicy {
			checkedGroupPolicy = true
			if claim.Trigger == model.ChannelGroupMonitorTriggerScheduled {
				passive, policyErr := channelGroupUsesOnlyPassiveMonitoring(ctx, group.GroupName, group.ProbeModel)
				if passive || policyErr != nil {
					execution.Result = model.ChannelGroupMonitorResultSkipped
					execution.ErrorCode = "auto_probe_disabled"
					execution.ErrorMessage = "全部渠道已禁止自动探测，按配置周期使用 Redis 业务数据"
					if policyErr != nil {
						execution.ErrorCode = "probe_policy_unavailable"
						execution.ErrorMessage = "无法读取渠道探测策略，本轮跳过"
					}
					break
				}
			}
			if testUserErr != nil {
				execution.Result = model.ChannelGroupMonitorResultLocalFailure
				execution.ErrorCode = "test_user_unavailable"
				execution.ErrorMessage = truncateChannelGroupMonitorText(common.MaskSensitiveInfo(testUserErr.Error()), 512)
				break
			}
		}

		attemptedChannelIds = append(attemptedChannelIds, channel.Id)
		attemptCtx := withChannelGroupMonitorAttemptLogInfo(probeCtx, channelGroupMonitorAttemptLogInfo{
			RunId:               claim.RunId,
			Attempt:             len(attemptedChannelIds),
			AttemptedChannelIds: attemptedChannelIds,
		})
		endpointType := selectChannelGroupMonitorEndpointType(channel)
		outcome := executeChannelStatusProbeModelWithEndpoint(
			attemptCtx, channel, testUserId, group.ProbeModel, endpointType,
		)
		probeError := channelGroupMonitorOutcomeError(outcome)
		if !outcome.ProbeResult.requestDispatched {
			policySkipped := channelProbePolicyOutcomeSkipped(outcome)
			channelBusy := outcome.Result == model.ChannelStatusProbeResultSkipped && outcome.ErrorCode == "channel_busy"
			noAvailableKey := probeError != nil && types.IsChannelError(probeError) &&
				probeError.GetErrorCode() == types.ErrorCodeChannelNoAvailableKey && !types.IsSkipRetryError(probeError)
			if policySkipped {
				attemptedChannelIds = attemptedChannelIds[:len(attemptedChannelIds)-1]
				if finalOutcome == nil || outcome.ErrorCode == "probe_policy_unavailable" {
					finalOutcome = &outcome
				}
			}
			if policySkipped || channelBusy || noAvailableKey {
				routeBlocked = routeBlocked || channelBusy || noAvailableKey
				routing.exclude(channel.Id)
				continue
			}
		}
		execution.ChannelId = channel.Id
		finalOutcome = &outcome
		if probeError != nil {
			logContext := outcome.ProbeResult.context
			if logContext == nil {
				logContext = probeRoutingContext
			}
			if logContext.Request != nil {
				logContext.Request = logContext.Request.WithContext(
					withChannelGroupMonitorAttemptResult(logContext.Request.Context(), outcome.Result),
				)
			}
			processChannelErrorWithTiming(
				logContext, *newRelayChannelError(logContext, channel), probeError,
				false, false, outcome.ProbeResult.attemptDuration, false,
			)
		}
		break
	}
	applyChannelGroupMonitorFinalOutcome(&execution, finalOutcome)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		applyChannelGroupMonitorTimeout(&execution, claim)
	}
	_, saveErr := model.SaveChannelGroupMonitorExecution(&execution)
	return saveErr
}

func applyChannelGroupMonitorTimeout(execution *model.ChannelGroupMonitorExecution, claim model.ChannelGroupMonitorClaim) {
	if execution == nil {
		return
	}
	execution.Result = model.ChannelGroupMonitorResultTimeout
	execution.ErrorCode = model.ChannelGroupMonitorErrorTimeout
	execution.ErrorMessage = model.ChannelGroupMonitorTimeoutMessage
	if claim.DeadlineAt > 0 {
		execution.FinishedAt = claim.DeadlineAt
	}
}

func newChannelGroupMonitorRoutingContext(parent context.Context, testUserId int, groupName string) *gin.Context {
	if parent == nil {
		parent = context.Background()
	}
	routingContext, _ := gin.CreateTestContext(httptest.NewRecorder())
	routingContext.Request = httptest.NewRequestWithContext(parent, http.MethodPost, "/v1/responses", nil)
	routingContext.Set("id", testUserId)
	if userGroup, err := model.GetUserGroup(testUserId, false); err == nil {
		common.SetContextKey(routingContext, constant.ContextKeyUserGroup, userGroup)
	}
	common.SetContextKey(routingContext, constant.ContextKeyUsingGroup, groupName)
	return routingContext
}

func channelGroupMonitorOutcomeError(outcome channelStatusProbeOutcome) *types.NewAPIError {
	if outcome.ProbeResult.newAPIError != nil {
		return outcome.ProbeResult.newAPIError
	}
	if outcome.ProbeResult.localErr == nil {
		return nil
	}
	return types.NewError(outcome.ProbeResult.localErr, types.ErrorCodeGetChannelFailed)
}

func applyChannelGroupMonitorFinalOutcome(execution *model.ChannelGroupMonitorExecution, outcome *channelStatusProbeOutcome) {
	if execution == nil || outcome == nil || execution.Result != "" {
		return
	}
	groupMonitorExecutionFromOutcome(execution, *outcome, execution.ChannelId)
}

func groupMonitorExecutionFromOutcome(execution *model.ChannelGroupMonitorExecution, outcome channelStatusProbeOutcome, channelID int) {
	if execution == nil {
		return
	}
	if channelID > 0 {
		execution.ChannelId = channelID
	}
	if outcome.ProbeResult.context != nil && outcome.ProbeResult.context.GetInt("channel_id") > 0 {
		execution.ChannelId = outcome.ProbeResult.context.GetInt("channel_id")
	}
	execution.StartedAt = outcome.StartedAt
	execution.FinishedAt = outcome.FinishedAt
	execution.SettledCostNanoCNY = outcome.SettledCostNanoCNY
	execution.ErrorCode = truncateChannelGroupMonitorText(outcome.ErrorCode, 128)
	execution.ErrorMessage = truncateChannelGroupMonitorText(outcome.ErrorMessage, 512)
	if outcome.TestExecuted {
		execution.RequestDispatched = outcome.ProbeResult.requestDispatched
		execution.ResponseTimeMs = outcome.DurationMs
		execution.FirstTokenMs = outcome.ProbeResult.firstResponseMilliseconds
		execution.TPS = outcome.ProbeResult.tokensPerSecond
		if outcome.ProbeResult.context != nil {
			execution.ChannelId = outcome.ProbeResult.context.GetInt("channel_id")
			execution.RequestId = strings.TrimSpace(outcome.ProbeResult.context.GetString(common.RequestIdKey))
		}
	}
	switch outcome.Result {
	case model.ChannelStatusProbeResultSuccess:
		execution.Result = model.ChannelGroupMonitorResultSuccess
	case model.ChannelStatusProbeResultRateLimited:
		execution.Result = model.ChannelGroupMonitorResultRateLimited
	case model.ChannelStatusProbeResultSkipped, model.ChannelStatusProbeResultCanceled:
		execution.Result = model.ChannelGroupMonitorResultSkipped
	case model.ChannelStatusProbeResultUpstreamFailure:
		execution.Result = model.ChannelGroupMonitorResultUpstreamFailure
	default:
		execution.Result = model.ChannelGroupMonitorResultLocalFailure
	}
}

func truncateChannelGroupMonitorText(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit])
}

// selectChannelGroupMonitorEndpointType returns the appropriate endpoint type
// for group monitoring based on the channel type. Claude/Anthropic channels
// use the Anthropic Messages API endpoint, while other channels use the
// OpenAI Responses endpoint.
func selectChannelGroupMonitorEndpointType(channel *model.Channel) string {
	if channel == nil {
		return string(constant.EndpointTypeOpenAIResponse)
	}
	switch channel.Type {
	case constant.ChannelTypeAnthropic:
		return string(constant.EndpointTypeAnthropic)
	default:
		return string(constant.EndpointTypeOpenAIResponse)
	}
}
