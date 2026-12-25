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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useForm } from 'react-hook-form'
import { describe, expect, test, vi } from 'vitest'

import { Form } from '@/components/ui/form'

import { previewChannelMonitorNotificationEmail } from '../../api'
import type { ChannelMonitorSettingsFormValues } from '../../lib/schema'
import { ChannelMonitorEmailNotificationFields } from '../channel-monitor-email-notification-fields'

vi.mock('../../api', () => ({
  previewChannelMonitorNotificationEmail: vi.fn(),
}))

function NotificationFieldsFixture(props: { enabled?: boolean }) {
  const form = useForm<ChannelMonitorSettingsFormValues>({
    defaultValues: {
      emailNotificationEnabled: props.enabled ?? true,
      notificationEmail: 'admin@example.com',
      emailNotificationTypes: [],
    },
  })
  return (
    <Form {...form}>
      <ChannelMonitorEmailNotificationFields form={form} />
    </Form>
  )
}

describe.each([
  { label: '智能调度失败', type: 'smart_schedule_failed' },
  { label: 'API Key 自动禁用', type: 'api_key_auto_disabled' },
] as const)('$label 邮件通知', ({ label, type }) => {
  test('单独勾选后仅预览所选类型', async () => {
    const subject = `渠道监控：${label}`
    vi.mocked(previewChannelMonitorNotificationEmail).mockResolvedValueOnce({
      success: true,
      message: '',
      data: { subject, html: `<p>${label}</p>`, notification_types: [type] },
    })
    const user = userEvent.setup()
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <NotificationFieldsFixture />
      </QueryClientProvider>
    )

    const option = screen.getByRole('checkbox', { name: label })
    expect(option).not.toBeChecked()
    await user.click(option)
    expect(option).toBeChecked()
    await user.click(screen.getByRole('button', { name: '预览邮件' }))

    await waitFor(() =>
      expect(previewChannelMonitorNotificationEmail).toHaveBeenCalledWith(
        { notificationTypes: [type] },
        expect.anything()
      )
    )
    expect(await screen.findByText(subject)).toBeVisible()
  })

  test('关闭邮件通知后无法勾选', () => {
    const client = new QueryClient()
    render(
      <QueryClientProvider client={client}>
        <NotificationFieldsFixture enabled={false} />
      </QueryClientProvider>
    )
    expect(screen.getByRole('checkbox', { name: label })).toHaveAttribute(
      'aria-disabled',
      'true'
    )
  })
})
