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
import { zodResolver } from '@hookform/resolvers/zod'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useForm, type Resolver } from 'react-hook-form'
import { describe, expect, test, vi } from 'vitest'
import type { ZodType } from 'zod'

import { Form } from '@/components/ui/form'

import {
  createChannelMonitorSmartSchedulePolicySchema,
  type ChannelMonitorSmartSchedulePolicyFormValues,
} from '../../lib/schema'
import { CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE } from '../../lib/smart-schedule-group-policy'
import { ChannelMonitorSmartScheduleGroupPolicyFields } from '../channel-monitor-smart-schedule-group-policy-fields'
import { createSmartScheduleCellRoute } from './smart-schedule-cell-test-data'

const enabledFeatures = {
  sampleMode: 'traffic',
  fastFailureSameChannelRetryCount: 4,
  slowFailureSameChannelRetryCount: 2,
  stabilityEnabled: true,
  immediateEjectionEnabled: true,
  degradedProbeEnabled: true,
  jitterEnabled: true,
  adaptiveSamplingEnabled: true,
} as const

function PolicySectionsForm(props: {
  values?: Partial<ChannelMonitorSmartSchedulePolicyFormValues>
  routes?: ReturnType<typeof createSmartScheduleCellRoute>[]
  onSubmit?: (values: ChannelMonitorSmartSchedulePolicyFormValues) => void
}) {
  const form = useForm<ChannelMonitorSmartSchedulePolicyFormValues>({
    resolver: zodResolver(
      createChannelMonitorSmartSchedulePolicySchema() as unknown as ZodType<
        ChannelMonitorSmartSchedulePolicyFormValues,
        ChannelMonitorSmartSchedulePolicyFormValues
      >
    ) as unknown as Resolver<ChannelMonitorSmartSchedulePolicyFormValues>,
    defaultValues: {
      ...CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE,
      ...enabledFeatures,
      ...props.values,
    },
  })

  return (
    <Form {...form}>
      <form
        noValidate
        onSubmit={form.handleSubmit((values) => props.onSubmit?.(values))}
      >
        <ChannelMonitorSmartScheduleGroupPolicyFields
          form={form}
          group='default'
          routes={props.routes}
          modelOptions={['model-a']}
        />
        <button type='submit'>保存策略</button>
      </form>
    </Form>
  )
}

const sections = [
  {
    title: '样本补充',
    toggle: '启用样本补充',
    field: 'sampleMode',
    off: 'off',
  },
  {
    title: '快速失败重试',
    toggle: '启用快速失败重试',
    field: 'fastFailureSameChannelRetryCount',
    off: 0,
  },
  {
    title: '慢失败重试',
    toggle: '启用慢失败重试',
    field: 'slowFailureSameChannelRetryCount',
    off: 0,
  },
  {
    title: '稳定性保护',
    toggle: '稳定性保护',
    field: 'stabilityEnabled',
    off: false,
  },
  {
    title: '立即摘除',
    toggle: '立即摘除',
    field: 'immediateEjectionEnabled',
    off: false,
  },
  {
    title: '降级期间定时探测',
    toggle: '降级期间定时探测',
    field: 'degradedProbeEnabled',
    off: false,
  },
  {
    title: '成功延迟抖动',
    toggle: '成功延迟抖动',
    field: 'jitterEnabled',
    off: false,
  },
  {
    title: '自适应备援采样',
    toggle: '自适应备援采样',
    field: 'adaptiveSamplingEnabled',
    off: false,
  },
] as const

describe('smart schedule policy sections', () => {
  test('manual order keeps the active pin, groups logical members and retains failback preferences across mode changes', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    render(
      <PolicySectionsForm
        values={{ stabilityEnabled: false, immediateEjectionEnabled: false }}
        routes={[
          createSmartScheduleCellRoute({
            state: { manual_primary_until: 4_000_000_000 },
          }),
          createSmartScheduleCellRoute({
            channel_id: 12,
            channel_name: '备援甲',
            logical_channel_id: 6,
          }),
          createSmartScheduleCellRoute({
            channel_id: 14,
            channel_name: '备援乙',
            logical_channel_id: 6,
          }),
          createSmartScheduleCellRoute({
            group: 'vip',
            channel_id: 16,
            channel_name: '其他分组',
          }),
        ]}
        onSubmit={onSubmit}
      />
    )
    const scope = within(screen.getByRole('group', { name: '渠道顺序' }))
    await user.click(scope.getByRole('button', { name: '手动固定' }))
    expect(scope.getByText('测试渠道 #7')).toBeVisible()
    for (const name of ['稳定性保护', '立即摘除']) {
      const toggle = screen.getByRole('switch', { name })
      expect(toggle).toBeChecked()
      expect(toggle).toHaveAttribute('aria-disabled', 'true')
    }
    await user.click(scope.getByRole('combobox', { name: '添加固定渠道' }))
    const logical = await screen.findByRole('option', { name: /逻辑组 #6/ })
    expect(screen.getAllByRole('option')).toHaveLength(1)
    await user.click(logical)
    await user.click(scope.getByRole('button', { name: /上移 逻辑组 #6/ }))
    const failback = scope.getByRole('switch', { name: '恢复后自动回切' })
    expect(failback).toBeChecked()
    expect(scope.getByText(/新请求立即按顺位选路/)).toBeVisible()
    await user.click(failback)
    await user.click(scope.getByRole('button', { name: '自动调度' }))
    expect(failback).not.toBeInTheDocument()
    expect(screen.getByRole('switch', { name: '稳定性保护' })).not.toBeChecked()
    expect(screen.getByRole('switch', { name: '立即摘除' })).not.toBeChecked()
    await user.click(scope.getByRole('button', { name: '手动固定' }))
    expect(
      scope.getByRole('switch', { name: '恢复后自动回切' })
    ).not.toBeChecked()
    await user.click(scope.getByRole('combobox', { name: '渠道顺序适用范围' }))
    await user.click(await screen.findByRole('option', { name: 'model-a' }))
    expect(scope.getByText(/继承分组顺序/)).toBeVisible()
    await user.click(scope.getByRole('button', { name: '自动调度' }))
    await user.click(screen.getByRole('button', { name: '保存策略' }))
    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
    expect(onSubmit.mock.calls[0][0].fixedOrders).toEqual([
      {
        model: '',
        order: {
          mode: 'manual',
          channel_ids: [12, 7],
          auto_failback: false,
        },
      },
      { model: 'model-a', order: { mode: 'auto' } },
    ])
  })

  test('分组首选仅支持其他模型时，模型覆盖识别同组成员并保留原渠道编号', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    render(
      <PolicySectionsForm
        values={{
          models: ['model-a'],
          fixedOrders: [
            { model: '', order: { mode: 'manual', channel_ids: [12] } },
          ],
        }}
        routes={[
          createSmartScheduleCellRoute({
            model: 'model-b',
            channel_id: 12,
            logical_channel_id: 6,
          }),
          createSmartScheduleCellRoute({
            channel_id: 14,
            channel_name: '同组渠道',
            logical_channel_id: 6,
          }),
          createSmartScheduleCellRoute({
            channel_id: 6,
            channel_name: '独立备用',
          }),
        ]}
        onSubmit={onSubmit}
      />
    )
    const scope = within(screen.getByRole('group', { name: '渠道顺序' }))
    await user.click(scope.getByRole('combobox', { name: '渠道顺序适用范围' }))
    await user.click(await screen.findByRole('option', { name: 'model-a' }))
    expect(scope.getByText(/继承分组顺序/)).toHaveTextContent('逻辑组 #6')
    await user.click(scope.getByRole('button', { name: '手动固定' }))
    await user.click(scope.getByRole('combobox', { name: '添加固定渠道' }))
    const backup = await screen.findByRole('option', { name: /独立备用/ })
    expect(screen.queryByRole('option', { name: /同组渠道/ })).toBeNull()
    await user.click(backup)
    await user.click(screen.getByRole('button', { name: '保存策略' }))
    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
    expect(onSubmit.mock.calls[0][0].fixedOrders).toEqual([
      { model: '', order: { mode: 'manual', channel_ids: [12] } },
      { model: 'model-a', order: { mode: 'manual', channel_ids: [12, 6] } },
    ])
  })

  test('empty manual order blocks saving until a channel is selected or automatic mode is restored', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    render(<PolicySectionsForm onSubmit={onSubmit} />)
    await user.click(screen.getByRole('button', { name: '手动固定' }))
    await user.click(screen.getByRole('button', { name: '保存策略' }))
    expect(await screen.findByText(/手动固定至少需要一个渠道/)).toBeVisible()
    expect(onSubmit).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: '自动调度' }))
    await user.click(screen.getByRole('button', { name: '保存策略' }))
    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
  })

  test('restoring model inheritance removes only its override and keeps the group fallback settings', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    render(
      <PolicySectionsForm
        values={{
          fixedOrders: [
            {
              model: '',
              order: {
                mode: 'manual',
                channel_ids: [7],
              },
            },
            { model: 'model-a', order: { mode: 'auto' } },
          ],
        }}
        routes={[createSmartScheduleCellRoute()]}
        onSubmit={onSubmit}
      />
    )
    const scope = within(screen.getByRole('group', { name: '渠道顺序' }))
    await user.click(scope.getByRole('switch', { name: '允许名单外渠道兜底' }))
    await user.click(scope.getByRole('switch', { name: '恢复后自动回切' }))
    expect(scope.getByText(/当前渠道可用时继续承接流量/)).toBeVisible()
    await user.click(scope.getByRole('combobox', { name: '渠道顺序适用范围' }))
    await user.click(
      await screen.findByRole('option', { name: 'model-a · 自动调度' })
    )
    await user.click(scope.getByRole('button', { name: '继承分组' }))
    expect(scope.getByText(/继承分组顺序/)).toHaveTextContent('测试渠道 #7')
    await user.click(scope.getByRole('combobox', { name: '渠道顺序适用范围' }))
    await user.click(await screen.findByRole('option', { name: '分组默认' }))
    expect(
      scope.getByRole('switch', { name: '恢复后自动回切' })
    ).not.toBeChecked()
    await user.click(screen.getByRole('button', { name: '保存策略' }))
    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
    expect(onSubmit.mock.calls[0][0].fixedOrders).toEqual([
      {
        model: '',
        order: {
          mode: 'manual',
          channel_ids: [7],
          allow_fallback: false,
          auto_failback: false,
        },
      },
    ])
  })

  test('turning off immediate ejection after clearing a threshold allows saving with a valid default', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    render(<PolicySectionsForm onSubmit={onSubmit} />)

    await user.clear(screen.getByRole('spinbutton', { name: '连续失败阈值' }))
    await user.click(screen.getByRole('switch', { name: '立即摘除' }))
    await user.click(screen.getByRole('button', { name: '保存策略' }))

    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
    expect(onSubmit.mock.calls[0][0]).toMatchObject({
      immediateEjectionEnabled: false,
      stabilityEnabled: true,
      consecutiveFailureThreshold:
        CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE.consecutiveFailureThreshold,
    })
  })

  test('turning off immediate ejection hides only its thresholds and keyboard re-enabling preserves them', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    render(
      <PolicySectionsForm
        onSubmit={onSubmit}
        values={{ consecutiveFailureThreshold: 7 }}
      />
    )

    const group = screen.getByRole('group', { name: '立即摘除' })
    expect(
      within(group).getByRole('spinbutton', { name: '连续失败阈值' })
    ).toHaveValue(7)
    expect(
      within(screen.getByRole('group', { name: '稳定性保护' })).getByRole(
        'spinbutton',
        { name: '恢复探测成功次数' }
      )
    ).toBeVisible()

    const toggle = within(group).getByRole('switch', { name: '立即摘除' })
    await user.click(toggle)
    expect(within(group).queryByRole('spinbutton')).not.toBeInTheDocument()
    expect(screen.getByRole('switch', { name: '稳定性保护' })).toBeChecked()
    await user.keyboard(' ')
    expect(toggle).toBeChecked()
    expect(
      within(group).getByRole('spinbutton', { name: '连续失败阈值' })
    ).toHaveValue(7)
    await user.click(screen.getByRole('button', { name: '保存策略' }))
    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
    expect(onSubmit.mock.calls[0][0]).toMatchObject({
      immediateEjectionEnabled: true,
      consecutiveFailureThreshold: 7,
    })
  })

  test('stability disabled explains that temporary traffic cannot be ejected while preserving the ejection configuration', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    render(
      <PolicySectionsForm
        onSubmit={onSubmit}
        values={{
          stabilityEnabled: false,
          consecutiveFailureThreshold: 7,
          burstFailureWindowMinutes: 3,
        }}
      />
    )

    const group = screen.getByRole('group', { name: '立即摘除' })
    expect(
      within(group).getByText(
        '需要先开启稳定性保护；关闭后临时流量也不会按失败阈值摘除'
      )
    ).toBeVisible()
    await user.click(within(group).getByRole('switch', { name: '立即摘除' }))
    await user.click(screen.getByRole('button', { name: '保存策略' }))
    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
    expect(onSubmit.mock.calls[0][0]).toMatchObject({
      stabilityEnabled: false,
      immediateEjectionEnabled: false,
      consecutiveFailureThreshold: 7,
      burstFailureWindowMinutes: 3,
    })
  })

  test('keeps each optional feature in its own named group with one switch', () => {
    render(<PolicySectionsForm />)

    for (const section of sections) {
      const group = screen.getByRole('group', { name: section.title })
      expect(within(group).getAllByRole('switch')).toHaveLength(1)
      expect(
        within(group).getByRole('switch', { name: section.toggle })
      ).toBeChecked()
    }
    expect(screen.getByRole('group', { name: '基础调度' })).toBeVisible()
    const retries = within(screen.getByRole('group', { name: '原渠道重试' }))
    expect(retries.getAllByRole('switch')).toHaveLength(2)
    expect(retries.getByText(/重复计费/)).toBeVisible()
    expect(retries.queryByRole('spinbutton', { name: '慢失败界限' })).toBeNull()
    expect(screen.getByRole('group', { name: '评分与流量' })).toBeVisible()
  })

  test.each(sections)(
    'turning off $title saves only that feature as disabled',
    async (section) => {
      const user = userEvent.setup()
      const onSubmit = vi.fn()
      render(<PolicySectionsForm onSubmit={onSubmit} />)

      await user.click(screen.getByRole('switch', { name: section.toggle }))
      expect(
        screen.getByRole('switch', { name: section.toggle })
      ).not.toBeChecked()
      await user.click(screen.getByRole('button', { name: '保存策略' }))

      await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
      expect(onSubmit.mock.calls[0][0]).toMatchObject({
        ...enabledFeatures,
        [section.field]: section.off,
      })
    }
  )

  test('慢失败状态码和总时限无效时标明错误，关闭后不阻止保存', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    render(
      <PolicySectionsForm
        values={{
          stabilityEnabled: false,
          fastFailureSeconds: 3,
          fastFailureSameChannelRetryCount: 0,
          slowFailureRetryStatusCodes: '502,504',
          slowFailureRetryMaxSeconds: 4,
        }}
        onSubmit={onSubmit}
      />
    )
    const slow = within(screen.getByRole('group', { name: '慢失败重试' }))
    const toggle = slow.getByRole('switch', { name: '启用慢失败重试' })
    const codes = slow.getByRole('textbox', { name: '慢失败重试状态码' })
    const limit = slow.getByRole('spinbutton', { name: '慢失败重试总时限' })
    const save = screen.getByRole('button', { name: '保存策略' })
    await user.click(save)
    expect(await slow.findByText('慢失败重试不支持 504')).toBeVisible()
    expect(codes).toHaveAttribute('aria-invalid', 'true')
    await user.clear(codes)
    await user.type(codes, '502,524')
    await user.click(save)
    expect(await slow.findByText(/总时限必须大于快速失败界限/)).toBeVisible()
    expect(limit).toHaveAttribute('aria-invalid', 'true')
    expect(onSubmit).not.toHaveBeenCalled()
    await user.clear(limit)
    await user.click(toggle)
    expect(limit).toBeDisabled()
    expect(limit).not.toHaveAttribute('aria-invalid', 'true')
    await user.click(save)
    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
    expect(onSubmit.mock.calls[0][0]).toMatchObject({
      slowFailureSameChannelRetryCount: 0,
      slowFailureRetryStatusCodes: '502,524',
      slowFailureRetryMaxSeconds: 120,
    })
  })

  test('re-enabling sampling and retries with the keyboard restores the current editor choices', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    render(
      <PolicySectionsForm
        values={{ sampleMode: 'probe', probeIntervalMinutes: 17 }}
        onSubmit={onSubmit}
      />
    )

    const sampling = screen.getByRole('switch', { name: '启用样本补充' })
    await user.click(sampling)
    expect(sampling).not.toBeChecked()
    await user.keyboard(' ')
    expect(sampling).toBeChecked()

    const retry = screen.getByRole('switch', { name: '启用快速失败重试' })
    await user.click(retry)
    expect(
      screen.getByRole('spinbutton', { name: '同渠道快速重试' })
    ).toHaveValue(0)
    expect(
      screen.getByRole('spinbutton', { name: '同渠道快速重试' })
    ).toBeDisabled()
    expect(
      screen.getByRole('spinbutton', { name: '快速重试间隔' })
    ).toBeDisabled()
    expect(
      screen.getByRole('spinbutton', { name: '快速失败界限' })
    ).toBeEnabled()
    await user.keyboard(' ')
    expect(retry).toBeChecked()
    expect(
      screen.getByRole('spinbutton', { name: '同渠道快速重试' })
    ).toHaveValue(4)
    const slow = screen.getByRole('switch', { name: '启用慢失败重试' })
    await user.click(slow)
    expect(slow).not.toBeChecked()
    await user.keyboard(' ')
    expect(slow).toBeChecked()
    expect(
      screen.getByRole('spinbutton', { name: '同渠道慢重试' })
    ).toHaveValue(2)
    await user.click(screen.getByRole('button', { name: '保存策略' }))

    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
    expect(onSubmit.mock.calls[0][0]).toMatchObject({
      sampleMode: 'probe',
      probeIntervalMinutes: 17,
      fastFailureSameChannelRetryCount: 4,
      slowFailureSameChannelRetryCount: 2,
    })
  })

  test('keeps dependent groups visible and preserves their choices while stability is disabled', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    render(
      <PolicySectionsForm
        values={{ degradedProbeEnabled: false, jitterEnabled: false }}
        onSubmit={onSubmit}
      />
    )

    const stability = screen.getByRole('switch', { name: '稳定性保护' })
    await user.click(stability)
    for (const name of ['降级期间定时探测', '成功延迟抖动']) {
      const group = screen.getByRole('group', { name })
      const toggle = within(group).getByRole('switch', { name })
      expect(group).toBeVisible()
      expect(toggle).toHaveAttribute('aria-disabled', 'true')
      expect(toggle).not.toBeChecked()
      await user.click(toggle)
      expect(toggle).not.toBeChecked()
      expect(within(group).getByText(/需要先开启稳定性保护/)).toBeVisible()
    }
    expect(
      screen.getByRole('switch', { name: '自适应备援采样' })
    ).not.toHaveAttribute('aria-disabled', 'true')
    await user.click(screen.getByRole('button', { name: '保存策略' }))

    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
    expect(onSubmit.mock.calls[0][0]).toMatchObject({
      stabilityEnabled: false,
      degradedProbeEnabled: false,
      jitterEnabled: false,
      adaptiveSamplingEnabled: true,
    })
    await user.click(stability)
    expect(
      screen.getByRole('switch', { name: '降级期间定时探测' })
    ).not.toBeChecked()
    expect(
      screen.getByRole('switch', { name: '降级期间定时探测' })
    ).not.toHaveAttribute('aria-disabled', 'true')
    expect(
      screen.getByRole('switch', { name: '成功延迟抖动' })
    ).not.toBeChecked()
    expect(
      screen.getByRole('switch', { name: '成功延迟抖动' })
    ).not.toHaveAttribute('aria-disabled', 'true')
  })

  test('enabling sampling in weight mode selects probe and exposes the adaptive prerequisite', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn()
    render(
      <PolicySectionsForm
        values={{
          applyMode: 'weight',
          sampleMode: 'off',
          adaptiveSamplingEnabled: false,
          fastFailureSameChannelRetryCount: 0,
        }}
        onSubmit={onSubmit}
      />
    )

    expect(
      screen.getByRole('switch', { name: '自适应备援采样' })
    ).toHaveAttribute('aria-disabled', 'true')
    expect(
      screen.getByText('自适应备援采样需要先将调整方式设为“优先级分层 + 权重”')
    ).toBeVisible()
    await user.click(screen.getByRole('switch', { name: '启用样本补充' }))
    await user.click(screen.getByRole('switch', { name: '启用快速失败重试' }))
    await user.click(screen.getByRole('button', { name: '保存策略' }))

    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
    expect(onSubmit.mock.calls[0][0]).toMatchObject({
      sampleMode: 'probe',
      fastFailureSameChannelRetryCount: 3,
      adaptiveSamplingEnabled: false,
    })
  })
})
