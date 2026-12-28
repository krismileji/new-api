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

import { describe, expect, test } from 'vitest'

import {
  createChannelMonitorSmartSchedulePolicySchema,
  createFixedOrderEditSchema,
  type ChannelMonitorSmartSchedulePolicyFormValues,
} from '../schema'
import {
  CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE,
  channelMonitorSmartScheduleGroupPoliciesToApi,
  channelMonitorSmartScheduleGroupPoliciesToForm,
  createChannelMonitorSmartScheduleGroupPolicy,
} from '../smart-schedule-group-policy'

test('missing protection thresholds use new policy defaults without overriding explicit values', () => {
  const schema = createChannelMonitorSmartSchedulePolicySchema()
  const policy = {
    ...CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE,
    burstFailureThresholdPercent: undefined,
    consecutiveFailureThreshold: undefined,
    fastFailureSameChannelRetryCount: undefined,
  }
  expect(schema.parse(policy)).toMatchObject({
    burstFailureThresholdPercent: 10,
    consecutiveFailureThreshold: 5,
    fastFailureSameChannelRetryCount: 3,
  })
  const explicit = {
    burstFailureThresholdPercent: 3,
    consecutiveFailureThreshold: 2,
    fastFailureSameChannelRetryCount: 0,
  }
  expect(schema.parse({ ...policy, ...explicit })).toMatchObject(explicit)
})

const defaultPolicy: ChannelMonitorSmartSchedulePolicyFormValues = {
  strategy: 'smart',
  stabilityEnabled: true,
  immediateEjectionEnabled: true,
  stabilityWindowMinutes: 15,
  jitterEnabled: true,
  jitterTolerancePercent: 5,
  jitterSlowThresholdSeconds: 10,
  scoring: {
    stabilityPercent: 50,
    primaryTrafficPercent: 90,
    primarySwitchThresholdPercent: 3,
    smart: {
      costRatioPercent: 40,
      firstTokenPercent: 40,
      tpsPercent: 20,
    },
    ratio: {
      costRatioPercent: 70,
      firstTokenPercent: 20,
      tpsPercent: 10,
    },
  },
  applyMode: 'weight',
  models: ['model-a'],
  modelOrder: ['model-c', 'model-a'],
  minSamples: 5,
  recoveryStabilityScore: 95,
  fastFailurePenaltyPercent: 40,
  fastFailureSeconds: 1,
  fastFailureSameChannelRetryCount: 2,
  fastFailureSameChannelRetryDelayMs: 750,
  slowFailureSameChannelRetryCount: 0,
  slowFailureSameChannelRetryDelayMs: 1_000,
  slowFailureRetryStatusCodes: '502,503',
  slowFailureRetryMaxSeconds: 120,
  slowFailureSeconds: 10,
  burstFailureWindowMinutes: 1,
  burstFailureWindowRequests: 100,
  burstFailureThresholdPercent: 3,
  consecutiveFailureThreshold: 2,
  recoverySuccessThreshold: 2,
  cooldownMinutes: 30,
  sampleMode: 'probe',
  samplingOrder: 'ratio',
  explorationTrafficPercent: 3,
  explorationMaxPromptKTokens: 50,
  stabilityReleaseMaxPromptKTokens: 0,
  probeIntervalMinutes: 15,
  degradedProbeEnabled: false,
  adaptiveSamplingEnabled: false,
  adaptiveSamplingBasePercent: 3,
  adaptiveSamplingMaxPercent: 30,
  adaptiveSamplingErrorWarningPercent: 5,
  adaptiveSamplingErrorCriticalPercent: 15,
  adaptiveSamplingFirstTokenWarningSeconds: 5,
  adaptiveSamplingFirstTokenCriticalSeconds: 10,
  adaptiveSamplingWindowMinutes: 10,
  adaptiveSamplingWindowRequests: 100,
  adaptiveSamplingFirstTokenWarningRequestPercent: 10,
  adaptiveSamplingRecoverRequestPercent: 95,
  adaptiveSamplingSwitchConfirmRequestPercent: 95,
  adaptiveSamplingMinComparableChannels: 2,
}

describe('smart schedule group policy', () => {
  test('达到模型独立配置上限时仅阻止新增，仍能编辑和恢复继承', () => {
    const [policy] = channelMonitorSmartScheduleGroupPoliciesToApi([
      createChannelMonitorSmartScheduleGroupPolicy('vip', {
        ...defaultPolicy,
        models: [],
      }),
    ])
    policy.model_fixed_orders = Object.fromEntries(
      Array.from({ length: 100 }, (_, i) => [`model-${i}`, { mode: 'auto' }])
    )
    const schema = createFixedOrderEditSchema(policy)
    const draft = {
      modelOrder: { mode: 'manual', channel_ids: [5] },
      confirmed: false,
      scope: 'model-100',
    }
    expect(schema.safeParse(draft).success).toBe(false)
    expect(schema.safeParse({ ...draft, scope: 'model-0' }).success).toBe(true)
    expect(
      schema.safeParse({ scope: 'model-0', confirmed: false }).success
    ).toBe(true)
  })

  test('分组默认草稿未完成时可单独保存有效模型，切到分组后仍须补全名单', () => {
    const [policy] = channelMonitorSmartScheduleGroupPoliciesToApi([
      createChannelMonitorSmartScheduleGroupPolicy('vip', defaultPolicy),
    ])
    const schema = createFixedOrderEditSchema(policy)
    const draft = {
      modelOrder: { mode: 'manual', channel_ids: [5] },
      groupOrder: { mode: 'manual', channel_ids: [] },
      confirmed: false,
    }
    expect(schema.safeParse({ ...draft, scope: 'model-a' }).success).toBe(true)
    expect(schema.safeParse({ ...draft, scope: '' }).success).toBe(false)
  })

  test('validates failover settings without weakening either protection switch', () => {
    const schema = createChannelMonitorSmartSchedulePolicySchema()
    const order = { mode: 'manual', channel_ids: [7, 11] }
    const policy = {
      ...defaultPolicy,
      fixedOrders: [{ model: 'model-a', order }],
    }
    expect(schema.parse(policy).fixedOrders).toEqual(policy.fixedOrders)
    expect(
      schema.safeParse({ ...policy, stabilityEnabled: false }).success
    ).toBe(false)
    expect(
      schema.safeParse({ ...policy, immediateEjectionEnabled: false }).success
    ).toBe(false)
    expect(schema.safeParse({ ...policy, models: ['model-b'] }).success).toBe(
      false
    )
    for (const invalid of [
      { channel_ids: [] },
      { channel_ids: [7, 7] },
      { channel_ids: [-1] },
    ]) {
      expect(
        schema.safeParse({
          ...policy,
          fixedOrders: [{ model: '', order: { ...order, ...invalid } }],
        }).success
      ).toBe(false)
    }
  })
  test('preserves the independent ejection switch across API mapping and defaults legacy policies to enabled', () => {
    const policies = channelMonitorSmartScheduleGroupPoliciesToApi([
      createChannelMonitorSmartScheduleGroupPolicy('vip', {
        ...defaultPolicy,
        immediateEjectionEnabled: false,
      }),
    ])
    expect(policies[0].immediate_ejection_enabled).toBe(false)
    expect(
      channelMonitorSmartScheduleGroupPoliciesToForm(policies)[0]
    ).toMatchObject({
      stabilityEnabled: true,
      immediateEjectionEnabled: false,
    })
    delete policies[0].immediate_ejection_enabled
    expect(
      channelMonitorSmartScheduleGroupPoliciesToForm(policies)[0]
        .immediateEjectionEnabled
    ).toBe(true)
  })

  test('creates a complete independent policy', () => {
    assert.deepEqual(
      createChannelMonitorSmartScheduleGroupPolicy('vip', defaultPolicy),
      {
        group: 'vip',
        ...defaultPolicy,
      }
    )

    assert.deepEqual(
      createChannelMonitorSmartScheduleGroupPolicy('standard', {
        ...defaultPolicy,
        strategy: 'ratio',
        stabilityEnabled: false,
        models: [],
      }),
      {
        group: 'standard',
        ...defaultPolicy,
        strategy: 'ratio',
        stabilityEnabled: false,
        models: [],
      }
    )
  })

  test('restores the selected model sequence when no explicit model order was saved', () => {
    const apiPolicy = channelMonitorSmartScheduleGroupPoliciesToApi([
      createChannelMonitorSmartScheduleGroupPolicy('vip', {
        ...defaultPolicy,
        models: ['model-beta', 'model-alpha'],
        modelOrder: [],
      }),
    ])[0]
    assert.ok(apiPolicy)

    const formPolicy = channelMonitorSmartScheduleGroupPoliciesToForm([
      apiPolicy,
    ])[0]

    assert.deepEqual(formPolicy?.modelOrder, ['model-beta', 'model-alpha'])
  })

  test('preserves a complete independent policy across API mapping', () => {
    const formPolicies = channelMonitorSmartScheduleGroupPoliciesToForm([
      {
        group: 'vip',
        strategy: defaultPolicy.strategy,
        stability_enabled: false,
        stability_window_minutes: defaultPolicy.stabilityWindowMinutes,
        jitter_enabled: defaultPolicy.jitterEnabled,
        jitter_tolerance_percent: defaultPolicy.jitterTolerancePercent,
        jitter_slow_threshold_seconds: defaultPolicy.jitterSlowThresholdSeconds,
        scoring: {
          stability_percent: defaultPolicy.scoring.stabilityPercent,
          primary_traffic_percent: defaultPolicy.scoring.primaryTrafficPercent,
          primary_switch_threshold_percent:
            defaultPolicy.scoring.primarySwitchThresholdPercent,
          smart: {
            cost_ratio_percent: defaultPolicy.scoring.smart.costRatioPercent,
            first_token_percent: defaultPolicy.scoring.smart.firstTokenPercent,
            tps_percent: defaultPolicy.scoring.smart.tpsPercent,
          },
          ratio: {
            cost_ratio_percent: defaultPolicy.scoring.ratio.costRatioPercent,
            first_token_percent: defaultPolicy.scoring.ratio.firstTokenPercent,
            tps_percent: defaultPolicy.scoring.ratio.tpsPercent,
          },
        },
        apply_mode: defaultPolicy.applyMode,
        models: [],
        model_order: ['model-c', 'model-a'],
        min_samples: defaultPolicy.minSamples,
        recovery_stability_score: defaultPolicy.recoveryStabilityScore,
        fast_failure_penalty_percent: defaultPolicy.fastFailurePenaltyPercent,
        fast_failure_seconds: defaultPolicy.fastFailureSeconds,
        fast_failure_same_channel_retry_count:
          defaultPolicy.fastFailureSameChannelRetryCount,
        slow_failure_seconds: defaultPolicy.slowFailureSeconds,
        burst_failure_window_minutes: defaultPolicy.burstFailureWindowMinutes,
        burst_failure_window_requests: defaultPolicy.burstFailureWindowRequests,
        burst_failure_threshold_percent:
          defaultPolicy.burstFailureThresholdPercent,
        consecutive_failure_threshold:
          defaultPolicy.consecutiveFailureThreshold,
        recovery_success_threshold: defaultPolicy.recoverySuccessThreshold,
        cooldown_minutes: defaultPolicy.cooldownMinutes,
        sample_mode: defaultPolicy.sampleMode,
        sampling_order: defaultPolicy.samplingOrder,
        exploration_traffic_percent: defaultPolicy.explorationTrafficPercent,
        exploration_max_prompt_tokens: 50_000,
        stability_release_max_prompt_tokens: 0,
        probe_interval_minutes: defaultPolicy.probeIntervalMinutes,
        adaptive_sampling_enabled: defaultPolicy.adaptiveSamplingEnabled,
        adaptive_sampling_base_percent:
          defaultPolicy.adaptiveSamplingBasePercent,
        adaptive_sampling_max_percent: defaultPolicy.adaptiveSamplingMaxPercent,
        adaptive_sampling_error_warning_percent:
          defaultPolicy.adaptiveSamplingErrorWarningPercent,
        adaptive_sampling_error_critical_percent:
          defaultPolicy.adaptiveSamplingErrorCriticalPercent,
        adaptive_sampling_first_token_warning_seconds:
          defaultPolicy.adaptiveSamplingFirstTokenWarningSeconds,
        adaptive_sampling_first_token_critical_seconds:
          defaultPolicy.adaptiveSamplingFirstTokenCriticalSeconds,
        adaptive_sampling_window_minutes:
          defaultPolicy.adaptiveSamplingWindowMinutes,
        adaptive_sampling_window_requests:
          defaultPolicy.adaptiveSamplingWindowRequests,
        adaptive_sampling_first_token_warning_request_percent:
          defaultPolicy.adaptiveSamplingFirstTokenWarningRequestPercent,
        adaptive_sampling_recover_request_percent:
          defaultPolicy.adaptiveSamplingRecoverRequestPercent,
        adaptive_sampling_switch_confirm_request_percent:
          defaultPolicy.adaptiveSamplingSwitchConfirmRequestPercent,
        adaptive_sampling_min_comparable_channels:
          defaultPolicy.adaptiveSamplingMinComparableChannels,
      },
    ])
    const apiPolicies =
      channelMonitorSmartScheduleGroupPoliciesToApi(formPolicies)

    assert.equal(formPolicies[0]?.stabilityEnabled, false)
    assert.equal(formPolicies[0]?.stabilityWindowMinutes, 15)
    assert.equal(formPolicies[0]?.degradedProbeEnabled, true)
    assert.deepEqual(formPolicies[0]?.models, [])
    assert.deepEqual(formPolicies[0]?.modelOrder, ['model-c', 'model-a'])
    assert.equal(apiPolicies[0]?.strategy, 'smart')
    assert.equal(apiPolicies[0]?.stability_enabled, false)
    assert.equal(apiPolicies[0]?.stability_window_minutes, 15)
    assert.equal(apiPolicies[0]?.degraded_probe_enabled, true)
    assert.deepEqual(apiPolicies[0]?.model_order, ['model-c', 'model-a'])
    assert.equal(formPolicies[0]?.jitterEnabled, true)
    assert.equal(formPolicies[0]?.jitterTolerancePercent, 5)
    assert.equal(formPolicies[0]?.jitterSlowThresholdSeconds, 10)
    assert.equal(apiPolicies[0]?.jitter_enabled, true)
    assert.equal(apiPolicies[0]?.jitter_tolerance_percent, 5)
    assert.equal(
      Object.hasOwn(apiPolicies[0] ?? {}, 'jitter_threshold_multiplier'),
      false
    )
    assert.equal(apiPolicies[0]?.jitter_slow_threshold_seconds, 10)
    assert.equal(
      Object.hasOwn(apiPolicies[0] ?? {}, 'jitter_absolute_tolerance_seconds'),
      false
    )
    assert.equal(apiPolicies[0]?.scoring.primary_traffic_percent, 90)
    assert.equal(apiPolicies[0]?.scoring.primary_switch_threshold_percent, 3)
    assert.deepEqual(apiPolicies[0]?.models, [])
    assert.equal(apiPolicies[0]?.min_samples, 5)
    assert.equal(apiPolicies[0]?.recovery_stability_score, 95)
    assert.equal(apiPolicies[0]?.fast_failure_penalty_percent, 40)
    assert.equal(apiPolicies[0]?.fast_failure_seconds, 1)
    assert.equal(apiPolicies[0]?.fast_failure_same_channel_retry_count, 2)
    expect(formPolicies[0]).toMatchObject({
      slowFailureSameChannelRetryCount: 0,
      slowFailureSameChannelRetryDelayMs: 1_000,
      slowFailureRetryStatusCodes: '502,503',
      slowFailureRetryMaxSeconds: 120,
    })
    assert.equal(formPolicies[0]?.fastFailureSameChannelRetryDelayMs, 1_000)
    assert.equal(
      apiPolicies[0]?.fast_failure_same_channel_retry_delay_ms,
      1_000
    )
    assert.equal(apiPolicies[0]?.slow_failure_seconds, 10)
    assert.equal(apiPolicies[0]?.burst_failure_window_minutes, 1)
    assert.equal(apiPolicies[0]?.burst_failure_window_requests, 100)
    assert.equal(apiPolicies[0]?.burst_failure_threshold_percent, 3)
    assert.equal(apiPolicies[0]?.consecutive_failure_threshold, 2)
    assert.equal(apiPolicies[0]?.recovery_success_threshold, 2)
    assert.equal(apiPolicies[0]?.sample_mode, 'probe')
    assert.equal(apiPolicies[0]?.sampling_order, 'ratio')
    assert.equal(apiPolicies[0]?.exploration_traffic_percent, 3)
    assert.equal(formPolicies[0]?.explorationMaxPromptKTokens, 50)
    assert.equal(formPolicies[0]?.stabilityReleaseMaxPromptKTokens, 0)
    assert.equal(apiPolicies[0]?.exploration_max_prompt_tokens, 50_000)
    assert.equal(apiPolicies[0]?.stability_release_max_prompt_tokens, 0)
    assert.equal(apiPolicies[0]?.probe_interval_minutes, 15)
    for (const removedField of [
      'priority_sampling_enabled',
      'priority_sampling_interval_minutes',
      'priority_sampling_base_percent',
      'priority_sampling_decay_percent',
      'priority_sampling_min_percent',
      'adaptive_sampling_enter_request_percent',
      'burst_failure_window_seconds',
      'burst_failure_threshold',
      'adaptive_sampling_window_seconds',
    ]) {
      assert.equal(Object.hasOwn(apiPolicies[0] ?? {}, removedField), false)
    }
    assert.equal(
      apiPolicies[0]?.adaptive_sampling_first_token_warning_request_percent,
      10
    )

    const currentApiPolicy = apiPolicies[0]
    assert.ok(currentApiPolicy)
    const legacyApiPolicy = {
      ...currentApiPolicy,
      degraded_probe_enabled: false,
      burst_failure_window_seconds: 45,
      burst_failure_threshold: 6,
      adaptive_sampling_window_seconds: 601,
    }
    delete legacyApiPolicy.burst_failure_window_minutes
    delete legacyApiPolicy.burst_failure_window_requests
    delete legacyApiPolicy.burst_failure_threshold_percent
    delete legacyApiPolicy.adaptive_sampling_window_minutes
    delete legacyApiPolicy.adaptive_sampling_window_requests

    const [legacyFormPolicy] = channelMonitorSmartScheduleGroupPoliciesToForm([
      legacyApiPolicy,
    ])
    assert.equal(legacyFormPolicy?.degradedProbeEnabled, false)
    assert.equal(legacyFormPolicy?.burstFailureWindowMinutes, 1)
    assert.equal(legacyFormPolicy?.burstFailureWindowRequests, 100)
    assert.equal(legacyFormPolicy?.burstFailureThresholdPercent, 6)
    assert.equal(legacyFormPolicy?.adaptiveSamplingWindowMinutes, 11)
    assert.equal(legacyFormPolicy?.adaptiveSamplingWindowRequests, 100)
  })

  test('uses a complete editor template without creating a runtime policy', () => {
    const [apiPolicy] = channelMonitorSmartScheduleGroupPoliciesToApi([
      createChannelMonitorSmartScheduleGroupPolicy(
        'vip',
        CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE
      ),
    ])
    assert.equal(apiPolicy?.adaptive_sampling_base_percent, 10)
    assert.equal(apiPolicy?.fast_failure_penalty_percent, 20)
    assert.equal(apiPolicy?.degraded_probe_enabled, true)

    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.strategy,
      'smart'
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.applyMode,
      'priority_weight'
    )
    assert.deepEqual(CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.models, [])
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.sampleMode,
      'off'
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.samplingOrder,
      'priority_weight'
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.recoveryStabilityScore,
      95
    )
    assert.equal(CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.minSamples, 3)
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.jitterEnabled,
      true
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.stabilityWindowMinutes,
      5
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.jitterTolerancePercent,
      5
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.jitterSlowThresholdSeconds,
      10
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.scoring
        .primaryTrafficPercent,
      90
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.scoring
        .primarySwitchThresholdPercent,
      10
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.fastFailureSeconds,
      3
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.fastFailureSameChannelRetryCount,
      3
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.fastFailureSameChannelRetryDelayMs,
      1_000
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.slowFailureSeconds,
      10
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.burstFailureWindowMinutes,
      1
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.burstFailureWindowRequests,
      100
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.consecutiveFailureThreshold,
      5
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.burstFailureThresholdPercent,
      10
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.recoverySuccessThreshold,
      2
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.explorationTrafficPercent,
      3
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.explorationMaxPromptKTokens,
      50
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.stabilityReleaseMaxPromptKTokens,
      50
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.probeIntervalMinutes,
      1
    )
    assert.equal(
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.adaptiveSamplingFirstTokenWarningRequestPercent,
      10
    )
  })
})

test('context correction defaults, overrides and cloning survive policy round trips', () => {
  const policy = createChannelMonitorSmartScheduleGroupPolicy(
    'vip',
    CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE
  )
  expect(policy.firstTokenContext).toEqual({
    enabled: true,
    baseTokens: 20000,
    secondsPer10KTokens: 0.5,
    maxExtraSeconds: 30,
  })
  if (!policy.firstTokenContext) {
    throw new Error('Missing context correction configuration')
  }
  policy.firstTokenContext.baseTokens = 16000
  policy.firstTokenContext.enabled = false
  expect(
    CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.firstTokenContext?.baseTokens
  ).toBe(20000)
  const api = channelMonitorSmartScheduleGroupPoliciesToApi([policy])
  expect(api[0].first_token_context).toEqual({
    enabled: false,
    base_tokens: 16000,
    seconds_per_10k_tokens: 0.5,
    max_extra_seconds: 30,
  })
  expect(
    channelMonitorSmartScheduleGroupPoliciesToForm(api)[0].firstTokenContext
  ).toEqual(policy.firstTokenContext)
  delete api[0].first_token_context
  expect(
    channelMonitorSmartScheduleGroupPoliciesToForm(api)[0].firstTokenContext
      ?.enabled
  ).toBe(true)
})
