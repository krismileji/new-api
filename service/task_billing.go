package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// Unsaved tasks are kept for a short-lived compatibility path used by legacy
// callers and tests. Persisted polling tasks use model.ApplyTaskBilling, but
// these in-process guards also prevent duplicate callbacks when an unsaved
// task is represented by several stale copies in the same process.
type ephemeralTaskBillingKey struct {
	taskID    string
	userID    int
	channelID int
}

type ephemeralTaskBillingState struct {
	refunded     bool
	settled      bool
	settledQuota int
}

type ephemeralTaskBillingEntry struct {
	mu       sync.Mutex
	state    ephemeralTaskBillingState
	lastSeen time.Time
	refs     int
}

const (
	ephemeralTaskBillingStateTTL = time.Hour
	ephemeralTaskBillingStateCap = 4096
	// Cleanup scans the bounded map, so do not walk every entry for every
	// callback. The first pass handles capacity pressure, while later stale
	// entries are reclaimed at a modest cadence.
	ephemeralTaskBillingCleanupInterval = time.Minute
)

var ephemeralTaskBilling = struct {
	sync.Mutex
	states      map[ephemeralTaskBillingKey]*ephemeralTaskBillingEntry
	lastCleanup time.Time
}{states: make(map[ephemeralTaskBillingKey]*ephemeralTaskBillingEntry)}

func lockEphemeralTaskBillingEntry(key ephemeralTaskBillingKey) (*ephemeralTaskBillingEntry, func()) {
	now := time.Now()
	ephemeralTaskBilling.Lock()
	if ephemeralTaskBilling.states == nil {
		ephemeralTaskBilling.states = make(map[ephemeralTaskBillingKey]*ephemeralTaskBillingEntry)
	}
	entry := ephemeralTaskBilling.states[key]
	if entry == nil {
		entry = &ephemeralTaskBillingEntry{}
		ephemeralTaskBilling.states[key] = entry
	}
	entry.refs++
	entry.lastSeen = now
	maybeCleanupEphemeralTaskBillingStatesLocked(now)
	ephemeralTaskBilling.Unlock()

	// Serialize callbacks for one unsaved task without blocking unrelated
	// tasks on database or Redis calls performed while the entry is held.
	entry.mu.Lock()
	return entry, func() {
		entry.mu.Unlock()
		ephemeralTaskBilling.Lock()
		entry.refs--
		now := time.Now()
		entry.lastSeen = now
		maybeCleanupEphemeralTaskBillingStatesLocked(now)
		ephemeralTaskBilling.Unlock()
	}
}

func maybeCleanupEphemeralTaskBillingStatesLocked(now time.Time) {
	if !ephemeralTaskBilling.lastCleanup.IsZero() &&
		now.Sub(ephemeralTaskBilling.lastCleanup) < ephemeralTaskBillingCleanupInterval {
		return
	}
	cleanupEphemeralTaskBillingStatesLocked(now)
	ephemeralTaskBilling.lastCleanup = now
}

func cleanupEphemeralTaskBillingStatesLocked(now time.Time) {
	cutoff := now.Add(-ephemeralTaskBillingStateTTL)
	for key, entry := range ephemeralTaskBilling.states {
		if entry.refs == 0 && entry.lastSeen.Before(cutoff) {
			delete(ephemeralTaskBilling.states, key)
		}
	}
	for len(ephemeralTaskBilling.states) > ephemeralTaskBillingStateCap {
		var oldestKey ephemeralTaskBillingKey
		var oldest time.Time
		found := false
		for key, entry := range ephemeralTaskBilling.states {
			if entry.refs > 0 {
				continue
			}
			if !found || entry.lastSeen.Before(oldest) {
				oldestKey = key
				oldest = entry.lastSeen
				found = true
			}
		}
		if !found {
			return
		}
		delete(ephemeralTaskBilling.states, oldestKey)
	}
}

// PersistTaskWithBilling keeps the initial funding adjustment and task insert
// atomic. The session retains ownership of its reservation until commit.
func PersistTaskWithBilling(c *gin.Context, info *relaycommon.RelayInfo, task *model.Task, omitColumns ...string) error {
	session, ok := info.Billing.(*BillingSession)
	if !ok {
		return task.InsertWithContext(c.Request.Context(), omitColumns...)
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.settled || session.refunded || session.settlementStartedLocked() {
		return fmt.Errorf("任务预扣会话已结束")
	}
	if _, err := prepareChannelMonitorIncomeResult(c, info, task.Quota, "request", nil); err != nil {
		return err
	}
	if info.IsPlayground {
		task.PrivateData.TokenId = 0
	}
	if err := model.InsertTaskWithBilling(c.Request.Context(), task, session.preConsumedQuota, omitColumns...); err != nil {
		if errors.Is(err, model.ErrTaskBillingCommitUncertain) {
			session.fundingSettled = true
			logger.LogError(c, "任务初始结算提交结果未知，保留预扣额度等待核对: "+err.Error())
		}
		return err
	}
	session.fundingSettled, session.settled = true, true
	if info.BillingSource == BillingSourceSubscription {
		info.SubscriptionPostDelta += int64(task.Quota - session.preConsumedQuota)
	}
	return nil
}

// LogTaskConsumption records logs and counters after the durable task charge.
func LogTaskConsumption(c *gin.Context, info *relaycommon.RelayInfo, task *model.Task) {
	tokenName := c.GetString("token_name")
	logContent := []*common.Message{common.NewMessage("Action {{action}}", map[string]any{"action": info.Action})}
	// 支持任务仅按次计费
	if common.StringsContains(constant.TaskPricePatches, info.OriginModelName) {
		logContent = append(logContent, common.NewMessage("Billed per request"))
	} else {
		var contents []string
		if otherRatios := info.PriceData.OtherRatios(); len(otherRatios) > 0 {
			for key, ra := range otherRatios {
				if 1.0 != ra {
					contents = append(contents, fmt.Sprintf("%s: %.2f", key, ra))
				}
			}
		}
		if snap := info.TieredBillingSnapshot; snap != nil {
			for key, value := range snap.UsageFacts {
				contents = append(contents, fmt.Sprintf("%s: %v", key, value))
			}
		}
		if len(contents) > 0 {
			logContent = append(logContent, common.NewMessage("Billing parameters: {{params}}", map[string]any{"params": strings.Join(contents, ", ")}))
		}
	}
	other := TaskConsumptionOther(c, info, task)
	model.RecordConsumeLog(c, info.UserId, model.RecordConsumeLogParams{
		ChannelId: info.ChannelId,
		ModelName: info.OriginModelName,
		TokenName: tokenName,
		Quota:     info.PriceData.Quota,
		Content:   logContent,
		TokenId:   info.TokenId,
		Group:     info.UsingGroup,
		Other:     other,
	})
	model.UpdateUserUsedQuotaAndRequestCount(info.UserId, info.PriceData.Quota)
	model.UpdateChannelUsedQuota(info.ChannelId, info.PriceData.Quota)
	costEventId := ""
	if task != nil && task.PrivateData.BillingContext != nil {
		PrepareTaskChannelCost(c, task)
		costEventId = task.PrivateData.BillingContext.ChannelCostEventId
		settledCost, resolved, err := RecordTaskChannelDailyCost(c, task, info.PriceData)
		if err != nil {
			logger.LogError(c, fmt.Sprintf("持久化任务渠道成本失败 task %s: %s", task.TaskID, err.Error()))
		} else if resolved {
			task.PrivateData.BillingContext.ChannelCostNanoCNY = settledCost
			task.PrivateData.BillingContext.ChannelCostResolved = true
		}
		if incomeErr := model.CompleteChannelMonitorTaskIncome(channelMonitorPublishContext(c), task.ID); incomeErr != nil {
			model.MarkChannelMonitorIncomeGapAt(channelMonitorPublishContext(c), task.ChannelId, task.SubmitTime)
			logger.LogWarn(c, "更新任务收入日期或成本状态失败: "+incomeErr.Error())
		}
	} else {
		RecordPerCallChannelDailyCost(c, info.ChannelId, info.OriginModelName, info.PriceData)
	}
	EmitChannelMonitorSuccessEvent(c, info, ChannelMonitorSuccessEventInput{CostEventId: costEventId})
}

// TaskConsumptionOther records the same provider, validated usage and pricing
// snapshot for a completed task and a channel-test quote. Quoting a test must
// not increment the user's or channel's usage counters.
func TaskConsumptionOther(c *gin.Context, info *relaycommon.RelayInfo, task *model.Task) *model.LogOther {
	other := model.NewLogOther()
	other.SetPublic("is_task", true)
	other.SetPublic("request_path", c.Request.URL.Path)
	if taskDeliveredInline(c, task) {
		other.SetPublic("task_sync", true)
	}
	other.SetPublic("model_price", info.PriceData.ModelPrice)
	if info.PriceData.ModelRatio > 0 {
		other.SetPublic("model_ratio", info.PriceData.ModelRatio)
	}
	other.SetPublic("group_ratio", info.PriceData.GroupRatioInfo.GroupRatio)
	if info.PriceData.GroupRatioInfo.HasSpecialRatio {
		other.SetPublic("user_group_ratio", info.PriceData.GroupRatioInfo.GroupSpecialRatio)
	}
	if info.IsModelMapped {
		other.SetPublic("is_model_mapped", true)
		other.SetPublic("upstream_model_name", info.UpstreamModelName)
	}
	if snap := info.TieredBillingSnapshot; snap != nil {
		other.SetPublic("billing_mode", "tiered_expr")
		other.SetPublic("expr_b64", base64.StdEncoding.EncodeToString([]byte(snap.ExprString)))
		other.SetPublic("matched_tier", snap.EstimatedTier)
		if len(snap.UsageFacts) > 0 {
			other.SetPublic("usage_facts", snap.UsageFacts)
		}
		setTaskImageCount(other, snap.UsageFacts["image_count"])
	} else {
		setTaskImageCount(other, info.PriceData.OtherRatios()["image_count"])
	}
	appendTaskLogInfo(task, other)
	attachQuotaSaturation(c, info, other)
	if len(info.RequestPluginSteps) > 0 {
		other.SetAdmin("request_plugins", info.RequestPluginSteps)
	}
	AppendRequestPluginRecord(info, other)
	if info.IsChannelTest {
		other.SetPublic("is_channel_test", true)
		other.SetPublic(model.ChannelMonitorChannelTestLogKey, true)
		AppendTaskPluginContextAuditInfo(c, other)
	}
	if info.TaskPriceSource != "" {
		other.SetAdmin("task_price_source", info.TaskPriceSource)
		other.SetAdmin("task_price_model", info.TaskPriceModel)
	}
	return other
}

// ---------------------------------------------------------------------------
// 异步任务计费辅助函数
// ---------------------------------------------------------------------------

// resolveTokenKey 通过 TokenId 运行时获取令牌 Key（用于 Redis 缓存操作）。
// 如果令牌已被删除或查询失败，返回空字符串。
func resolveTokenKey(ctx context.Context, tokenId int, taskID string) string {
	token, err := model.GetTokenById(tokenId)
	if err != nil {
		logger.LogWarn(ctx, common.LogText("failed to get token key (tokenId=%d, task=%s): %s", tokenId, taskID, err.Error()))
		return ""
	}
	return token.Key
}

// taskIsSubscription 判断任务是否通过订阅计费。
func taskIsSubscription(task *model.Task) bool {
	return task.PrivateData.BillingSource == BillingSourceSubscription && task.PrivateData.SubscriptionId > 0
}

// taskAdjustFunding 调整任务的资金来源（钱包或订阅），delta > 0 表示扣费，delta < 0 表示退还。
func taskAdjustFunding(task *model.Task, delta int) error {
	if taskIsSubscription(task) {
		_, err := model.SettleUserSubscriptionDelta(task.PrivateData.SubscriptionId, int64(delta))
		return err
	}
	if delta > 0 {
		return model.DecreaseUserQuota(task.UserId, delta, false)
	}
	return model.IncreaseUserQuota(task.UserId, -delta, false)
}

// taskAdjustTokenQuota 调整任务的令牌额度，delta > 0 表示扣费，delta < 0 表示退还。
// 需要通过 resolveTokenKey 运行时获取 key（不从 PrivateData 中读取）。
func taskAdjustTokenQuota(ctx context.Context, task *model.Task, delta int) {
	if task.PrivateData.TokenId <= 0 || delta == 0 {
		return
	}
	tokenKey := resolveTokenKey(ctx, task.PrivateData.TokenId, task.TaskID)
	if tokenKey == "" {
		return
	}
	var err error
	if delta > 0 {
		err = model.DecreaseTokenQuota(task.PrivateData.TokenId, tokenKey, delta)
	} else {
		err = model.IncreaseTokenQuota(task.PrivateData.TokenId, tokenKey, -delta)
	}
	if err != nil {
		logger.LogWarn(ctx, common.LogText("failed to adjust token quota (delta=%d, task=%s): %s", delta, task.TaskID, err.Error()))
	}
}

// taskBillingOther 从 task 的 BillingContext 构建日志 Other 字段。
func taskBillingOther(task *model.Task) *model.LogOther {
	other := model.NewLogOther()
	// 前端列表按 is_task 选择任务档位渲染分支,缺失会把差额/退款日志误判成普通 relay 动态计费
	other.SetPublic("is_task", true)
	if bc := task.PrivateData.BillingContext; bc != nil {
		other.SetPublic("model_price", bc.ModelPrice)
		if bc.ModelRatio > 0 {
			other.SetPublic("model_ratio", bc.ModelRatio)
		}
		other.SetPublic("group_ratio", bc.GroupRatio)
		if priceData := taskBillingContextPriceData(bc); priceData != nil {
			for k, v := range priceData.OtherRatios() {
				if !other.SetPublic(k, v) {
					common.SysError(common.LogText("task billing other ratio key rejected: %s", k))
				}
			}
		}
		if snap := bc.TieredSnapshot; snap != nil {
			other.SetPublic("billing_mode", "tiered_expr")
			other.SetPublic("expr_b64", base64.StdEncoding.EncodeToString([]byte(snap.ExprString)))
			other.SetPublic("matched_tier", snap.EstimatedTier)
			if len(snap.UsageFacts) > 0 {
				other.SetPublic("usage_facts", snap.UsageFacts)
			}
			setTaskImageCount(other, snap.UsageFacts["image_count"])
		} else if priceData := taskBillingContextPriceData(bc); priceData != nil {
			setTaskImageCount(other, priceData.OtherRatios()["image_count"])
		}
	}
	props := task.Properties
	if props.UpstreamModelName != "" && props.UpstreamModelName != props.OriginModelName {
		other.SetPublic("is_model_mapped", true)
		other.SetPublic("upstream_model_name", props.UpstreamModelName)
	}
	appendTaskLogInfo(task, other)
	return other
}

// setTaskImageCount publishes the billed image quantity of an image task as
// other.image_count, the same field the HTTP image relay writes, so the log
// detail shows one "billable image count" regardless of the serving path. The
// value is a host-validated count fact (at most dto.MaxImageN), never a quota.
func setTaskImageCount(other *model.LogOther, value any) {
	count, ok := value.(float64)
	if !ok || count < 0 || count > float64(dto.MaxImageN) {
		return
	}
	other.SetPublic("image_count", common.QuotaRound(count))
}

// taskDeliveredInline reports whether the submitting HTTP request itself
// returns the task deliverable: the upstream completed immediately, or the
// request came through the synchronous OpenAI Images protocol, where the host
// waits for an asynchronous upstream task before answering. The usage log
// presents such requests as synchronous instead of as asynchronous jobs.
func taskDeliveredInline(c *gin.Context, task *model.Task) bool {
	if task != nil && (task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure) {
		return true
	}
	pinnedValue, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint)
	if !exists {
		return false
	}
	pinned, ok := pinnedValue.(jsplugin.PinnedEndpoint)
	return ok && pinned.Protocol == jsplugin.ProtocolOpenAIImage
}

func appendTaskLogInfo(task *model.Task, other *model.LogOther) {
	if task == nil || other == nil {
		return
	}
	if task.TaskID != "" {
		other.SetPublic("task_id", task.TaskID)
	}
	if task.PrivateData.ResultDiscarded {
		// The result was delivered inline and the upstream snapshot was not
		// persisted, so no artifact can be retrieved for this task.
		other.SetPublic("result_discarded", true)
	}
	if task.PrivateData.Execution != nil {
		AppendTaskPluginAuditInfo(other, task.PrivateData.Execution.TaskPlugin)
	}
	if task.PrivateData.UpstreamTaskID == "" && task.PrivateData.NodeName == "" {
		return
	}
	if task.PrivateData.UpstreamTaskID != "" {
		other.SetRoot("upstream_task_id", task.PrivateData.UpstreamTaskID)
	}
	if task.PrivateData.NodeName != "" {
		other.SetRoot("node_name", task.PrivateData.NodeName)
	}
}

func taskBillingContextPriceData(bc *model.TaskBillingContext) *types.PriceData {
	if bc == nil || len(bc.OtherRatios) == 0 {
		return nil
	}
	priceData := &types.PriceData{}
	if !priceData.ReplaceOtherRatios(bc.OtherRatios) {
		return nil
	}
	return priceData
}

// taskModelName 从 BillingContext 或 Properties 中获取模型名称。
func taskModelName(task *model.Task) string {
	if bc := task.PrivateData.BillingContext; bc != nil && bc.OriginModelName != "" {
		return bc.OriginModelName
	}
	return task.Properties.OriginModelName
}

// RefundTaskQuota 统一的任务失败退款逻辑。
// 当异步任务失败时，退还资金与令牌额度，并回减用户和渠道用量。
// 返回资金来源是否已成功退还；失败时保留 quota，供显式重试或人工对账。
func RefundTaskQuota(ctx context.Context, task *model.Task, reason string) bool {
	if task == nil {
		return false
	}
	if task.ID > 0 {
		return refundPersistedTaskQuota(ctx, task, reason)
	}
	if strings.TrimSpace(task.TaskID) != "" {
		return refundUnsavedTaskQuota(ctx, task, reason)
	}
	return refundTaskQuotaLegacy(ctx, task, reason)
}

func refundUnsavedTaskQuota(ctx context.Context, task *model.Task, reason string) bool {
	key := ephemeralTaskBillingKey{taskID: task.TaskID, userID: task.UserId, channelID: task.ChannelId}
	entry, unlock := lockEphemeralTaskBillingEntry(key)
	defer unlock()
	state := entry.state
	if state.refunded {
		task.Quota = 0
		return true
	}
	if state.settled {
		// A failure callback arriving after an unsaved settlement must refund
		// only the latest settled amount, not the stale pre-consume quota.
		task.Quota = state.settledQuota
	}
	ok := refundTaskQuotaLegacy(ctx, task, reason)
	if ok {
		state.refunded = true
		entry.state = state
	}
	return ok
}

func refundTaskQuotaLegacy(ctx context.Context, task *model.Task, reason string) bool {
	quota := task.Quota
	if quota < 0 {
		logger.LogWarn(ctx, fmt.Sprintf("任务 quota 非法，拒绝退款 task %s: %d", task.TaskID, quota))
		return false
	}
	if quota == 0 {
		correctTaskChannelCostToValue(ctx, task, 0)
		return true
	}

	// 1. 退还资金来源（钱包或订阅）
	if err := taskAdjustFunding(task, -quota); err != nil {
		logger.LogWarn(ctx, common.LogText("failed to refund the funding source, task %s: %s", task.TaskID, err.Error()))
		return false
	}

	// 2. 退还令牌额度
	taskAdjustTokenQuota(ctx, task, -quota)

	// 3. 回减预扣时累计的用户和渠道用量，请求次数保持不变
	model.UpdateUserUsedQuota(task.UserId, -quota)
	model.UpdateChannelUsedQuota(task.ChannelId, -quota)

	// 4. 记录日志
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetPublic("reason", reason)
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   model.LogTypeRefund,
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     quota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
	})

	// 5. 资金退款完成后再清除持久化标记。
	// 回写失败必须显式告警，避免漏掉潜在的重复退款风险。
	task.Quota = 0
	if err := task.UpdateQuota(); err != nil {
		logger.LogError(ctx, common.LogText("refund succeeded but clearing the task quota failed, task %s: %s", task.TaskID, err.Error()))
	}
	correctTaskChannelCostToValue(ctx, task, 0)
	return true
}

// RecalculateTaskQuota 通用的异步差额结算。
// actualQuota 是任务完成后的实际应扣额度，与预扣额度 (task.Quota) 做差额结算。
// reason 写入日志内容（例如按 token 重算或 adaptor 调整）。
// clamps 可选：若计算 actualQuota 时发生额度饱和，将其记入日志 admin_info（仅管理员可见）。
func RecalculateTaskQuota(ctx context.Context, task *model.Task, actualQuota int, reason *common.Message, clamps ...*common.QuotaClamp) {
	_ = recalculateTaskQuota(ctx, task, actualQuota, reason, clamps...)
}

func recalculateTaskQuota(ctx context.Context, task *model.Task, actualQuota int, reason *common.Message, clamps ...*common.QuotaClamp) bool {
	if task == nil || actualQuota < 0 {
		return false
	}
	if task.ID > 0 {
		return recalculatePersistedTaskQuota(ctx, task, actualQuota, reason, clamps...)
	}
	if strings.TrimSpace(task.TaskID) != "" {
		return recalculateUnsavedTaskQuota(ctx, task, actualQuota, reason, clamps...)
	}
	return recalculateTaskQuotaLegacy(ctx, task, actualQuota, reason, clamps...)
}

func recalculateUnsavedTaskQuota(ctx context.Context, task *model.Task, actualQuota int, reason *common.Message, clamps ...*common.QuotaClamp) bool {
	if actualQuota < 0 {
		return false
	}
	key := ephemeralTaskBillingKey{taskID: task.TaskID, userID: task.UserId, channelID: task.ChannelId}
	entry, unlock := lockEphemeralTaskBillingEntry(key)
	defer unlock()
	state := entry.state
	if state.refunded {
		return true
	}
	if state.settled && state.settledQuota == actualQuota {
		task.Quota = actualQuota
		return true
	}
	if state.settled {
		// Independent stale copies must settle from the last durable value,
		// not from their original pre-consume quota.
		task.Quota = state.settledQuota
	}
	ok := recalculateTaskQuotaLegacy(ctx, task, actualQuota, reason, clamps...)
	if ok {
		state.settled = true
		state.settledQuota = actualQuota
		entry.state = state
	}
	return ok
}

func recalculateTaskQuotaLegacy(ctx context.Context, task *model.Task, actualQuota int, reason *common.Message, clamps ...*common.QuotaClamp) bool {
	if task == nil {
		return false
	}
	if actualQuota < 0 {
		return false
	}
	if actualQuota > common.MaxQuota {
		logger.LogWarn(ctx, fmt.Sprintf("任务 actual quota 超出范围，拒绝结算 task %s: %d", task.TaskID, actualQuota))
		return false
	}
	if task.Quota < 0 || task.Quota > common.MaxQuota {
		logger.LogWarn(ctx, fmt.Sprintf("任务 quota 超出范围，拒绝结算 task %s: %d", task.TaskID, task.Quota))
		return false
	}
	preConsumedQuota := task.Quota
	quotaDelta := actualQuota - preConsumedQuota

	if quotaDelta == 0 {
		logger.LogInfo(ctx, common.LogText("task %s pre-consumed quota matches the actual quota (%s, %s)",
			task.TaskID, logger.LogQuota(actualQuota), reason.Error()))
		correctTaskChannelCostForQuota(ctx, task, actualQuota)
		return true
	}

	logger.LogInfo(ctx, common.LogText("task %s settles the difference: delta=%s (actual %s, pre-consumed %s, %s)",
		task.TaskID,
		logger.LogQuota(quotaDelta),
		logger.LogQuota(actualQuota),
		logger.LogQuota(preConsumedQuota),
		reason.Error(),
	))

	// 调整资金来源
	if err := taskAdjustFunding(task, quotaDelta); err != nil {
		logger.LogError(ctx, common.LogText("failed to adjust funding for the difference, task %s: %s", task.TaskID, err.Error()))
		return false
	}

	// 调整令牌额度
	taskAdjustTokenQuota(ctx, task, quotaDelta)

	task.Quota = actualQuota
	if err := task.UpdateQuota(); err != nil {
		logger.LogError(ctx, common.LogText("failed to write back the settled task quota, task %s: %s", task.TaskID, err.Error()))
	}

	// 提交阶段已经累计过一次请求；结算阶段只调整最终用量。
	model.UpdateUserUsedQuota(task.UserId, quotaDelta)
	model.UpdateChannelUsedQuota(task.ChannelId, quotaDelta)

	var logType int
	var logQuota int
	if quotaDelta > 0 {
		logType = model.LogTypeConsume
		logQuota = quotaDelta
	} else {
		logType = model.LogTypeRefund
		logQuota = -quotaDelta
	}
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetPublic("pre_consumed_quota", preConsumedQuota)
	other.SetPublic("actual_quota", actualQuota)
	for _, clamp := range clamps {
		attachQuotaSaturationToOther(other, clamp)
	}
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   logType,
		Content:   []*common.Message{reason},
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     logQuota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
		NodeName:  task.PrivateData.NodeName,
	})
	correctTaskChannelCostForQuota(ctx, task, actualQuota)
	return true
}

// refundPersistedTaskQuota applies the complete refund under a task-row lock.
// The task quota itself is the durable idempotency marker, so duplicate
// polling callbacks become no-ops while an unfinished cost-event correction
// can still be retried transactionally.
func refundPersistedTaskQuota(ctx context.Context, task *model.Task, reason string) bool {
	result, err := model.ApplyTaskBilling(ctx, task, model.TaskBillingOperationRefund, 0)
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("任务退款事务失败 task %s: %s", task.TaskID, err.Error()))
		return false
	}
	task.Quota = result.ActualQuota
	task.PrivateData.SubscriptionUncoveredQuota = result.SubscriptionUncoveredQuota
	if result.CostChanged {
		if task.PrivateData.BillingContext != nil {
			task.PrivateData.BillingContext.ChannelCostNanoCNY = result.CostNanoCNY
			task.PrivateData.BillingContext.ChannelCostResolved = true
		}
		publishTaskChannelCostCorrection(task, result.CostNanoCNY)
	}
	if !result.Applied {
		return true
	}
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetPublic("reason", reason)
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   model.LogTypeRefund,
		Content:   nil,
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     result.PreviousQuota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
	})
	return true
}

func recalculatePersistedTaskQuota(ctx context.Context, task *model.Task, actualQuota int, reason *common.Message, clamps ...*common.QuotaClamp) bool {
	if actualQuota < 0 {
		return false
	}
	result, err := model.ApplyTaskBilling(ctx, task, model.TaskBillingOperationSettle, actualQuota)
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("任务差额结算事务失败 task %s: %s", task.TaskID, err.Error()))
		return false
	}
	task.Quota = result.ActualQuota
	task.PrivateData.SubscriptionUncoveredQuota = result.SubscriptionUncoveredQuota
	if result.CostChanged {
		if task.PrivateData.BillingContext != nil {
			task.PrivateData.BillingContext.ChannelCostNanoCNY = result.CostNanoCNY
			task.PrivateData.BillingContext.ChannelCostResolved = true
		}
		publishTaskChannelCostCorrection(task, result.CostNanoCNY)
	}
	if !result.Applied {
		if result.QuotaDelta == 0 {
			logger.LogInfo(ctx, fmt.Sprintf("任务 %s 预扣费准确（%s，%s）", task.TaskID, logger.LogQuota(actualQuota), reason))
		}
		return true
	}
	logger.LogInfo(ctx, fmt.Sprintf("任务 %s 差额结算：delta=%s（实际：%s，预扣：%s，%s）",
		task.TaskID,
		logger.LogQuota(result.QuotaDelta),
		logger.LogQuota(actualQuota),
		logger.LogQuota(result.PreviousQuota),
		reason,
	))
	logType := model.LogTypeRefund
	logQuota := -result.QuotaDelta
	if result.QuotaDelta > 0 {
		logType = model.LogTypeConsume
		logQuota = result.QuotaDelta
	}
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetPublic("pre_consumed_quota", result.PreviousQuota)
	other.SetPublic("actual_quota", actualQuota)
	for _, clamp := range clamps {
		attachQuotaSaturationToOther(other, clamp)
	}
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   logType,
		Content:   []*common.Message{reason},
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     logQuota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
		NodeName:  task.PrivateData.NodeName,
	})
	return true
}

func correctTaskChannelCostToValue(ctx context.Context, task *model.Task, costNanoCNY int64) {
	if task == nil || task.PrivateData.BillingContext == nil || costNanoCNY < 0 {
		return
	}
	costEventId := strings.TrimSpace(task.PrivateData.BillingContext.ChannelCostEventId)
	if costEventId == "" {
		return
	}
	storedCost, err := model.SetChannelTaskCostEventCost(ctx, costEventId, costNanoCNY, common.GetTimestamp())
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("持久化任务渠道成本更正失败 task %s: %s", task.TaskID, err.Error()))
		return
	}
	publishTaskChannelCostCorrection(task, storedCost)
}

func correctTaskChannelCostForQuota(ctx context.Context, task *model.Task, actualQuota int) {
	if task == nil || task.PrivateData.BillingContext == nil || actualQuota < 0 {
		return
	}
	costEventId := strings.TrimSpace(task.PrivateData.BillingContext.ChannelCostEventId)
	if costEventId == "" {
		return
	}
	storedCost, err := model.SetChannelTaskCostEventQuota(ctx, costEventId, int64(actualQuota), common.GetTimestamp())
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("持久化任务渠道成本重算失败 task %s: %s", task.TaskID, err.Error()))
		return
	}
	publishTaskChannelCostCorrection(task, storedCost)
}

func publishTaskChannelCostCorrection(task *model.Task, costNanoCNY int64) {
	if task == nil || task.ChannelId <= 0 || task.PrivateData.BillingContext == nil {
		return
	}
	costEventId := strings.TrimSpace(task.PrivateData.BillingContext.ChannelCostEventId)
	if costEventId == "" || costNanoCNY < 0 {
		return
	}
	event := model.NewChannelMonitorEvent(
		task.ChannelId,
		model.ChannelMonitorEventSourceBusiness,
		model.ChannelMonitorEventOutcomeSuccess,
		task.SubmitTime,
	)
	event.GroupName = task.Group
	event.ModelName = taskModelName(task)
	event.RequestId = task.TaskID
	event.APIKeyId = task.PrivateData.TokenId
	event.UserId = task.UserId
	if event.UserId > 0 {
		event.UserAttribution = model.ChannelMonitorEventUserAttributionRequest
	}
	event.IsFinalAttempt = true
	event.RequestDispatched = false
	event.SchedulingEligible = false
	event.CostStatus = model.ChannelMonitorEventCostSettled
	event.SettledCostNanoCNY = costNanoCNY
	if other, err := common.Marshal(map[string]string{"cost_event_id": costEventId}); err == nil {
		event.OtherJson = string(other)
	}
	status, err := EnqueueChannelMonitorEvent(event)
	ObserveChannelMonitorEventPublishStatus(context.Background(), status, err)
}

// RecalculateTaskQuotaByTokens 根据实际 token 消耗重新计费（异步差额结算）。
// 当任务成功且返回了 totalTokens 时，根据模型倍率和分组倍率重新计算实际扣费额度，
// 与预扣费的差额进行补扣或退还。支持钱包和订阅计费来源。
func RecalculateTaskQuotaByTokens(ctx context.Context, task *model.Task, totalTokens int) bool {
	if task == nil {
		return false
	}
	if totalTokens <= 0 {
		return false
	}

	modelName := taskModelName(task)

	// 获取模型价格和倍率
	modelRatio, hasRatioSetting, _ := ratio_setting.GetModelRatio(modelName)
	// 只有配置了倍率(非固定价格)时才按 token 重新计费
	if !hasRatioSetting || modelRatio <= 0 {
		return false
	}

	// 获取用户和组的倍率信息
	group := task.Group
	if group == "" {
		user, err := model.GetUserById(task.UserId, false)
		if err == nil {
			group = user.Group
		}
	}
	if group == "" {
		return false
	}

	groupRatio := ratio_setting.GetGroupRatio(group)
	userGroupRatio, hasUserGroupRatio := ratio_setting.GetGroupGroupRatio(group, group)

	var finalGroupRatio float64
	if hasUserGroupRatio {
		finalGroupRatio = userGroupRatio
	} else {
		finalGroupRatio = groupRatio
	}

	// 计算 OtherRatios 乘积（视频折扣、时长等）
	otherMultiplier := 1.0
	if priceData := taskBillingContextPriceData(task.PrivateData.BillingContext); priceData != nil {
		otherMultiplier = priceData.OtherRatioMultiplier()
	}

	// 计算实际应扣费额度: totalTokens * modelRatio * groupRatio * otherMultiplier（饱和转换，防止溢出成负数）
	actualQuota, clamp := common.QuotaFromFloatChecked(float64(totalTokens) * modelRatio * finalGroupRatio * otherMultiplier)

	reason := common.NewMessage("Recalculated from tokens: tokens {{tokens}}, model ratio {{model_ratio}}, group ratio {{group_ratio}}, other multiplier {{other_multiplier}}", map[string]any{
		"tokens":           totalTokens,
		"model_ratio":      fmt.Sprintf("%.2f", modelRatio),
		"group_ratio":      fmt.Sprintf("%.2f", finalGroupRatio),
		"other_multiplier": fmt.Sprintf("%.4f", otherMultiplier),
	})
	return recalculateTaskQuota(ctx, task, actualQuota, reason, clamp)
}

// EvaluateTaskCompletionUsage evaluates actual facts against the frozen task
// expression. It neither mutates the snapshot nor moves funds: synchronous
// submission and polling have different persistence and settlement barriers.
func EvaluateTaskCompletionUsage(snap *billingexpr.BillingSnapshot, facts map[string]any) (billingexpr.TieredResult, map[string]any, error) {
	if snap == nil {
		return billingexpr.TieredResult{}, nil, fmt.Errorf("task billing snapshot is missing")
	}
	usage := make(map[string]any, len(snap.UsageFacts)+len(facts))
	maps.Copy(usage, snap.UsageFacts)
	maps.Copy(usage, facts)
	result, err := billingexpr.ComputeTieredQuotaWithRequest(snap, billingexpr.TokenParams{}, billingexpr.RequestInput{Usage: usage})
	if err == nil && (result.ActualQuotaBeforeGroup < 0 || math.IsNaN(result.ActualQuotaBeforeGroup)) {
		err = fmt.Errorf("task completion expression produced an invalid cost")
	}
	return result, usage, err
}
