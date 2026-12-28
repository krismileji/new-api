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
import { describe, expect, test } from 'vitest'

import { createChannelMonitorSmartSchedulePolicySchema } from '../schema'
import {
  CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE,
  channelMonitorSmartScheduleGroupPoliciesToApi,
  channelMonitorSmartScheduleGroupPoliciesToForm,
  createChannelMonitorSmartScheduleGroupPolicy,
} from '../smart-schedule-group-policy'

describe('fast failure retry policy', () => {
  test.each([
    { stabilityEnabled: true, seconds: 2.5, count: 2, delay: 750 },
    { stabilityEnabled: false, seconds: 2.5, count: 2, delay: 750 },
    { stabilityEnabled: false, seconds: 1, count: 0, delay: 0 },
    { stabilityEnabled: false, seconds: 59.9, count: 10, delay: 60_000 },
  ])(
    'preserves retry settings in the API payload with stability=$stabilityEnabled, threshold=$seconds, count=$count, delay=$delay',
    ({ stabilityEnabled, seconds, count, delay }) => {
      const policy = createChannelMonitorSmartSchedulePolicySchema().parse({
        ...CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE,
        stabilityEnabled,
        fastFailureSeconds: seconds,
        fastFailureSameChannelRetryCount: count,
        fastFailureSameChannelRetryDelayMs: delay,
      })
      const [payload] = channelMonitorSmartScheduleGroupPoliciesToApi([
        { ...policy, group: 'vip' },
      ])

      expect(payload).toMatchObject({
        stability_enabled: stabilityEnabled,
        fast_failure_seconds: seconds,
        fast_failure_same_channel_retry_count: count,
        fast_failure_same_channel_retry_delay_ms: delay,
      })
      expect(payload.slow_failure_seconds).toBeGreaterThan(seconds)
      expect(payload.slow_failure_seconds).toBeLessThanOrEqual(60)
    }
  )

  test.each([
    ['fastFailureSeconds', ''],
    ['fastFailureSeconds', 0],
    ['fastFailureSeconds', 60],
    ['fastFailureSameChannelRetryCount', ''],
    ['fastFailureSameChannelRetryCount', -1],
    ['fastFailureSameChannelRetryCount', 1.5],
    ['fastFailureSameChannelRetryCount', 11],
    ['fastFailureSameChannelRetryDelayMs', ''],
    ['fastFailureSameChannelRetryDelayMs', -1],
    ['fastFailureSameChannelRetryDelayMs', 0.5],
    ['fastFailureSameChannelRetryDelayMs', 60_001],
  ])(
    'rejects invalid %s=%s even when stability protection is disabled',
    (field, value) => {
      const result = createChannelMonitorSmartSchedulePolicySchema().safeParse({
        ...CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE,
        stabilityEnabled: false,
        [field]: value,
      })

      expect(result.success).toBe(false)
      if (result.success) return
      expect(result.error.issues).toEqual(
        expect.arrayContaining([expect.objectContaining({ path: [field] })])
      )
    }
  )
})

describe('原渠道慢失败重试', () => {
  const policy = {
    ...CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE,
    stabilityEnabled: false,
    fastFailureSeconds: 2.5,
    fastFailureSameChannelRetryCount: 0,
    slowFailureSameChannelRetryCount: 1,
    slowFailureSameChannelRetryDelayMs: 500,
    slowFailureRetryMaxSeconds: 4,
    slowFailureRetryStatusCodes: '502,503',
  }
  const schema = createChannelMonitorSmartSchedulePolicySchema()

  test('关闭快速重试和稳定性保护后，慢失败设置仍按数值状态码保存并可重新编辑', () => {
    const draft = schema.parse({
      ...policy,
      slowFailureRetryStatusCodes: ' 500 ， 502, 524, 599 ',
      slowFailureSameChannelRetryCount: 10,
      slowFailureSameChannelRetryDelayMs: 60_000,
      slowFailureRetryMaxSeconds: 600,
    })
    const [saved] = channelMonitorSmartScheduleGroupPoliciesToApi([
      createChannelMonitorSmartScheduleGroupPolicy('vip', draft),
    ])
    expect(saved).toMatchObject({
      fast_failure_seconds: 2.5,
      fast_failure_same_channel_retry_count: 0,
      slow_failure_same_channel_retry_count: 10,
      slow_failure_same_channel_retry_delay_ms: 60_000,
      slow_failure_retry_max_seconds: 600,
      slow_failure_retry_status_codes: [500, 502, 524, 599],
    })
    const [reopened] = channelMonitorSmartScheduleGroupPoliciesToForm([saved])
    expect(reopened).toMatchObject({
      slowFailureSameChannelRetryCount: 10,
      slowFailureSameChannelRetryDelayMs: 60_000,
      slowFailureRetryMaxSeconds: 600,
      slowFailureRetryStatusCodes: '500,502,524,599',
    })
  })

  test.each([
    ['slowFailureSameChannelRetryCount', ''],
    ['slowFailureSameChannelRetryCount', -1],
    ['slowFailureSameChannelRetryCount', 1.5],
    ['slowFailureSameChannelRetryCount', 11],
    ['slowFailureSameChannelRetryDelayMs', ''],
    ['slowFailureSameChannelRetryDelayMs', -1],
    ['slowFailureSameChannelRetryDelayMs', 0.5],
    ['slowFailureSameChannelRetryDelayMs', 60_001],
    ['slowFailureRetryMaxSeconds', ''],
    ['slowFailureRetryMaxSeconds', 0],
    ['slowFailureRetryMaxSeconds', 3],
    ['slowFailureRetryMaxSeconds', 4.5],
    ['slowFailureRetryMaxSeconds', 601],
    ['slowFailureRetryStatusCodes', ''],
    ['slowFailureRetryStatusCodes', '502, 502'],
    ['slowFailureRetryStatusCodes', '502,504'],
    ['slowFailureRetryStatusCodes', '499'],
    ['slowFailureRetryStatusCodes', '600'],
    ['slowFailureRetryStatusCodes', '502.5'],
    ['slowFailureRetryStatusCodes', '5e2'],
    ['slowFailureRetryStatusCodes', '502,,503'],
    ['slowFailureRetryStatusCodes', '500-503'],
  ])('启用时拒绝无效的 %s=%s 并标注对应字段', (field, value) => {
    const result = schema.safeParse({ ...policy, [field]: value })
    expect(result.error?.issues[0].path).toEqual([field])
  })

  test('总时限仅比界限和延迟之和多一毫秒时可保存，保留零间隔和独立慢失败评分界限', () => {
    const draft = schema.parse({
      ...policy,
      stabilityEnabled: true,
      fastFailureSeconds: 0.999,
      slowFailureSameChannelRetryDelayMs: 0,
      slowFailureRetryMaxSeconds: 1,
      slowFailureSeconds: 12,
    })
    expect(
      channelMonitorSmartScheduleGroupPoliciesToApi([
        { ...draft, group: 'vip' },
      ])[0]
    ).toMatchObject({
      slow_failure_retry_max_seconds: 1,
      slow_failure_same_channel_retry_delay_ms: 0,
      slow_failure_seconds: 12,
    })
  })

  test('关闭慢失败重试后保留有效设置，无效的隐藏草稿恢复为默认值', () => {
    const disabled = {
      ...policy,
      slowFailureSameChannelRetryCount: 0,
      slowFailureRetryMaxSeconds: 1,
      slowFailureRetryStatusCodes: '500',
    }
    expect(schema.parse(disabled)).toMatchObject(disabled)
    expect(
      schema.parse({
        ...disabled,
        slowFailureRetryMaxSeconds: '',
        slowFailureRetryStatusCodes: '504',
        slowFailureSameChannelRetryDelayMs: '',
      })
    ).toMatchObject({
      slowFailureSameChannelRetryCount: 0,
      slowFailureSameChannelRetryDelayMs: 1_000,
      slowFailureRetryStatusCodes: '502,503',
      slowFailureRetryMaxSeconds: 120,
    })
  })

  test('两个重试均关闭后，清空的快速重试间隔不阻塞保存，显式空列表仍为空', () => {
    const draft = schema.parse({
      ...policy,
      fastFailureSameChannelRetryCount: '0.0',
      fastFailureSameChannelRetryDelayMs: '',
      slowFailureSameChannelRetryCount: 0,
      slowFailureRetryStatusCodes: '',
    })
    const saved = channelMonitorSmartScheduleGroupPoliciesToApi([
      { ...draft, group: 'vip' },
    ])
    expect(saved[0]).toMatchObject({
      fast_failure_same_channel_retry_count: 0,
      fast_failure_same_channel_retry_delay_ms: 1_000,
      slow_failure_same_channel_retry_count: 0,
      slow_failure_retry_status_codes: [],
    })
    expect(
      channelMonitorSmartScheduleGroupPoliciesToForm(saved)[0]
    ).toMatchObject({
      slowFailureRetryStatusCodes: '',
    })
  })
})
