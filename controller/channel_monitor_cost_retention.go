package controller

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
)

const (
	channelMonitorCostRetentionTaskType = "channel_monitor_cost_retention"
)

var channelMonitorCleanupContinuationScheduler = func(delay time.Duration, callback func()) {
	time.AfterFunc(delay, callback)
}

type channelMonitorCostRetentionTaskHandler struct{}

type channelMonitorCostRetentionTaskResult struct {
	RetentionDays                       int   `json:"retention_days"`
	Cutoff                              int64 `json:"cutoff"`
	MinuteCutoff                        int64 `json:"minute_cutoff"`
	RouteMetricRetentionDays            int   `json:"route_metric_retention_days"`
	RouteMetricCutoff                   int64 `json:"route_metric_cutoff"`
	DurationBucketRetentionDays         int   `json:"duration_bucket_retention_days"`
	DailyMetricRetentionDays            int   `json:"daily_metric_retention_days"`
	DurationBucketCutoff                int64 `json:"duration_bucket_cutoff"`
	DailyMetricCutoff                   int64 `json:"daily_metric_cutoff"`
	APIKeyMetricRetentionDays           int   `json:"api_key_metric_retention_days"`
	APIKeyMetricCutoff                  int64 `json:"api_key_metric_cutoff"`
	ProtectedWindowMinutes              int   `json:"protected_window_minutes"`
	ExecutionDetailRetentionDays        int   `json:"execution_detail_retention_days"`
	ExecutionDetailCutoff               int64 `json:"execution_detail_cutoff"`
	TaskRetentionDays                   int   `json:"task_retention_days"`
	TaskCutoff                          int64 `json:"task_cutoff"`
	RatioMonitorTaskRetentionDays       int   `json:"ratio_monitor_task_retention_days"`
	RatioMonitorTaskCutoff              int64 `json:"ratio_monitor_task_cutoff"`
	SmartScheduleTaskRetentionDays      int   `json:"smart_schedule_task_retention_days"`
	SmartScheduleTaskCutoff             int64 `json:"smart_schedule_task_cutoff"`
	SmartScheduleProbeTaskRetentionDays int   `json:"smart_schedule_probe_task_retention_days"`
	SmartScheduleProbeTaskCutoff        int64 `json:"smart_schedule_probe_task_cutoff"`
	CleanupTaskRetentionDays            int   `json:"cleanup_task_retention_days"`
	CleanupTaskCutoff                   int64 `json:"cleanup_task_cutoff"`
	ChannelTestTaskRetentionDays        int   `json:"channel_test_task_retention_days"`
	ChannelTestTaskCutoff               int64 `json:"channel_test_task_cutoff"`
	ModelUpdateTaskRetentionDays        int   `json:"model_update_task_retention_days"`
	ModelUpdateTaskCutoff               int64 `json:"model_update_task_cutoff"`
	RatioHistoryRetentionDays           int   `json:"ratio_history_retention_days"`
	RatioHistoryCutoff                  int64 `json:"ratio_history_cutoff"`
	StatusProbeHistoryRetentionDays     int   `json:"status_probe_history_retention_days"`
	StatusProbeHistoryCutoff            int64 `json:"status_probe_history_cutoff"`
	GroupMonitorRetentionDays           int   `json:"group_monitor_retention_days"`
	GroupMonitorRetentionCutoff         int64 `json:"group_monitor_retention_cutoff"`
	StatusProbeExecutionsDeleted        int64 `json:"status_probe_executions_deleted"`
	GroupMonitorExecutionsDeleted       int64 `json:"group_monitor_executions_deleted"`
	BudgetExhausted                     bool  `json:"budget_exhausted"`
	EventOutboxRetentionDays            int   `json:"event_outbox_retention_days"`
	QuotaDataRetentionDays              int   `json:"quota_data_retention_days"`
	AuditLogRetentionDays               int   `json:"audit_log_retention_days"`
	model.ChannelMonitorSupplementalRetentionResult
	model.ChannelMonitorDailyRetentionResult
	model.ChannelMonitorCostRetentionResult
	model.ChannelMonitorHistoryRetentionResult
}

type channelMonitorCleanupSettings struct {
	Enabled             bool
	BatchSize           int
	BudgetSeconds       int
	ContinuationSeconds int
	IntervalMinutes     int
}

func init() {
	service.RegisterSystemTaskHandler(channelMonitorCostRetentionTaskHandler{})
}

func (channelMonitorCostRetentionTaskHandler) Type() string {
	return channelMonitorCostRetentionTaskType
}

func (channelMonitorCostRetentionTaskHandler) Enabled() bool {
	settings, err := loadChannelMonitorCleanupSettings(context.Background())
	if err != nil {
		common.SysError("读取渠道监控清理配置失败: " + err.Error())
		return false
	}
	return settings.Enabled
}

func (channelMonitorCostRetentionTaskHandler) Interval() time.Duration {
	settings, err := loadChannelMonitorCleanupSettings(context.Background())
	if err != nil {
		common.SysError("读取渠道监控清理周期失败: " + err.Error())
		return time.Duration(defaultChannelMonitorCleanupIntervalMinutes) * time.Minute
	}
	return time.Duration(settings.IntervalMinutes) * time.Minute
}

func (channelMonitorCostRetentionTaskHandler) NewPayload() any { return nil }

func scheduleChannelMonitorCleanupContinuation() {
	settings, err := loadChannelMonitorCleanupSettings(context.Background())
	if err != nil {
		common.SysError("读取渠道监控清理续跑配置失败: " + err.Error())
		return
	}
	if !settings.Enabled {
		return
	}
	channelMonitorCleanupContinuationScheduler(
		time.Duration(settings.ContinuationSeconds)*time.Second,
		func() {
			latest, err := loadChannelMonitorCleanupSettings(context.Background())
			if err != nil {
				common.SysError("续排渠道监控清理任务前读取配置失败: " + err.Error())
				return
			}
			if !latest.Enabled {
				return
			}
			if _, _, err := service.EnqueueSystemTask(channelMonitorCostRetentionTaskType, nil); err != nil {
				common.SysError("续排渠道监控清理任务失败: " + err.Error())
			}
		},
	)
}

func loadChannelMonitorCleanupSettings(ctx context.Context) (channelMonitorCleanupSettings, error) {
	settings := channelMonitorCleanupSettings{
		Enabled:             defaultChannelMonitorCleanupEnabled,
		BatchSize:           defaultChannelMonitorCleanupBatchSize,
		BudgetSeconds:       defaultChannelMonitorCleanupBudgetSeconds,
		ContinuationSeconds: defaultChannelMonitorCleanupContinuationSeconds,
		IntervalMinutes:     defaultChannelMonitorCleanupIntervalMinutes,
	}
	var options []model.Option
	keys := []string{
		channelMonitorCleanupEnabledOption,
		channelMonitorCleanupBatchSizeOption,
		channelMonitorCleanupBudgetSecondsOption,
		channelMonitorCleanupContinuationSecondsOption,
		channelMonitorCleanupIntervalMinutesOption,
	}
	if err := model.DB.WithContext(ctx).
		Select(model.QuotedMainKeyColumn(), "value").
		Where(model.QuotedMainKeyColumn()+" IN ?", keys).
		Find(&options).Error; err != nil {
		return channelMonitorCleanupSettings{}, fmt.Errorf("读取渠道监控清理配置失败: %w", err)
	}
	for _, option := range options {
		switch option.Key {
		case channelMonitorCleanupEnabledOption:
			enabled, err := strconv.ParseBool(option.Value)
			if err != nil {
				return channelMonitorCleanupSettings{}, fmt.Errorf("渠道监控清理配置 %s 无效", option.Key)
			}
			settings.Enabled = enabled
		case channelMonitorCleanupBatchSizeOption:
			batchSize, err := strconv.Atoi(option.Value)
			if err != nil || batchSize < minChannelMonitorCleanupBatchSize || batchSize > maxChannelMonitorCleanupBatchSize {
				return channelMonitorCleanupSettings{}, fmt.Errorf("渠道监控清理配置 %s 无效", option.Key)
			}
			settings.BatchSize = batchSize
		case channelMonitorCleanupBudgetSecondsOption:
			budgetSeconds, err := strconv.Atoi(option.Value)
			if err != nil || budgetSeconds < minChannelMonitorCleanupBudgetSeconds || budgetSeconds > maxChannelMonitorCleanupBudgetSeconds {
				return channelMonitorCleanupSettings{}, fmt.Errorf("渠道监控清理配置 %s 无效", option.Key)
			}
			settings.BudgetSeconds = budgetSeconds
		case channelMonitorCleanupContinuationSecondsOption:
			continuationSeconds, err := strconv.Atoi(option.Value)
			if err != nil || continuationSeconds < minChannelMonitorCleanupContinuationSeconds ||
				continuationSeconds > maxChannelMonitorCleanupContinuationSeconds {
				return channelMonitorCleanupSettings{}, fmt.Errorf("渠道监控清理配置 %s 无效", option.Key)
			}
			settings.ContinuationSeconds = continuationSeconds
		case channelMonitorCleanupIntervalMinutesOption:
			intervalMinutes, err := strconv.Atoi(option.Value)
			if err != nil || intervalMinutes < minChannelMonitorCleanupIntervalMinutes ||
				intervalMinutes > maxChannelMonitorCleanupIntervalMinutes {
				return channelMonitorCleanupSettings{}, fmt.Errorf("渠道监控清理配置 %s 无效", option.Key)
			}
			settings.IntervalMinutes = intervalMinutes
		}
	}
	return settings, nil
}

func channelMonitorCostRetentionCutoff(now int64, days int) int64 {
	todayStart := model.ChannelDailyCostDayStart(now)
	return todayStart - int64(days-1)*channelMonitorCostDaySeconds
}

func channelMonitorHistoryRetentionCutoff(now int64, days int) int64 {
	return now - int64(days)*channelMonitorCostDaySeconds
}

func loadChannelMonitorRetentionSettings(ctx context.Context) (channelMonitorSettings, error) {
	settings := channelMonitorSettings{
		CostRetentionDays:                     defaultChannelMonitorCostRetentionDays,
		RouteMetricRetentionDays:              defaultChannelMonitorRouteMetricRetentionDays,
		DurationBucketRetentionDays:           defaultChannelMonitorDurationBucketRetentionDays,
		EventOutboxRetentionDays:              model.MonitorEventRetention.DefaultDays,
		QuotaDataRetentionDays:                model.QuotaDataRetention.DefaultDays,
		AuditLogRetentionDays:                 model.AuditLogRetention.DefaultDays,
		DailyMetricRetentionDays:              defaultChannelMonitorDailyMetricRetentionDays,
		APIKeyMetricRetentionDays:             defaultChannelMonitorAPIKeyMetricRetentionDays,
		ExecutionDetailRetentionDays:          defaultChannelMonitorExecutionDetailRetentionDays,
		TaskRetentionDays:                     defaultChannelMonitorTaskRetentionDays,
		RatioMonitorTaskRetentionDays:         defaultChannelMonitorRatioMonitorTaskRetentionDays,
		SmartScheduleTaskRetentionDays:        defaultChannelMonitorSmartScheduleTaskRetentionDays,
		SmartScheduleProbeTaskRetentionDays:   defaultChannelMonitorSmartScheduleProbeTaskRetentionDays,
		CleanupTaskRetentionDays:              defaultChannelMonitorCleanupTaskRetentionDays,
		ChannelTestTaskRetentionDays:          defaultChannelMonitorChannelTestTaskRetentionDays,
		ModelUpdateTaskRetentionDays:          defaultChannelMonitorModelUpdateTaskRetentionDays,
		RatioHistoryRetentionDays:             defaultChannelMonitorRatioHistoryRetentionDays,
		StatusProbeHistoryRetentionDays:       defaultChannelMonitorStatusProbeHistoryRetentionDays,
		GroupMonitorRetentionDays:             defaultChannelMonitorGroupMonitorRetentionDays,
		SmartSchedulePerformanceWindowMinutes: defaultChannelMonitorSmartSchedulePerformanceWindowMinutes,
	}
	var options []model.Option
	retentionOptionKeys := []string{
		channelMonitorCostRetentionDaysOption,
		channelMonitorRouteMetricRetentionDaysOption,
		channelMonitorDurationBucketRetentionDaysOption,
		model.MonitorEventRetention.Key,
		model.QuotaDataRetention.Key,
		model.AuditLogRetention.Key,
		channelMonitorDailyMetricRetentionDaysOption,
		channelMonitorAPIKeyMetricRetentionDaysOption,
		channelMonitorExecutionDetailRetentionDaysOption,
		channelMonitorTaskRetentionDaysOption,
		channelMonitorRatioMonitorTaskRetentionDaysOption,
		channelMonitorSmartScheduleTaskRetentionDaysOption,
		channelMonitorSmartScheduleProbeTaskRetentionDaysOption,
		channelMonitorCleanupTaskRetentionDaysOption,
		channelMonitorChannelTestTaskRetentionDaysOption,
		channelMonitorModelUpdateTaskRetentionDaysOption,
		channelMonitorRatioHistoryRetentionDaysOption,
		channelMonitorStatusProbeHistoryRetentionDaysOption,
		channelMonitorGroupMonitorRetentionDaysOption,
		channelMonitorSmartSchedulePerformanceWindowOption,
		channelMonitorSmartScheduleGroupPoliciesOption,
	}
	if err := model.DB.WithContext(ctx).
		Select(model.QuotedMainKeyColumn(), "value").
		Where(model.QuotedMainKeyColumn()+" IN ?", retentionOptionKeys).
		Find(&options).Error; err != nil {
		return channelMonitorSettings{}, fmt.Errorf("读取渠道监控保留配置失败: %w", err)
	}
	for _, option := range options {
		switch option.Key {
		case channelMonitorCostRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.CostRetentionDays = days
		case channelMonitorRouteMetricRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.RouteMetricRetentionDays = days
		case channelMonitorDurationBucketRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.DurationBucketRetentionDays = days
		case model.MonitorEventRetention.Key:
			days, err := model.MonitorEventRetention.Parse(option.Value)
			if err != nil {
				return channelMonitorSettings{}, err
			}
			settings.EventOutboxRetentionDays = days
		case model.QuotaDataRetention.Key:
			days, err := model.QuotaDataRetention.Parse(option.Value)
			if err != nil {
				return channelMonitorSettings{}, err
			}
			settings.QuotaDataRetentionDays = days
		case model.AuditLogRetention.Key:
			days, err := model.AuditLogRetention.Parse(option.Value)
			if err != nil {
				return channelMonitorSettings{}, err
			}
			settings.AuditLogRetentionDays = days
		case channelMonitorDailyMetricRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < model.ChannelMonitorDailyMetricMinRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.DailyMetricRetentionDays = days
		case channelMonitorAPIKeyMetricRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.APIKeyMetricRetentionDays = days
		case channelMonitorExecutionDetailRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.ExecutionDetailRetentionDays = days
		case channelMonitorTaskRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.TaskRetentionDays = days
		case channelMonitorRatioMonitorTaskRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.RatioMonitorTaskRetentionDays = days
		case channelMonitorSmartScheduleTaskRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.SmartScheduleTaskRetentionDays = days
		case channelMonitorSmartScheduleProbeTaskRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.SmartScheduleProbeTaskRetentionDays = days
		case channelMonitorCleanupTaskRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.CleanupTaskRetentionDays = days
		case channelMonitorChannelTestTaskRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.ChannelTestTaskRetentionDays = days
		case channelMonitorModelUpdateTaskRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.ModelUpdateTaskRetentionDays = days
		case channelMonitorRatioHistoryRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.RatioHistoryRetentionDays = days
		case channelMonitorStatusProbeHistoryRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays ||
				days > maxChannelMonitorStatusProbeHistoryRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.StatusProbeHistoryRetentionDays = days
		case channelMonitorGroupMonitorRetentionDaysOption:
			days, err := strconv.Atoi(option.Value)
			if err != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
				return channelMonitorSettings{}, fmt.Errorf("渠道监控保留配置 %s 无效", option.Key)
			}
			settings.GroupMonitorRetentionDays = days
		case channelMonitorSmartSchedulePerformanceWindowOption:
			minutes, err := strconv.Atoi(option.Value)
			if err == nil && isChannelMonitorSmartScheduleWindowSupported(minutes) {
				settings.SmartSchedulePerformanceWindowMinutes = minutes
			}
		case channelMonitorSmartScheduleGroupPoliciesOption:
			policies, err := parseChannelSmartScheduleGroupPoliciesWithError(option.Value)
			if err != nil {
				return channelMonitorSettings{}, fmt.Errorf("读取分组调度策略失败: %w", err)
			}
			settings.SmartScheduleGroupPolicies = policies
		}
	}
	if settings.TaskRetentionDays < settings.ExecutionDetailRetentionDays {
		return channelMonitorSettings{}, errors.New("监控任务保留天数不能小于调度执行明细保留天数")
	}
	return settings, nil
}

func channelMonitorMinuteRetentionCutoff(
	now int64,
	configuredCutoff int64,
	performanceWindowMinutes int,
	stabilityWindowMinutes int,
) (int64, int) {
	protectedWindowMinutes := max(performanceWindowMinutes, stabilityWindowMinutes)
	requiredStart := now - int64(protectedWindowMinutes*60)
	requiredStart -= requiredStart % 60
	return min(configuredCutoff, requiredStart), protectedWindowMinutes
}

func (channelMonitorCostRetentionTaskHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	cleanupSettings, err := loadChannelMonitorCleanupSettings(ctx)
	if err != nil {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, channelMonitorCostRetentionTaskResult{}, err)
		return
	}
	if !cleanupSettings.Enabled {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusSucceeded, channelMonitorCostRetentionTaskResult{}, nil)
		return
	}
	settings, err := loadChannelMonitorRetentionSettings(ctx)
	if err != nil {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, channelMonitorCostRetentionTaskResult{}, err)
		return
	}
	batchSize := cleanupSettings.BatchSize
	cleanupBudget := model.NewChannelMonitorCleanupBudget(time.Duration(cleanupSettings.BudgetSeconds) * time.Second)
	now := common.GetTimestamp()
	costCutoff := channelMonitorCostRetentionCutoff(now, settings.CostRetentionDays)
	routeMetricConfiguredCutoff := channelMonitorHistoryRetentionCutoff(now, settings.RouteMetricRetentionDays)
	routeMetricCutoff, protectedWindowMinutes := channelMonitorMinuteRetentionCutoff(
		now,
		routeMetricConfiguredCutoff,
		settings.SmartSchedulePerformanceWindowMinutes,
		settings.SmartScheduleGroupPolicies.maxStabilityWindowMinutes(),
	)
	durationBucketConfiguredCutoff := channelMonitorHistoryRetentionCutoff(now, settings.DurationBucketRetentionDays)
	dailyMetricCutoff := channelMonitorCostRetentionCutoff(now, settings.DailyMetricRetentionDays)
	durationBucketCutoff, _ := channelMonitorMinuteRetentionCutoff(
		now,
		durationBucketConfiguredCutoff,
		settings.SmartSchedulePerformanceWindowMinutes,
		settings.SmartScheduleGroupPolicies.maxStabilityWindowMinutes(),
	)
	apiKeyMetricCutoff := channelMonitorHistoryRetentionCutoff(now, settings.APIKeyMetricRetentionDays)
	historyCutoffs := model.ChannelMonitorHistoryRetentionCutoffs{
		ExecutionDetail: channelMonitorHistoryRetentionCutoff(now, settings.ExecutionDetailRetentionDays),
		Task:            channelMonitorHistoryRetentionCutoff(now, settings.TaskRetentionDays),
		RatioHistory:    channelMonitorHistoryRetentionCutoff(now, settings.RatioHistoryRetentionDays),
	}
	ratioMonitorTaskCutoff := channelMonitorHistoryRetentionCutoff(now, settings.RatioMonitorTaskRetentionDays)
	smartScheduleTaskCutoff := channelMonitorHistoryRetentionCutoff(now, settings.SmartScheduleTaskRetentionDays)
	smartScheduleProbeTaskCutoff := channelMonitorHistoryRetentionCutoff(now, settings.SmartScheduleProbeTaskRetentionDays)
	cleanupTaskCutoff := channelMonitorHistoryRetentionCutoff(now, settings.CleanupTaskRetentionDays)
	channelTestTaskCutoff := channelMonitorHistoryRetentionCutoff(now, settings.ChannelTestTaskRetentionDays)
	modelUpdateTaskCutoff := channelMonitorHistoryRetentionCutoff(now, settings.ModelUpdateTaskRetentionDays)
	statusProbeHistoryCutoff := channelMonitorHistoryRetentionCutoff(now, settings.StatusProbeHistoryRetentionDays)
	groupMonitorRetentionCutoff := channelMonitorHistoryRetentionCutoff(now, settings.GroupMonitorRetentionDays)
	result := channelMonitorCostRetentionTaskResult{
		RetentionDays:                       settings.CostRetentionDays,
		Cutoff:                              costCutoff,
		MinuteCutoff:                        routeMetricCutoff,
		RouteMetricRetentionDays:            settings.RouteMetricRetentionDays,
		RouteMetricCutoff:                   routeMetricCutoff,
		DurationBucketRetentionDays:         settings.DurationBucketRetentionDays,
		EventOutboxRetentionDays:            settings.EventOutboxRetentionDays,
		QuotaDataRetentionDays:              settings.QuotaDataRetentionDays,
		AuditLogRetentionDays:               settings.AuditLogRetentionDays,
		DailyMetricRetentionDays:            settings.DailyMetricRetentionDays,
		DurationBucketCutoff:                durationBucketCutoff,
		DailyMetricCutoff:                   dailyMetricCutoff,
		APIKeyMetricRetentionDays:           settings.APIKeyMetricRetentionDays,
		APIKeyMetricCutoff:                  apiKeyMetricCutoff,
		ProtectedWindowMinutes:              protectedWindowMinutes,
		ExecutionDetailRetentionDays:        settings.ExecutionDetailRetentionDays,
		ExecutionDetailCutoff:               historyCutoffs.ExecutionDetail,
		TaskRetentionDays:                   settings.TaskRetentionDays,
		TaskCutoff:                          historyCutoffs.Task,
		RatioMonitorTaskRetentionDays:       settings.RatioMonitorTaskRetentionDays,
		RatioMonitorTaskCutoff:              ratioMonitorTaskCutoff,
		SmartScheduleTaskRetentionDays:      settings.SmartScheduleTaskRetentionDays,
		SmartScheduleTaskCutoff:             smartScheduleTaskCutoff,
		SmartScheduleProbeTaskRetentionDays: settings.SmartScheduleProbeTaskRetentionDays,
		SmartScheduleProbeTaskCutoff:        smartScheduleProbeTaskCutoff,
		CleanupTaskRetentionDays:            settings.CleanupTaskRetentionDays,
		CleanupTaskCutoff:                   cleanupTaskCutoff,
		ChannelTestTaskRetentionDays:        settings.ChannelTestTaskRetentionDays,
		ChannelTestTaskCutoff:               channelTestTaskCutoff,
		ModelUpdateTaskRetentionDays:        settings.ModelUpdateTaskRetentionDays,
		ModelUpdateTaskCutoff:               modelUpdateTaskCutoff,
		RatioHistoryRetentionDays:           settings.RatioHistoryRetentionDays,
		RatioHistoryCutoff:                  historyCutoffs.RatioHistory,
		StatusProbeHistoryRetentionDays:     settings.StatusProbeHistoryRetentionDays,
		StatusProbeHistoryCutoff:            statusProbeHistoryCutoff,
		GroupMonitorRetentionDays:           settings.GroupMonitorRetentionDays,
		GroupMonitorRetentionCutoff:         groupMonitorRetentionCutoff,
	}
	historyDeleted, err := model.DeleteChannelMonitorHistoryBeforeWithTaskCutoffs(
		ctx,
		historyCutoffs,
		[]string{
			model.SystemTaskTypeChannelRatioMonitor,
			upstreamAutomationTaskType,
			upstreamAccountBalanceTaskType,
			model.SystemTaskTypeChannelTest,
			model.SystemTaskTypeModelUpdate,
			channelMonitorSmartScheduleTaskType,
			channelMonitorSmartScheduleProbeTaskType,
			channelMonitorCostRetentionTaskType,
		},
		map[string]int64{
			model.SystemTaskTypeChannelRatioMonitor:  ratioMonitorTaskCutoff,
			upstreamAutomationTaskType:               ratioMonitorTaskCutoff,
			upstreamAccountBalanceTaskType:           ratioMonitorTaskCutoff,
			model.SystemTaskTypeChannelTest:          channelTestTaskCutoff,
			model.SystemTaskTypeModelUpdate:          modelUpdateTaskCutoff,
			channelMonitorSmartScheduleTaskType:      smartScheduleTaskCutoff,
			channelMonitorSmartScheduleProbeTaskType: smartScheduleProbeTaskCutoff,
			channelMonitorCostRetentionTaskType:      cleanupTaskCutoff,
		},
		batchSize,
		cleanupBudget.Slice(5),
	)
	result.ChannelMonitorHistoryRetentionResult = historyDeleted
	if err != nil {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, result, err)
		return
	}
	result.BudgetExhausted = result.BudgetExhausted || historyDeleted.Incomplete
	statusProbeBudget := cleanupBudget.Slice(4)
	statusProbeDeleted, err := model.DeleteChannelStatusProbeExecutionsBefore(
		ctx,
		statusProbeHistoryCutoff,
		batchSize,
		statusProbeBudget.Slice(2),
	)
	result.StatusProbeExecutionsDeleted = statusProbeDeleted
	if err != nil {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, result, err)
		return
	}
	groupMonitorDeleted, err := model.DeleteChannelGroupMonitorExecutionsBefore(
		ctx,
		groupMonitorRetentionCutoff,
		batchSize,
		statusProbeBudget.Slice(1),
	)
	result.GroupMonitorExecutionsDeleted = groupMonitorDeleted
	if err != nil {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, result, err)
		return
	}
	result.BudgetExhausted = result.BudgetExhausted || statusProbeBudget.Exhausted()
	dailyDeleted, err := model.DeleteChannelMonitorDailyMetricsBefore(ctx, dailyMetricCutoff, batchSize, cleanupBudget.Slice(3))
	result.ChannelMonitorDailyRetentionResult = dailyDeleted
	if err != nil {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, result, err)
		return
	}
	result.BudgetExhausted = result.BudgetExhausted || dailyDeleted.Incomplete
	var quotaCutoff, auditCutoff int64
	if settings.QuotaDataRetentionDays > 0 {
		quotaCutoff = channelMonitorCostRetentionCutoff(now, settings.QuotaDataRetentionDays)
	}
	if settings.AuditLogRetentionDays > 0 {
		auditCutoff = channelMonitorHistoryRetentionCutoff(now, settings.AuditLogRetentionDays)
	}
	supplemental, err := model.DeleteChannelMonitorSupplementalHistory(
		ctx, channelMonitorHistoryRetentionCutoff(now, settings.EventOutboxRetentionDays),
		dailyMetricCutoff, quotaCutoff, auditCutoff, batchSize, cleanupBudget.Slice(2),
	)
	result.ChannelMonitorSupplementalRetentionResult = supplemental
	if err != nil {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, result, err)
		return
	}
	result.BudgetExhausted = result.BudgetExhausted || supplemental.Incomplete
	costDeleted, err := model.DeleteChannelMonitorCostsBeforeWithDurationBucketCutoff(
		ctx, costCutoff, routeMetricCutoff, durationBucketCutoff, apiKeyMetricCutoff, batchSize, cleanupBudget.Slice(1),
	)
	result.ChannelMonitorCostRetentionResult = costDeleted
	if err != nil {
		finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusFailed, result, err)
		return
	}
	result.BudgetExhausted = result.BudgetExhausted || costDeleted.Incomplete || cleanupBudget.Exhausted()
	finishSystemTaskHandler(task, runnerID, model.SystemTaskStatusSucceeded, result, nil)
	if result.BudgetExhausted {
		scheduleChannelMonitorCleanupContinuation()
	}
}
