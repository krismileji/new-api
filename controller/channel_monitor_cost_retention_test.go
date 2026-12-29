package controller

import (
	"net/http"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestChannelMonitorCostRetentionSettingsUsePersistedDays(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want int
	}{
		{name: "missing uses default", want: defaultChannelMonitorCostRetentionDays},
		{name: "valid value", raw: "365", want: 365},
		{name: "below minimum uses default", raw: "0", want: defaultChannelMonitorCostRetentionDays},
		{name: "above maximum uses default", raw: "3651", want: defaultChannelMonitorCostRetentionDays},
		{name: "invalid value uses default", raw: "invalid", want: defaultChannelMonitorCostRetentionDays},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			values := map[string]string{}
			if test.raw != "" {
				values[channelMonitorCostRetentionDaysOption] = test.raw
			}
			useChannelMonitorOptionMap(t, values)

			assert.Equal(t, test.want, getChannelMonitorSettings().CostRetentionDays)
		})
	}
}

func TestChannelMonitorHistoryRetentionSettingsUsePersistedDays(t *testing.T) {
	tests := []struct {
		name                       string
		values                     map[string]string
		wantExecutionDetail        int
		wantTask                   int
		wantRatioHistory           int
		wantStatusProbe            int
		wantRouteMetric            int
		wantAPIKeyMetric           int
		wantDurationBucket         int
		wantDailyMetric            int
		wantRatioMonitorTask       int
		wantSmartScheduleTask      int
		wantSmartScheduleProbeTask int
		wantCleanupTask            int
		wantChannelTestTask        int
		wantModelUpdateTask        int
		wantGroupMonitor           int
	}{
		{
			name:                       "missing uses defaults",
			values:                     map[string]string{},
			wantExecutionDetail:        defaultChannelMonitorExecutionDetailRetentionDays,
			wantTask:                   defaultChannelMonitorTaskRetentionDays,
			wantRatioHistory:           defaultChannelMonitorRatioHistoryRetentionDays,
			wantStatusProbe:            defaultChannelMonitorStatusProbeHistoryRetentionDays,
			wantRouteMetric:            defaultChannelMonitorRouteMetricRetentionDays,
			wantAPIKeyMetric:           defaultChannelMonitorAPIKeyMetricRetentionDays,
			wantDurationBucket:         defaultChannelMonitorDurationBucketRetentionDays,
			wantDailyMetric:            defaultChannelMonitorDailyMetricRetentionDays,
			wantRatioMonitorTask:       defaultChannelMonitorRatioMonitorTaskRetentionDays,
			wantSmartScheduleTask:      defaultChannelMonitorSmartScheduleTaskRetentionDays,
			wantSmartScheduleProbeTask: defaultChannelMonitorSmartScheduleProbeTaskRetentionDays,
			wantCleanupTask:            defaultChannelMonitorCleanupTaskRetentionDays,
			wantChannelTestTask:        defaultChannelMonitorChannelTestTaskRetentionDays,
			wantModelUpdateTask:        defaultChannelMonitorModelUpdateTaskRetentionDays,
			wantGroupMonitor:           defaultChannelMonitorGroupMonitorRetentionDays,
		},
		{
			name: "valid values",
			values: map[string]string{
				channelMonitorExecutionDetailRetentionDaysOption:        "30",
				channelMonitorTaskRetentionDaysOption:                   "180",
				channelMonitorRatioHistoryRetentionDaysOption:           "730",
				channelMonitorStatusProbeHistoryRetentionDaysOption:     "21",
				channelMonitorRouteMetricRetentionDaysOption:            "21",
				channelMonitorAPIKeyMetricRetentionDaysOption:           "5",
				channelMonitorDurationBucketRetentionDaysOption:         "15",
				channelMonitorDailyMetricRetentionDaysOption:            "15",
				channelMonitorRatioMonitorTaskRetentionDaysOption:       "11",
				channelMonitorSmartScheduleTaskRetentionDaysOption:      "22",
				channelMonitorSmartScheduleProbeTaskRetentionDaysOption: "33",
				channelMonitorCleanupTaskRetentionDaysOption:            "44",
				channelMonitorChannelTestTaskRetentionDaysOption:        "77",
				channelMonitorModelUpdateTaskRetentionDaysOption:        "88",
				channelMonitorGroupMonitorRetentionDaysOption:           "55",
			},
			wantExecutionDetail:        30,
			wantTask:                   180,
			wantRatioHistory:           730,
			wantStatusProbe:            21,
			wantRouteMetric:            21,
			wantAPIKeyMetric:           5,
			wantDurationBucket:         15,
			wantDailyMetric:            15,
			wantRatioMonitorTask:       11,
			wantSmartScheduleTask:      22,
			wantSmartScheduleProbeTask: 33,
			wantCleanupTask:            44,
			wantChannelTestTask:        77,
			wantModelUpdateTask:        88,
			wantGroupMonitor:           55,
		},
		{
			name: "invalid values use defaults",
			values: map[string]string{
				channelMonitorExecutionDetailRetentionDaysOption:        "0",
				channelMonitorTaskRetentionDaysOption:                   "3651",
				channelMonitorRatioHistoryRetentionDaysOption:           "invalid",
				channelMonitorStatusProbeHistoryRetentionDaysOption:     "91",
				channelMonitorRouteMetricRetentionDaysOption:            "0",
				channelMonitorAPIKeyMetricRetentionDaysOption:           "3651",
				channelMonitorRatioMonitorTaskRetentionDaysOption:       "0",
				channelMonitorSmartScheduleTaskRetentionDaysOption:      "3651",
				channelMonitorSmartScheduleProbeTaskRetentionDaysOption: "invalid",
				channelMonitorCleanupTaskRetentionDaysOption:            "0",
				channelMonitorChannelTestTaskRetentionDaysOption:        "0",
				channelMonitorModelUpdateTaskRetentionDaysOption:        "3651",
				channelMonitorGroupMonitorRetentionDaysOption:           "0",
			},
			wantExecutionDetail:        defaultChannelMonitorExecutionDetailRetentionDays,
			wantTask:                   defaultChannelMonitorTaskRetentionDays,
			wantRatioHistory:           defaultChannelMonitorRatioHistoryRetentionDays,
			wantStatusProbe:            defaultChannelMonitorStatusProbeHistoryRetentionDays,
			wantRouteMetric:            defaultChannelMonitorRouteMetricRetentionDays,
			wantAPIKeyMetric:           defaultChannelMonitorAPIKeyMetricRetentionDays,
			wantDurationBucket:         defaultChannelMonitorDurationBucketRetentionDays,
			wantDailyMetric:            defaultChannelMonitorDailyMetricRetentionDays,
			wantRatioMonitorTask:       defaultChannelMonitorRatioMonitorTaskRetentionDays,
			wantSmartScheduleTask:      defaultChannelMonitorSmartScheduleTaskRetentionDays,
			wantSmartScheduleProbeTask: defaultChannelMonitorSmartScheduleProbeTaskRetentionDays,
			wantCleanupTask:            defaultChannelMonitorCleanupTaskRetentionDays,
			wantChannelTestTask:        defaultChannelMonitorChannelTestTaskRetentionDays,
			wantModelUpdateTask:        defaultChannelMonitorModelUpdateTaskRetentionDays,
			wantGroupMonitor:           defaultChannelMonitorGroupMonitorRetentionDays,
		},
		{
			name: "task retention is raised to preserve execution details",
			values: map[string]string{
				channelMonitorExecutionDetailRetentionDaysOption: "365",
				channelMonitorTaskRetentionDaysOption:            "30",
			},
			wantExecutionDetail:        365,
			wantTask:                   365,
			wantRatioHistory:           defaultChannelMonitorRatioHistoryRetentionDays,
			wantStatusProbe:            defaultChannelMonitorStatusProbeHistoryRetentionDays,
			wantRouteMetric:            defaultChannelMonitorRouteMetricRetentionDays,
			wantAPIKeyMetric:           defaultChannelMonitorAPIKeyMetricRetentionDays,
			wantDurationBucket:         defaultChannelMonitorDurationBucketRetentionDays,
			wantDailyMetric:            defaultChannelMonitorDailyMetricRetentionDays,
			wantRatioMonitorTask:       defaultChannelMonitorRatioMonitorTaskRetentionDays,
			wantSmartScheduleTask:      defaultChannelMonitorSmartScheduleTaskRetentionDays,
			wantSmartScheduleProbeTask: defaultChannelMonitorSmartScheduleProbeTaskRetentionDays,
			wantCleanupTask:            defaultChannelMonitorCleanupTaskRetentionDays,
			wantChannelTestTask:        defaultChannelMonitorChannelTestTaskRetentionDays,
			wantModelUpdateTask:        defaultChannelMonitorModelUpdateTaskRetentionDays,
			wantGroupMonitor:           defaultChannelMonitorGroupMonitorRetentionDays,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useChannelMonitorOptionMap(t, test.values)

			settings := getChannelMonitorSettings()
			assert.Equal(t, test.wantExecutionDetail, settings.ExecutionDetailRetentionDays)
			assert.Equal(t, test.wantTask, settings.TaskRetentionDays)
			assert.Equal(t, test.wantRatioHistory, settings.RatioHistoryRetentionDays)
			assert.Equal(t, test.wantStatusProbe, settings.StatusProbeHistoryRetentionDays)
			assert.Equal(t, test.wantRouteMetric, settings.RouteMetricRetentionDays)
			assert.Equal(t, test.wantAPIKeyMetric, settings.APIKeyMetricRetentionDays)
			assert.Equal(t, test.wantDurationBucket, settings.DurationBucketRetentionDays)
			assert.Equal(t, test.wantDailyMetric, settings.DailyMetricRetentionDays)
			assert.Equal(t, test.wantRatioMonitorTask, settings.RatioMonitorTaskRetentionDays)
			assert.Equal(t, test.wantSmartScheduleTask, settings.SmartScheduleTaskRetentionDays)
			assert.Equal(t, test.wantSmartScheduleProbeTask, settings.SmartScheduleProbeTaskRetentionDays)
			assert.Equal(t, test.wantCleanupTask, settings.CleanupTaskRetentionDays)
			assert.Equal(t, test.wantChannelTestTask, settings.ChannelTestTaskRetentionDays)
			assert.Equal(t, test.wantModelUpdateTask, settings.ModelUpdateTaskRetentionDays)
			assert.Equal(t, test.wantGroupMonitor, settings.GroupMonitorRetentionDays)
		})
	}
}

func TestChannelMonitorCleanupSettingsUsePersistedValues(t *testing.T) {
	tests := []struct {
		name                    string
		values                  map[string]string
		wantEnabled             bool
		wantBatchSize           int
		wantBudgetSeconds       int
		wantContinuationSeconds int
		wantIntervalMinutes     int
	}{
		{
			name:                    "missing uses defaults",
			values:                  map[string]string{},
			wantEnabled:             defaultChannelMonitorCleanupEnabled,
			wantBatchSize:           defaultChannelMonitorCleanupBatchSize,
			wantBudgetSeconds:       defaultChannelMonitorCleanupBudgetSeconds,
			wantContinuationSeconds: defaultChannelMonitorCleanupContinuationSeconds,
			wantIntervalMinutes:     defaultChannelMonitorCleanupIntervalMinutes,
		},
		{
			name: "valid values",
			values: map[string]string{
				channelMonitorCleanupEnabledOption:             "false",
				channelMonitorCleanupBatchSizeOption:           "5000",
				channelMonitorCleanupBudgetSecondsOption:       "120",
				channelMonitorCleanupContinuationSecondsOption: "300",
				channelMonitorCleanupIntervalMinutesOption:     "720",
			},
			wantBatchSize:           5000,
			wantBudgetSeconds:       120,
			wantContinuationSeconds: 300,
			wantIntervalMinutes:     720,
		},
		{
			name: "invalid values use defaults",
			values: map[string]string{
				channelMonitorCleanupEnabledOption:             "invalid",
				channelMonitorCleanupBatchSizeOption:           "0",
				channelMonitorCleanupBudgetSecondsOption:       "301",
				channelMonitorCleanupContinuationSecondsOption: "14",
				channelMonitorCleanupIntervalMinutesOption:     "10081",
			},
			wantEnabled:             defaultChannelMonitorCleanupEnabled,
			wantBatchSize:           defaultChannelMonitorCleanupBatchSize,
			wantBudgetSeconds:       defaultChannelMonitorCleanupBudgetSeconds,
			wantContinuationSeconds: defaultChannelMonitorCleanupContinuationSeconds,
			wantIntervalMinutes:     defaultChannelMonitorCleanupIntervalMinutes,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useChannelMonitorOptionMap(t, test.values)

			settings := getChannelMonitorSettings()
			assert.Equal(t, test.wantEnabled, settings.CleanupEnabled)
			assert.Equal(t, test.wantBatchSize, settings.CleanupBatchSize)
			assert.Equal(t, test.wantBudgetSeconds, settings.CleanupBudgetSeconds)
			assert.Equal(t, test.wantContinuationSeconds, settings.CleanupContinuationSeconds)
			assert.Equal(t, test.wantIntervalMinutes, settings.CleanupIntervalMinutes)
		})
	}
}

func TestGetChannelMonitorOverviewReturnsRetentionDefaultsWhenOptionsAreMissing(t *testing.T) {
	setupChannelMonitorControllerTestDB(t)
	useChannelMonitorOptionMap(t, map[string]string{})

	ctx, recorder := newChannelMonitorControllerContext(t, http.MethodGet, "/api/channel_monitor", nil)
	GetChannelMonitorOverview(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Settings channelMonitorSettings `json:"settings"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	assert.Equal(t, 30, response.Data.Settings.CostRetentionDays)
	assert.Equal(t, 3, response.Data.Settings.ExecutionDetailRetentionDays)
	assert.Equal(t, 7, response.Data.Settings.TaskRetentionDays)
	assert.Equal(t, 365, response.Data.Settings.RatioHistoryRetentionDays)
	assert.Equal(t, 7, response.Data.Settings.StatusProbeHistoryRetentionDays)
	assert.Equal(t, 30, response.Data.Settings.RouteMetricRetentionDays)
	assert.Equal(t, 7, response.Data.Settings.APIKeyMetricRetentionDays)
	assert.True(t, response.Data.Settings.CleanupEnabled)
	assert.Equal(t, 1000, response.Data.Settings.CleanupBatchSize)
	assert.Equal(t, 10, response.Data.Settings.CleanupBudgetSeconds)
	assert.Equal(t, 60, response.Data.Settings.CleanupContinuationSeconds)
	assert.Equal(t, 1440, response.Data.Settings.CleanupIntervalMinutes)
}

func TestGetChannelMonitorOverviewUsesDatabaseSettingsInsteadOfStaleNodeCache(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	useChannelMonitorOptionMap(t, map[string]string{
		channelMonitorExecutionDetailRetentionDaysOption: "180",
		channelMonitorTaskRetentionDaysOption:            "180",
		channelMonitorCleanupEnabledOption:               "true",
		channelMonitorProbeResponseOption:                "false",
		"GroupRatio":                                     `{"vip":9}`,
		channelMonitorGroupCoefficientsOption:            `{"vip":9}`,
	})
	originalGroupRatios := ratio_setting.GroupRatio2JSONString()
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"vip":9}`))
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalGroupRatios))
	})
	require.NoError(t, db.Create(&[]model.Option{
		{Key: channelMonitorExecutionDetailRetentionDaysOption, Value: "30"},
		{Key: channelMonitorTaskRetentionDaysOption, Value: "120"},
		{Key: channelMonitorCleanupEnabledOption, Value: "false"},
		{Key: channelMonitorProbeResponseOption, Value: "true"},
		{Key: "GroupRatio", Value: `{"vip":1.25}`},
		{Key: channelMonitorGroupCoefficientsOption, Value: `{"vip":0.8}`},
	}).Error)

	ctx, recorder := newChannelMonitorControllerContext(t, http.MethodGet, "/api/channel_monitor", nil)
	GetChannelMonitorOverview(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Settings          channelMonitorSettings `json:"settings"`
			GroupRatios       map[string]float64     `json:"group_ratios"`
			GroupCoefficients map[string]float64     `json:"group_coefficients"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	assert.Equal(t, 30, response.Data.Settings.ExecutionDetailRetentionDays)
	assert.Equal(t, 120, response.Data.Settings.TaskRetentionDays)
	assert.False(t, response.Data.Settings.CleanupEnabled)
	assert.True(t, response.Data.Settings.ProbeResponseEnabled)
	assert.Equal(t, map[string]float64{"vip": 1.25}, response.Data.GroupRatios)
	assert.Equal(t, map[string]float64{"vip": 0.8}, response.Data.GroupCoefficients)

	require.NoError(t, db.Model(&model.Option{}).Where("key IN ?", []string{"GroupRatio", channelMonitorGroupCoefficientsOption}).
		Update("value", "null").Error)
	nullContext, nullRecorder := newChannelMonitorControllerContext(t, http.MethodGet, "/api/channel_monitor", nil)
	GetChannelMonitorOverview(nullContext)
	require.Equal(t, http.StatusOK, nullRecorder.Code)

	var nullResponse struct {
		Success bool `json:"success"`
		Data    struct {
			GroupRatios       map[string]float64 `json:"group_ratios"`
			GroupCoefficients map[string]float64 `json:"group_coefficients"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(nullRecorder.Body.Bytes(), &nullResponse))
	require.True(t, nullResponse.Success)
	assert.Empty(t, nullResponse.Data.GroupRatios)
	assert.Empty(t, nullResponse.Data.GroupCoefficients)
}

func TestLoadChannelMonitorRetentionSettingsUsesDatabaseInsteadOfStaleNodeCache(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	useChannelMonitorOptionMap(t, map[string]string{
		channelMonitorCostRetentionDaysOption:               "7",
		channelMonitorExecutionDetailRetentionDaysOption:    "7",
		channelMonitorTaskRetentionDaysOption:               "7",
		channelMonitorRatioHistoryRetentionDaysOption:       "7",
		channelMonitorStatusProbeHistoryRetentionDaysOption: "7",
		channelMonitorRouteMetricRetentionDaysOption:        "7",
		channelMonitorDurationBucketRetentionDaysOption:     "7",
		channelMonitorDailyMetricRetentionDaysOption:        "7",
		channelMonitorAPIKeyMetricRetentionDaysOption:       "7",
	})
	require.NoError(t, db.Create(&[]model.Option{
		{Key: channelMonitorCostRetentionDaysOption, Value: "180"},
		{Key: channelMonitorExecutionDetailRetentionDaysOption, Value: "30"},
		{Key: channelMonitorTaskRetentionDaysOption, Value: "120"},
		{Key: channelMonitorRatioHistoryRetentionDaysOption, Value: "730"},
		{Key: channelMonitorStatusProbeHistoryRetentionDaysOption, Value: "21"},
		{Key: channelMonitorRouteMetricRetentionDaysOption, Value: "21"},
		{Key: channelMonitorDurationBucketRetentionDaysOption, Value: "15"},
		{Key: channelMonitorDailyMetricRetentionDaysOption, Value: "15"},
		{Key: channelMonitorAPIKeyMetricRetentionDaysOption, Value: "5"},
	}).Error)

	settings, err := loadChannelMonitorRetentionSettings(t.Context())

	require.NoError(t, err)
	assert.Equal(t, 180, settings.CostRetentionDays)
	assert.Equal(t, 30, settings.ExecutionDetailRetentionDays)
	assert.Equal(t, 120, settings.TaskRetentionDays)
	assert.Equal(t, 730, settings.RatioHistoryRetentionDays)
	assert.Equal(t, 21, settings.StatusProbeHistoryRetentionDays)
	assert.Equal(t, 21, settings.RouteMetricRetentionDays)
	assert.Equal(t, 15, settings.DurationBucketRetentionDays)
	assert.Equal(t, 15, settings.DailyMetricRetentionDays)
	assert.Equal(t, 5, settings.APIKeyMetricRetentionDays)
}

func TestLoadChannelMonitorCleanupSettingsUsesDatabaseInsteadOfStaleNodeCache(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	useChannelMonitorOptionMap(t, map[string]string{
		channelMonitorCleanupEnabledOption:             "true",
		channelMonitorCleanupBatchSizeOption:           "1000",
		channelMonitorCleanupBudgetSecondsOption:       "10",
		channelMonitorCleanupContinuationSecondsOption: "60",
		channelMonitorCleanupIntervalMinutesOption:     "60",
	})
	require.NoError(t, db.Create(&[]model.Option{
		{Key: channelMonitorCleanupEnabledOption, Value: "false"},
		{Key: channelMonitorCleanupBatchSizeOption, Value: "2500"},
		{Key: channelMonitorCleanupBudgetSecondsOption, Value: "45"},
		{Key: channelMonitorCleanupContinuationSecondsOption, Value: "90"},
		{Key: channelMonitorCleanupIntervalMinutesOption, Value: "720"},
	}).Error)

	settings, err := loadChannelMonitorCleanupSettings(t.Context())

	require.NoError(t, err)
	assert.False(t, settings.Enabled)
	assert.Equal(t, 2500, settings.BatchSize)
	assert.Equal(t, 45, settings.BudgetSeconds)
	assert.Equal(t, 90, settings.ContinuationSeconds)
	assert.Equal(t, 720, settings.IntervalMinutes)
}

func TestUpdateChannelMonitorSettingsPersistsHistoryRetentionDays(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	useChannelMonitorOptionMap(t, map[string]string{})
	ctx, recorder := newChannelMonitorControllerContext(t, http.MethodPut, "/api/channel_monitor/settings", map[string]any{
		"event_outbox_retention_days":              12,
		"cost_outbox_retention_days":               45,
		"quota_data_retention_days":                0,
		"audit_log_retention_days":                 120,
		"subscription_pre_consume_retention_days":  10,
		"cost_retention_days":                      45,
		"execution_detail_retention_days":          30,
		"task_retention_days":                      180,
		"ratio_monitor_task_retention_days":        11,
		"smart_schedule_task_retention_days":       22,
		"smart_schedule_probe_task_retention_days": 33,
		"cleanup_task_retention_days":              44,
		"channel_test_task_retention_days":         77,
		"model_update_task_retention_days":         88,
		"ratio_history_retention_days":             730,
		"status_probe_history_retention_days":      21,
		"group_monitor_retention_days":             55,
		"route_metric_retention_days":              21,
		"duration_bucket_retention_days":           15,
		"daily_metric_retention_days":              15,
		"api_key_metric_retention_days":            5,
		"cleanup_enabled":                          false,
		"cleanup_batch_size":                       2500,
		"cleanup_budget_seconds":                   45,
		"cleanup_continuation_seconds":             90,
		"cleanup_interval_minutes":                 360,
	})

	UpdateChannelMonitorSettings(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response channelMonitorSettingsAPIResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	assert.Equal(t, 12, response.Data.EventOutboxRetentionDays)
	assert.Equal(t, 45, response.Data.CostOutboxRetentionDays)
	assert.Equal(t, 0, response.Data.QuotaDataRetentionDays)
	assert.Equal(t, 120, response.Data.AuditLogRetentionDays)
	assert.Equal(t, 10, response.Data.SubscriptionPreConsumeRetentionDays)
	current, err := loadChannelMonitorRetentionSettings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 12, current.EventOutboxRetentionDays)
	assert.Zero(t, current.QuotaDataRetentionDays)
	assert.Equal(t, 120, current.AuditLogRetentionDays)
	costDays, err := model.CostEventRetention.LoadDays(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 45, costDays)
	preConsumeDays, err := model.SubscriptionPreConsumeRetention.LoadDays(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 10, preConsumeDays)
	assert.Equal(t, 45, response.Data.CostRetentionDays)
	assert.Equal(t, 30, response.Data.ExecutionDetailRetentionDays)
	assert.Equal(t, 180, response.Data.TaskRetentionDays)
	assert.Equal(t, 11, response.Data.RatioMonitorTaskRetentionDays)
	assert.Equal(t, 22, response.Data.SmartScheduleTaskRetentionDays)
	assert.Equal(t, 33, response.Data.SmartScheduleProbeTaskRetentionDays)
	assert.Equal(t, 44, response.Data.CleanupTaskRetentionDays)
	assert.Equal(t, 77, response.Data.ChannelTestTaskRetentionDays)
	assert.Equal(t, 88, response.Data.ModelUpdateTaskRetentionDays)
	assert.Equal(t, 730, response.Data.RatioHistoryRetentionDays)
	assert.Equal(t, 21, response.Data.StatusProbeHistoryRetentionDays)
	assert.Equal(t, 55, response.Data.GroupMonitorRetentionDays)
	assert.Equal(t, 21, response.Data.RouteMetricRetentionDays)
	assert.Equal(t, 15, response.Data.DurationBucketRetentionDays)
	assert.Equal(t, 15, response.Data.DailyMetricRetentionDays)
	assert.Equal(t, 5, response.Data.APIKeyMetricRetentionDays)
	assert.False(t, response.Data.CleanupEnabled)
	assert.Equal(t, 2500, response.Data.CleanupBatchSize)
	assert.Equal(t, 45, response.Data.CleanupBudgetSeconds)
	assert.Equal(t, 90, response.Data.CleanupContinuationSeconds)
	assert.Equal(t, 360, response.Data.CleanupIntervalMinutes)

	wantOptions := map[string]string{
		model.MonitorEventRetention.Key:                         "12",
		model.CostEventRetention.Key:                            "45",
		model.QuotaDataRetention.Key:                            "0",
		model.AuditLogRetention.Key:                             "120",
		model.SubscriptionPreConsumeRetention.Key:               "10",
		channelMonitorCostRetentionDaysOption:                   "45",
		channelMonitorExecutionDetailRetentionDaysOption:        "30",
		channelMonitorTaskRetentionDaysOption:                   "180",
		channelMonitorRatioMonitorTaskRetentionDaysOption:       "11",
		channelMonitorSmartScheduleTaskRetentionDaysOption:      "22",
		channelMonitorSmartScheduleProbeTaskRetentionDaysOption: "33",
		channelMonitorCleanupTaskRetentionDaysOption:            "44",
		channelMonitorChannelTestTaskRetentionDaysOption:        "77",
		channelMonitorModelUpdateTaskRetentionDaysOption:        "88",
		channelMonitorRatioHistoryRetentionDaysOption:           "730",
		channelMonitorStatusProbeHistoryRetentionDaysOption:     "21",
		channelMonitorGroupMonitorRetentionDaysOption:           "55",
		channelMonitorRouteMetricRetentionDaysOption:            "21",
		channelMonitorDurationBucketRetentionDaysOption:         "15",
		channelMonitorDailyMetricRetentionDaysOption:            "15",
		channelMonitorAPIKeyMetricRetentionDaysOption:           "5",
		channelMonitorCleanupEnabledOption:                      "false",
		channelMonitorCleanupBatchSizeOption:                    "2500",
		channelMonitorCleanupBudgetSecondsOption:                "45",
		channelMonitorCleanupContinuationSecondsOption:          "90",
		channelMonitorCleanupIntervalMinutesOption:              "360",
	}
	for key, want := range wantOptions {
		var option model.Option
		require.NoError(t, db.Where("key = ?", key).First(&option).Error)
		assert.Equal(t, want, option.Value)
	}
	assert.Equal(t, 360*time.Minute, (channelMonitorCostRetentionTaskHandler{}).Interval())
}

func TestUpdateChannelMonitorSettingsValidatesAgainstDatabaseSnapshot(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	useChannelMonitorOptionMap(t, map[string]string{
		channelMonitorExecutionDetailRetentionDaysOption: "180",
		channelMonitorTaskRetentionDaysOption:            "180",
	})
	require.NoError(t, db.Create(&[]model.Option{
		{Key: channelMonitorExecutionDetailRetentionDaysOption, Value: "30"},
		{Key: channelMonitorTaskRetentionDaysOption, Value: "120"},
	}).Error)
	ctx, recorder := newChannelMonitorControllerContext(t, http.MethodPut, "/api/channel_monitor/settings", map[string]any{
		"task_retention_days": 60,
	})

	UpdateChannelMonitorSettings(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response channelMonitorSettingsAPIResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	assert.Equal(t, 30, response.Data.ExecutionDetailRetentionDays)
	assert.Equal(t, 60, response.Data.TaskRetentionDays)
	var executionDetailOption model.Option
	require.NoError(t, db.Where("key = ?", channelMonitorExecutionDetailRetentionDaysOption).First(&executionDetailOption).Error)
	assert.Equal(t, "30", executionDetailOption.Value)
}

func TestUpdateChannelMonitorSettingsRejectsInvalidHistoryRetentionDays(t *testing.T) {
	tests := []struct {
		name  string
		field string
		value int
	}{
		{name: "execution detail below minimum", field: "execution_detail_retention_days", value: 0},
		{name: "execution detail above maximum", field: "execution_detail_retention_days", value: 3651},
		{name: "task below minimum", field: "task_retention_days", value: 0},
		{name: "task above maximum", field: "task_retention_days", value: 3651},
		{name: "ratio history below minimum", field: "ratio_history_retention_days", value: 0},
		{name: "ratio history above maximum", field: "ratio_history_retention_days", value: 3651},
		{name: "status probe below minimum", field: "status_probe_history_retention_days", value: 0},
		{name: "status probe above maximum", field: "status_probe_history_retention_days", value: 91},
		{name: "event_outbox invalid", field: "event_outbox_retention_days", value: 2},
		{name: "cost_outbox invalid", field: "cost_outbox_retention_days", value: 6},
		{name: "quota_data invalid", field: "quota_data_retention_days", value: -1},
		{name: "audit_log invalid", field: "audit_log_retention_days", value: 89},
		{name: "subscription_pre_consume invalid", field: "subscription_pre_consume_retention_days", value: 6},
		{name: "daily metric protects today and yesterday", field: "daily_metric_retention_days", value: 1},
		{name: "daily metric above maximum", field: "daily_metric_retention_days", value: 3651},
		{name: "route metric below minimum", field: "route_metric_retention_days", value: 0},
		{name: "route metric above maximum", field: "route_metric_retention_days", value: 3651},
		{name: "API Key metric below minimum", field: "api_key_metric_retention_days", value: 0},
		{name: "API Key metric above maximum", field: "api_key_metric_retention_days", value: 3651},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useChannelMonitorOptionMap(t, map[string]string{})
			ctx, recorder := newChannelMonitorControllerContext(t, http.MethodPut, "/api/channel_monitor/settings", map[string]any{
				test.field: test.value,
			})

			UpdateChannelMonitorSettings(ctx)

			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.Contains(t, recorder.Body.String(), "保留天数")
		})
	}
}

func TestUpdateChannelMonitorSettingsAcceptsCleanupSettingBounds(t *testing.T) {
	tests := []struct {
		name    string
		request map[string]any
	}{
		{
			name: "minimum",
			request: map[string]any{
				"cleanup_batch_size":           minChannelMonitorCleanupBatchSize,
				"cleanup_budget_seconds":       minChannelMonitorCleanupBudgetSeconds,
				"cleanup_continuation_seconds": minChannelMonitorCleanupContinuationSeconds,
				"cleanup_interval_minutes":     minChannelMonitorCleanupIntervalMinutes,
			},
		},
		{
			name: "maximum",
			request: map[string]any{
				"cleanup_batch_size":           maxChannelMonitorCleanupBatchSize,
				"cleanup_budget_seconds":       maxChannelMonitorCleanupBudgetSeconds,
				"cleanup_continuation_seconds": maxChannelMonitorCleanupContinuationSeconds,
				"cleanup_interval_minutes":     maxChannelMonitorCleanupIntervalMinutes,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setupChannelMonitorControllerTestDB(t)
			useChannelMonitorOptionMap(t, map[string]string{})
			ctx, recorder := newChannelMonitorControllerContext(
				t, http.MethodPut, "/api/channel_monitor/settings", test.request,
			)

			UpdateChannelMonitorSettings(ctx)

			require.Equal(t, http.StatusOK, recorder.Code)
			var response channelMonitorSettingsAPIResponse
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.True(t, response.Success)
			assert.Equal(t, test.request["cleanup_batch_size"], response.Data.CleanupBatchSize)
			assert.Equal(t, test.request["cleanup_budget_seconds"], response.Data.CleanupBudgetSeconds)
			assert.Equal(t, test.request["cleanup_continuation_seconds"], response.Data.CleanupContinuationSeconds)
			assert.Equal(t, test.request["cleanup_interval_minutes"], response.Data.CleanupIntervalMinutes)
		})
	}
}

func TestUpdateChannelMonitorSettingsRejectsInvalidCleanupSettings(t *testing.T) {
	tests := []struct {
		name  string
		field string
		value int
	}{
		{name: "batch below minimum", field: "cleanup_batch_size", value: 0},
		{name: "batch above maximum", field: "cleanup_batch_size", value: 10001},
		{name: "budget below minimum", field: "cleanup_budget_seconds", value: 0},
		{name: "budget above maximum", field: "cleanup_budget_seconds", value: 301},
		{name: "continuation below minimum", field: "cleanup_continuation_seconds", value: 14},
		{name: "continuation above maximum", field: "cleanup_continuation_seconds", value: 3601},
		{name: "interval below minimum", field: "cleanup_interval_minutes", value: 59},
		{name: "interval above maximum", field: "cleanup_interval_minutes", value: 10081},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useChannelMonitorOptionMap(t, map[string]string{})
			ctx, recorder := newChannelMonitorControllerContext(t, http.MethodPut, "/api/channel_monitor/settings", map[string]any{
				test.field: test.value,
			})

			UpdateChannelMonitorSettings(ctx)

			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.Contains(t, recorder.Body.String(), "清理")
		})
	}
}

func TestUpdateChannelMonitorSettingsRejectsTaskRetentionShorterThanExecutionDetails(t *testing.T) {
	useChannelMonitorOptionMap(t, map[string]string{})
	ctx, recorder := newChannelMonitorControllerContext(t, http.MethodPut, "/api/channel_monitor/settings", map[string]any{
		"execution_detail_retention_days": 180,
		"task_retention_days":             30,
	})

	UpdateChannelMonitorSettings(ctx)

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "监控任务保留天数不能小于调度执行明细保留天数")
}

func TestChannelMonitorCostRetentionCutoffKeepsExactBeijingCalendarDays(t *testing.T) {
	now := time.Date(2026, 7, 25, 7, 30, 0, 0, time.UTC).Unix()
	todayStart := model.ChannelDailyCostDayStart(now)

	assert.Equal(t, todayStart, channelMonitorCostRetentionCutoff(now, 1))
	assert.Equal(
		t,
		todayStart-int64(defaultChannelMonitorCostRetentionDays-1)*channelMonitorCostDaySeconds,
		channelMonitorCostRetentionCutoff(now, defaultChannelMonitorCostRetentionDays),
	)
}

func TestChannelMonitorHistoryRetentionCutoffUsesFullDays(t *testing.T) {
	const now = int64(2_000_000)

	assert.Equal(t, now-14*channelMonitorCostDaySeconds, channelMonitorHistoryRetentionCutoff(now, 14))
}

func TestChannelMonitorMinuteRetentionCutoffProtectsLongestScheduleWindow(t *testing.T) {
	const now = int64(2_000_000)
	requiredStart := now - int64(180*time.Minute/time.Second)
	requiredStart -= requiredStart % 60

	cutoff, protectedMinutes := channelMonitorMinuteRetentionCutoff(
		now,
		now-int64(time.Hour/time.Second),
		60,
		180,
	)
	assert.Equal(t, requiredStart, cutoff)
	assert.Equal(t, 180, protectedMinutes)

	olderConfiguredCutoff := now - int64(24*time.Hour/time.Second)
	cutoff, protectedMinutes = channelMonitorMinuteRetentionCutoff(
		now,
		olderConfiguredCutoff,
		60,
		180,
	)
	assert.Equal(t, olderConfiguredCutoff, cutoff)
	assert.Equal(t, 180, protectedMinutes)
}

func TestChannelMonitorCleanupHandlerEnabledUsesDatabaseValue(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	useChannelMonitorOptionMap(t, map[string]string{
		channelMonitorCleanupEnabledOption: "false",
	})
	require.NoError(t, db.Create(&model.Option{
		Key:   channelMonitorCleanupEnabledOption,
		Value: "true",
	}).Error)

	handler := channelMonitorCostRetentionTaskHandler{}
	assert.True(t, handler.Enabled())
	require.NoError(t, db.Model(&model.Option{}).
		Where("key = ?", channelMonitorCleanupEnabledOption).
		Update("value", "false").Error)
	assert.False(t, handler.Enabled())
}

func TestChannelMonitorCleanupIntervalUsesLatestDatabaseValue(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	useChannelMonitorOptionMap(t, map[string]string{
		channelMonitorCleanupIntervalMinutesOption: "60",
	})
	require.NoError(t, db.Create(&model.Option{
		Key:   channelMonitorCleanupIntervalMinutesOption,
		Value: "720",
	}).Error)

	assert.Equal(t, 720*time.Minute, (channelMonitorCostRetentionTaskHandler{}).Interval())
}

func TestDisabledChannelMonitorCleanupFinishesQueuedTaskWithoutDeletingData(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	require.NoError(t, db.Create(&model.Option{
		Key:   channelMonitorCleanupEnabledOption,
		Value: "false",
	}).Error)
	require.NoError(t, db.Create(&model.ChannelDailyCost{
		ChannelId: 1,
		DayStart:  1,
	}).Error)
	task, err := model.CreateSystemTask(channelMonitorCostRetentionTaskType, nil, nil)
	require.NoError(t, err)
	const runnerID = "cleanup-disabled-test"
	claimedTask, claimed, err := model.ClaimSystemTask(
		task.ID,
		channelMonitorCostRetentionTaskType,
		runnerID,
		common.GetTimestamp()+60,
	)
	require.NoError(t, err)
	require.True(t, claimed)

	(channelMonitorCostRetentionTaskHandler{}).Run(t.Context(), claimedTask, runnerID)

	storedTask, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, storedTask)
	assert.Equal(t, model.SystemTaskStatusSucceeded, storedTask.Status)
	var remaining int64
	require.NoError(t, db.Model(&model.ChannelDailyCost{}).Count(&remaining).Error)
	assert.Equal(t, int64(1), remaining)
}

func TestScheduleChannelMonitorCleanupContinuationUsesLatestDatabaseDelay(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	useChannelMonitorOptionMap(t, map[string]string{
		channelMonitorCleanupEnabledOption:             "false",
		channelMonitorCleanupContinuationSecondsOption: "15",
	})
	require.NoError(t, db.Create(&[]model.Option{
		{Key: channelMonitorCleanupEnabledOption, Value: "true"},
		{Key: channelMonitorCleanupContinuationSecondsOption, Value: "45"},
	}).Error)
	originalScheduler := channelMonitorCleanupContinuationScheduler
	t.Cleanup(func() { channelMonitorCleanupContinuationScheduler = originalScheduler })

	var scheduledDelay time.Duration
	channelMonitorCleanupContinuationScheduler = func(delay time.Duration, _ func()) {
		scheduledDelay = delay
	}
	scheduleChannelMonitorCleanupContinuation()

	assert.Equal(t, 45*time.Second, scheduledDelay)
}

func TestChannelMonitorCleanupContinuationDoesNotEnqueueAfterDisable(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	require.NoError(t, db.Create(&[]model.Option{
		{Key: channelMonitorCleanupEnabledOption, Value: "true"},
		{Key: channelMonitorCleanupContinuationSecondsOption, Value: "60"},
	}).Error)
	originalScheduler := channelMonitorCleanupContinuationScheduler
	t.Cleanup(func() { channelMonitorCleanupContinuationScheduler = originalScheduler })

	var continuation func()
	channelMonitorCleanupContinuationScheduler = func(_ time.Duration, callback func()) {
		continuation = callback
	}
	scheduleChannelMonitorCleanupContinuation()
	require.NotNil(t, continuation)
	require.NoError(t, db.Model(&model.Option{}).
		Where("key = ?", channelMonitorCleanupEnabledOption).
		Update("value", "false").Error)

	continuation()

	activeTask, err := model.GetActiveSystemTask(channelMonitorCostRetentionTaskType)
	require.NoError(t, err)
	assert.Nil(t, activeTask)
}

func TestChannelMonitorRetentionHandlerKeepsUsageLogsAndHonorsIndependentAuditStore(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.ChannelMonitorEventOutbox{}, &model.ChannelMonitorRequestStatsDay{}, &model.ChannelMonitorDailyCostDetail{}, &model.QuotaData{}))
	logDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := logDB.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	model.LOG_DB = logDB
	require.NoError(t, logDB.AutoMigrate(&model.AuditLog{}, &model.Log{}))
	require.NoError(t, logDB.Create(&model.Log{CreatedAt: 1}).Error)
	require.NoError(t, logDB.Create(&model.AuditLog{EventId: "audit", CreatedAt: 1}).Error)
	require.NoError(t, db.Create(&model.AuditLog{EventId: "main", CreatedAt: 1}).Error)
	require.NoError(t, db.Create(&model.ChannelMonitorEventOutbox{EventId: "processed", ProcessedAt: 1}).Error)
	require.NoError(t, db.Create(&model.ChannelMonitorRequestStatsDay{DayStart: 1, Status: "completed"}).Error)
	require.NoError(t, db.Create(&model.ChannelMonitorDailyCostDetail{DayStart: 1}).Error)
	require.NoError(t, db.Create(&model.QuotaData{CreatedAt: 1}).Error)
	run := func() channelMonitorCostRetentionTaskResult {
		t.Helper()
		task, err := model.CreateSystemTask(channelMonitorCostRetentionTaskType, nil, nil)
		require.NoError(t, err)
		const owner = "history-retention"
		claimed, ok, err := model.ClaimSystemTask(task.ID, channelMonitorCostRetentionTaskType, owner, common.GetTimestamp()+60)
		require.NoError(t, err)
		require.True(t, ok)
		(channelMonitorCostRetentionTaskHandler{}).Run(t.Context(), claimed, owner)
		stored, err := model.GetSystemTaskByTaskID(task.TaskID)
		require.NoError(t, err)
		require.Equal(t, model.SystemTaskStatusSucceeded, stored.Status, stored.Error)
		var result channelMonitorCostRetentionTaskResult
		require.NoError(t, common.UnmarshalJsonStr(stored.Result, &result))
		return result
	}
	result := run()
	assert.EqualValues(t, 1, result.EventOutboxRowsDeleted)
	assert.EqualValues(t, 1, result.RequestStatsDayRowsDeleted)
	assert.EqualValues(t, 1, result.DailyCostDetailRowsDeleted)
	assert.EqualValues(t, 1, result.QuotaDataRowsDeleted)
	assert.Zero(t, result.AuditLogRowsDeleted)
	require.NoError(t, db.Create(&model.Option{Key: model.AuditLogRetention.Key, Value: "90"}).Error)
	assert.EqualValues(t, 1, run().AuditLogRowsDeleted)
	var count int64
	require.NoError(t, logDB.Model(&model.Log{}).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	require.NoError(t, db.Model(&model.AuditLog{}).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	require.NoError(t, logDB.Model(&model.AuditLog{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestChannelMonitorRetentionRejectsExpiredBackfillAndMalformedDeletionPolicy(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	ctx, recorder := newChannelMonitorControllerContext(t, http.MethodPost, "/api/channel_monitor/analytics/backfill?batch_id=old&from=2001-01-01&to=2001-01-02", nil)
	RunChannelMonitorAnalyticsBackfill(ctx)
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "早于日成本保留范围")
	require.NoError(t, db.Create(&[]model.Option{
		{Key: model.AuditLogRetention.Key, Value: "1"},
		{Key: model.CostEventRetention.Key, Value: "oops"},
	}).Error)
	_, err := loadChannelMonitorRetentionSettings(t.Context())
	require.Error(t, err)
	_, err = model.CostEventRetention.LoadDays(t.Context())
	require.Error(t, err)
}
