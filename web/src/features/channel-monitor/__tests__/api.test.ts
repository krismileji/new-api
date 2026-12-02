/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import assert from 'node:assert/strict'

import type { AxiosAdapter, AxiosRequestConfig } from 'axios'
import { test } from 'vitest'

import { api } from '@/lib/api'

import {
  ChannelMonitorSmartScheduleChannelPrimaryRuleStabilityConfirmationRequiredError,
  ChannelMonitorSmartScheduleStabilityConfirmationRequiredError,
  clearChannelMonitorSmartScheduleRouteExploration,
  clearChannelMonitorSmartScheduleRouteStability,
  getChannelMonitorCostOverview,
  getChannelMonitorSmartScheduleRoutes,
  getChannelMonitorSmartSchedulePrimaryManagement,
  getChannelMonitorTodaySuccess,
  previewChannelMonitorNotificationEmail,
  updateChannelStatusProbeConfig,
  updateChannelMonitorSmartScheduleChannelConfig,
  updateChannelMonitorSmartScheduleGroupPause,
  updateChannelMonitorSmartScheduleRateLimitCooldown,
  updateChannelMonitorSmartScheduleRoutePrimary,
  updateChannelMonitorSmartScheduleChannelPrimaryRule,
  updateChannelMonitorSmartScheduleRouteConfig,
} from '../api'
import { getContextCheck } from '../lib/context-check'

test('keeps input-only context check reports usable during a rolling upgrade', async () => {
  const originalAdapter = api.defaults.adapter
  const inputOnlyRow = {
    channel_id: 7,
    model: 'gpt-4.1',
    protocol: 'chat_completions',
    checked: 3,
    attribution_checks: 0,
    estimate_checks: 3,
    inconclusive: 0,
    attribution_anomalies: 0,
    estimate_anomalies: 2,
    repeated_attribution: false,
    repeated_estimate: false,
    max_difference: 30000,
  }
  const outputRow = {
    output_estimate_checks: 2,
    output_inconclusive: 1,
    output_estimate_anomalies: 1,
    repeated_output_estimate: true,
    max_output_difference: 1500,
  }
  const adapter: AxiosAdapter = async (config) => ({
    data: {
      success: true,
      data: {
        config: {
          enabled: true,
          window_minutes: 5,
          max_checks: 5,
          anomaly_count: 1,
          retention_days: 7,
        },
        rows: [inputOnlyRow, { ...inputOnlyRow, ...outputRow, channel_id: 8 }],
        recent: [],
        instance_dropped: 0,
      },
    },
    status: 200,
    statusText: 'OK',
    headers: {},
    config,
  })
  api.defaults.adapter = adapter

  try {
    const report = await getContextCheck()
    assert.deepEqual(report.rows, [
      {
        ...inputOnlyRow,
        output_estimate_checks: 0,
        output_inconclusive: 0,
        output_estimate_anomalies: 0,
        repeated_output_estimate: false,
        max_output_difference: 0,
      },
      { ...inputOnlyRow, ...outputRow, channel_id: 8 },
    ])
  } finally {
    api.defaults.adapter = originalAdapter
  }
})

test('saves the configured status display window', async () => {
  const originalAdapter = api.defaults.adapter
  let requestConfig: AxiosRequestConfig | undefined
  const adapter: AxiosAdapter = async (config) => {
    requestConfig = config
    return {
      data: {
        success: true,
        message: '',
        data: {
          channel_id: 7,
          display_value: 12,
          display_unit: 'hour',
        },
      },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    await updateChannelStatusProbeConfig({
      channelId: 7,
      enabled: true,
      models: ['gpt-4.1'],
      intervalSeconds: 300,
      displayValue: 12,
      displayUnit: 'hour',
      recordSample: false,
      revision: 2,
    })
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(
    requestConfig?.url,
    '/api/channel_monitor/status/channel/7/config'
  )
  assert.equal(requestConfig?.method, 'put')
  assert.deepEqual(JSON.parse(String(requestConfig?.data)), {
    enabled: true,
    models: ['gpt-4.1'],
    interval_seconds: 300,
    display_value: 12,
    display_unit: 'hour',
    record_sample: false,
    revision: 2,
  })
})

test('previews an email with exactly the selected notification types', async () => {
  const originalAdapter = api.defaults.adapter
  let requestConfig: AxiosRequestConfig | undefined
  const adapter: AxiosAdapter = async (config) => {
    requestConfig = config
    return {
      data: {
        success: true,
        message: '',
        data: {
          subject: '渠道监控：1 个余额预警，1 项更新失败',
          html: '<h3>上游余额预警</h3><h3>定时更新任务失败</h3>',
          notification_types: ['balance_warning', 'task_failed'],
        },
      },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    const response = await previewChannelMonitorNotificationEmail({
      notificationTypes: ['balance_warning', 'task_failed'],
    })
    assert.deepEqual(response.data.notification_types, [
      'balance_warning',
      'task_failed',
    ])
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(
    requestConfig?.url,
    '/api/channel_monitor/settings/email-preview'
  )
  assert.equal(requestConfig?.method, 'post')
  assert.deepEqual(JSON.parse(String(requestConfig?.data)), {
    notification_types: ['balance_warning', 'task_failed'],
  })
})

test('updates all group-model route participation for one channel', async () => {
  const originalAdapter = api.defaults.adapter
  let requestConfig: AxiosRequestConfig | undefined
  const adapter: AxiosAdapter = async (config) => {
    requestConfig = config
    return {
      data: { success: true, message: '', data: { excluded: false } },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    await updateChannelMonitorSmartScheduleChannelConfig({
      channelId: 7,
      excluded: false,
    })
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(
    requestConfig?.url,
    '/api/channel_monitor/channel/7/schedule/routes'
  )
  assert.equal(requestConfig?.method, 'put')
  assert.deepEqual(JSON.parse(String(requestConfig?.data)), {
    excluded: false,
  })
})

test('loads and updates one group-model scheduling route', async () => {
  const originalAdapter = api.defaults.adapter
  const requests: AxiosRequestConfig[] = []
  const adapter: AxiosAdapter = async (config) => {
    requests.push(config)
    return {
      data: { success: true, message: '', data: {} },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    await getChannelMonitorSmartScheduleRoutes()
    await updateChannelMonitorSmartScheduleRouteConfig({
      channelId: 7,
      group: 'vip',
      model: 'model-a',
      excluded: true,
    })
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(requests[0]?.url, '/api/channel_monitor/schedule')
  assert.equal(requests[0]?.method, 'get')
  assert.equal(
    requests[1]?.url,
    '/api/channel_monitor/channel/7/schedule/route'
  )
  assert.equal(requests[1]?.method, 'put')
  assert.deepEqual(JSON.parse(String(requests[1]?.data)), {
    group: 'vip',
    model: 'model-a',
    excluded: true,
  })
})

test('sets one channel group-model route traffic pause duration', async () => {
  const originalAdapter = api.defaults.adapter
  let requestConfig: AxiosRequestConfig | undefined
  const adapter: AxiosAdapter = async (config) => {
    requestConfig = config
    return {
      data: {
        success: true,
        message: '',
        data: {
          channel_id: 7,
          group: 'vip',
          model: 'gpt-4o-mini',
          duration_minutes: 90,
          paused_until: 4_102_444_800,
          affected_routes: 1,
          changed: true,
        },
      },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    const response = await updateChannelMonitorSmartScheduleGroupPause({
      channelId: 7,
      group: 'vip',
      model: 'gpt-4o-mini',
      durationMinutes: 90,
    })
    assert.equal(response.data.affected_routes, 1)
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(
    requestConfig?.url,
    '/api/channel_monitor/channel/7/schedule/route/pause'
  )
  assert.equal(requestConfig?.method, 'put')
  assert.deepEqual(JSON.parse(String(requestConfig?.data)), {
    group: 'vip',
    model: 'gpt-4o-mini',
    duration_minutes: 90,
  })
})

test('updates one route 429 cooldown pause', async () => {
  const originalAdapter = api.defaults.adapter
  let requestConfig: AxiosRequestConfig | undefined
  const adapter: AxiosAdapter = async (config) => {
    requestConfig = config
    return {
      data: {
        success: true,
        message: '',
        data: {
          channel_id: 7,
          group: 'vip',
          model: 'gpt-4o-mini',
          duration_minutes: 45,
          bypass_until: 4_102_444_800,
          changed: true,
        },
      },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    const response = await updateChannelMonitorSmartScheduleRateLimitCooldown({
      channelId: 7,
      group: 'vip',
      model: 'gpt-4o-mini',
      durationMinutes: 45,
    })
    assert.equal(response.data.duration_minutes, 45)
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(
    requestConfig?.url,
    '/api/channel_monitor/channel/7/schedule/route/rate-limit-cooldown'
  )
  assert.equal(requestConfig?.method, 'put')
  assert.deepEqual(JSON.parse(String(requestConfig?.data)), {
    group: 'vip',
    model: 'gpt-4o-mini',
    duration_minutes: 45,
  })
})

test('sets and clears a fixed primary route with its stability option', async () => {
  const originalAdapter = api.defaults.adapter
  const requests: AxiosRequestConfig[] = []
  const adapter: AxiosAdapter = async (config) => {
    requests.push(config)
    return {
      data: {
        success: true,
        message: '',
        data: {
          channel_id: 7,
          group: 'vip',
          model: 'model-a',
          duration_minutes: 0,
          allow_stability_degrade: false,
          manual_primary_until: 0,
          routing_changed: true,
          task: null,
        },
      },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    await updateChannelMonitorSmartScheduleRoutePrimary({
      channelId: 7,
      group: 'vip',
      model: 'model-a',
      durationMinutes: 90,
      allowStabilityDegrade: true,
    })
    await updateChannelMonitorSmartScheduleRoutePrimary({
      channelId: 7,
      group: 'vip',
      model: 'model-a',
      durationMinutes: 0,
      allowStabilityDegrade: false,
    })
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(
    requests[0]?.url,
    '/api/channel_monitor/channel/7/schedule/route/primary'
  )
  assert.deepEqual(JSON.parse(String(requests[0]?.data)), {
    group: 'vip',
    model: 'model-a',
    duration_minutes: 90,
    allow_stability_degrade: true,
  })
  assert.deepEqual(JSON.parse(String(requests[1]?.data)), {
    group: 'vip',
    model: 'model-a',
    duration_minutes: 0,
    allow_stability_degrade: false,
  })
})

test('requires and sends explicit confirmation before overriding stability protection', async () => {
  const originalAdapter = api.defaults.adapter
  const requests: AxiosRequestConfig[] = []
  const adapter: AxiosAdapter = async (config) => {
    requests.push(config)
    const request = JSON.parse(String(config.data)) as {
      confirm_stability_override?: boolean
    }
    return {
      data: request.confirm_stability_override
        ? {
            success: true,
            message: '',
            data: {
              channel_id: 7,
              group: 'vip',
              model: 'model-a',
              duration_minutes: 90,
              allow_stability_degrade: true,
              manual_primary_until: 1_900_000_000,
              stability_protection_cleared: true,
              routing_changed: true,
              task: null,
            },
          }
        : {
            success: false,
            code: 'smart_schedule_route_stability_confirmation_required',
            message: '该路由处于稳定性保护状态，请确认后继续',
            data: null,
          },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  const request = {
    channelId: 7,
    group: 'vip',
    model: 'model-a',
    durationMinutes: 90,
    allowStabilityDegrade: true,
  }
  try {
    await assert.rejects(
      () => updateChannelMonitorSmartScheduleRoutePrimary(request),
      ChannelMonitorSmartScheduleStabilityConfirmationRequiredError
    )
    const response = await updateChannelMonitorSmartScheduleRoutePrimary({
      ...request,
      confirmStabilityOverride: true,
    })
    assert.equal(response.data.stability_protection_cleared, true)
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(requests.length, 2)
  assert.equal(
    JSON.parse(String(requests[0]?.data)).confirm_stability_override,
    undefined
  )
  assert.equal(
    JSON.parse(String(requests[1]?.data)).confirm_stability_override,
    true
  )
})

test('loads fixed-item management and saves or clears a group-scoped channel rule', async () => {
  const originalAdapter = api.defaults.adapter
  const requests: AxiosRequestConfig[] = []
  const adapter: AxiosAdapter = async (config) => {
    requests.push(config)
    return {
      data: {
        success: true,
        message: '',
        data:
          config.method === 'get'
            ? { channel_rules: [], route_primaries: [] }
            : {
                channel_id: 7,
                duration_minutes: config.data
                  ? (
                      JSON.parse(String(config.data)) as {
                        duration_minutes: number | null
                      }
                    ).duration_minutes
                  : null,
                allow_stability_degrade: true,
                manual_primary_until: 1_900_000_000,
                total_routes: 3,
                fixed_routes: 3,
                skipped_routes: 0,
                routing_changed: true,
                task: null,
              },
      },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    const management = await getChannelMonitorSmartSchedulePrimaryManagement()
    assert.deepEqual(management.data, {
      channel_rules: [],
      route_primaries: [],
    })
    await updateChannelMonitorSmartScheduleChannelPrimaryRule({
      channelId: 7,
      group: 'vip',
      durationMinutes: 120,
      allowStabilityDegrade: true,
    })
    await updateChannelMonitorSmartScheduleChannelPrimaryRule({
      channelId: 7,
      group: 'vip',
      durationMinutes: 0,
      allowStabilityDegrade: false,
    })
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(
    requests[0]?.url,
    '/api/channel_monitor/schedule/primary-management'
  )
  assert.equal(
    requests[1]?.url,
    '/api/channel_monitor/channel/7/schedule/primary-rule'
  )
  assert.deepEqual(JSON.parse(String(requests[1]?.data)), {
    group: 'vip',
    duration_minutes: 120,
    allow_stability_degrade: true,
  })
  assert.deepEqual(JSON.parse(String(requests[2]?.data)), {
    group: 'vip',
    duration_minutes: 0,
    allow_stability_degrade: false,
  })
})

test('requires confirmation before a channel fixed rule clears stability protection', async () => {
  const originalAdapter = api.defaults.adapter
  const requests: AxiosRequestConfig[] = []
  const adapter: AxiosAdapter = async (config) => {
    requests.push(config)
    const confirmStabilityOverride = (
      JSON.parse(String(config.data)) as {
        confirm_stability_override?: boolean
      }
    ).confirm_stability_override
    return {
      data: confirmStabilityOverride
        ? {
            success: true,
            message: '',
            data: {
              channel_id: 7,
              group: 'vip',
              duration_minutes: 60,
              allow_stability_degrade: true,
              manual_primary_until: 1_900_000_000,
              total_routes: 3,
              fixed_routes: 3,
              skipped_routes: 0,
              routing_changed: true,
              task: null,
            },
          }
        : {
            success: false,
            code: 'smart_schedule_channel_primary_stability_confirmation_required',
            message: '有模型路由处于稳定性保护中',
            data: null,
          },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  const request = {
    channelId: 7,
    group: 'vip',
    durationMinutes: 60,
    allowStabilityDegrade: true,
  }
  try {
    await assert.rejects(
      () => updateChannelMonitorSmartScheduleChannelPrimaryRule(request),
      ChannelMonitorSmartScheduleChannelPrimaryRuleStabilityConfirmationRequiredError
    )
    const response = await updateChannelMonitorSmartScheduleChannelPrimaryRule({
      ...request,
      confirmStabilityOverride: true,
    })
    assert.equal(response.data.fixed_routes, 3)
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(requests.length, 2)
  assert.deepEqual(JSON.parse(String(requests[0]?.data)), {
    group: 'vip',
    duration_minutes: 60,
    allow_stability_degrade: true,
  })
  assert.deepEqual(JSON.parse(String(requests[1]?.data)), {
    group: 'vip',
    duration_minutes: 60,
    allow_stability_degrade: true,
    confirm_stability_override: true,
  })
})

test('posts manual stability clear for one group-model route', async () => {
  const originalAdapter = api.defaults.adapter
  let requestConfig: AxiosRequestConfig | undefined
  const adapter: AxiosAdapter = async (config) => {
    requestConfig = config
    return {
      data: {
        success: true,
        message: '',
        data: {
          cleared: true,
          previous_state: 'probing',
          priority: 90,
          weight: 35,
        },
      },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    await clearChannelMonitorSmartScheduleRouteStability({
      channelId: 7,
      group: 'vip',
      model: 'model-a',
    })
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(
    requestConfig?.url,
    '/api/channel_monitor/channel/7/schedule/route/stability/clear'
  )
  assert.equal(requestConfig?.method, 'post')
  assert.deepEqual(JSON.parse(String(requestConfig?.data)), {
    group: 'vip',
    model: 'model-a',
  })
})

test('posts manual exploration clear for one group-model route', async () => {
  const originalAdapter = api.defaults.adapter
  let requestConfig: AxiosRequestConfig | undefined
  const adapter: AxiosAdapter = async (config) => {
    requestConfig = config
    return {
      data: {
        success: true,
        message: '',
        data: {
          cleared: true,
          previous_kind: 'insufficient_samples',
          priority: 80,
          weight: 60,
        },
      },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    await clearChannelMonitorSmartScheduleRouteExploration({
      channelId: 7,
      group: 'vip',
      model: 'model-a',
    })
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(
    requestConfig?.url,
    '/api/channel_monitor/channel/7/schedule/route/exploration/clear'
  )
  assert.equal(requestConfig?.method, 'post')
  assert.deepEqual(JSON.parse(String(requestConfig?.data)), {
    group: 'vip',
    model: 'model-a',
  })
})

test('requests only the lightweight cost summary for the monitor dashboard', async () => {
  const originalAdapter = api.defaults.adapter
  let requestConfig: AxiosRequestConfig | undefined
  const adapter: AxiosAdapter = async (config) => {
    requestConfig = config
    return {
      data: { success: true, message: '', data: {} },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    await getChannelMonitorCostOverview(2, undefined, 1, true)
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.deepEqual(requestConfig?.params, {
    days: 2,
    channel_id: undefined,
    page: 1,
    summary_only: true,
    date: undefined,
  })
})

test('requests channel and API Key cost details for the selected Beijing date', async () => {
  const originalAdapter = api.defaults.adapter
  let requestConfig: AxiosRequestConfig | undefined
  const adapter: AxiosAdapter = async (config) => {
    requestConfig = config
    return {
      data: { success: true, message: '', data: {} },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    await getChannelMonitorCostOverview(30, undefined, 2, false, '2026-07-23')
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.deepEqual(requestConfig?.params, {
    days: 30,
    channel_id: undefined,
    page: 2,
    summary_only: undefined,
    date: '2026-07-23',
  })
})

test('requests the Beijing-day success summary for the monitor dashboard', async () => {
  const originalAdapter = api.defaults.adapter
  let requestUrl = ''
  const adapter: AxiosAdapter = async (config) => {
    requestUrl = config.url ?? ''
    return {
      data: { success: true, message: '', data: {} },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    await getChannelMonitorTodaySuccess()
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.equal(requestUrl, '/api/channel_monitor/success/today')
})

test('requests daily success and cache insights for the selected date', async () => {
  const originalAdapter = api.defaults.adapter
  let requestConfig: AxiosRequestConfig | undefined
  const adapter: AxiosAdapter = async (config) => {
    requestConfig = config
    return {
      data: { success: true, message: '', data: {} },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }
  api.defaults.adapter = adapter

  try {
    await getChannelMonitorTodaySuccess({
      days: 30,
      date: '2026-07-23',
    })
  } finally {
    api.defaults.adapter = originalAdapter
  }

  assert.deepEqual(requestConfig?.params, {
    days: 30,
    date: '2026-07-23',
  })
})
