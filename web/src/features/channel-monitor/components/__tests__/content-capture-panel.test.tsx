import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, test, vi } from 'vitest'

import type {
  ContentCaptureState,
  ContentCaptureSummary,
} from '../../lib/content-capture'
import { ContentCapturePanel } from '../content-capture-panel'

const { getContentCaptureMock, getRecordMock, saveContentCaptureMock } =
  vi.hoisted(() => ({
    getContentCaptureMock: vi.fn(),
    getRecordMock: vi.fn(),
    saveContentCaptureMock: vi.fn(),
  }))

vi.mock('../../lib/content-capture', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/content-capture')>()),
  getContentCapture: getContentCaptureMock,
  getContentCaptureRecord: getRecordMock,
  saveContentCapture: saveContentCaptureMock,
}))

function summary(
  id: string,
  userId: number,
  username: string,
  preview: string,
  overrides: Partial<ContentCaptureSummary> = {}
): ContentCaptureSummary {
  return {
    id,
    created_at: 1_790_000_000,
    user_id: userId,
    username,
    token_id: userId * 10,
    token_name: `${username}-key`,
    group: 'default',
    model: 'gpt-test',
    channel_id: 1,
    path: '/v1/chat/completions',
    ip: '203.0.113.1',
    status_code: 200,
    is_stream: true,
    duration_ms: 1200,
    request_size: 100,
    response_size: 200,
    request_truncated: false,
    response_truncated: false,
    request_preview: preview,
    ...overrides,
  }
}

const disabled: ContentCaptureState = {
  config: {
    enabled: false,
    limit: 0,
    max_body_kb: 0,
    capture_raw: false,
    started_at: 0,
    expires_at: 0,
  },
  items: [],
  skipped_count: 0,
}

const enabled: ContentCaptureState = {
  config: {
    enabled: true,
    limit: 200,
    max_body_kb: 64,
    capture_raw: false,
    started_at: 1_790_000_000,
    expires_at: Math.floor(Date.now() / 1000) + 3600,
  },
  skipped_count: 7,
  items: [
    summary('r1', 7, 'alice', 'translate this'),
    summary('r2', 7, 'alice', 'translate that', {
      channel_id: 2,
      token_id: 71,
      token_name: 'alice-key-secondary',
      model: 'claude-test',
    }),
    summary('r3', 8, 'bob', 'hello world', { model: 'gemini-test' }),
  ],
}

function renderPanel() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <ContentCapturePanel />
    </QueryClientProvider>
  )
}

describe('ContentCapturePanel', () => {
  beforeEach(() => {
    getContentCaptureMock.mockReset()
    getRecordMock.mockReset()
    saveContentCaptureMock.mockReset()
  })

  test('starting capture requires confirmation and sends the form limits', async () => {
    getContentCaptureMock.mockResolvedValue(disabled)
    saveContentCaptureMock.mockResolvedValue(enabled)
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: '开始抓取' }))
    expect(saveContentCaptureMock).not.toHaveBeenCalled()
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '开始抓取' }))

    await waitFor(() =>
      expect(saveContentCaptureMock).toHaveBeenCalledWith(
        {
          enabled: true,
          limit: 200,
          max_body_kb: 64,
          hours: 24,
          capture_raw: false,
        },
        expect.anything()
      )
    )
  })

  test('updating capture can opt into retaining raw bodies', async () => {
    getContentCaptureMock.mockResolvedValue(enabled)
    saveContentCaptureMock.mockResolvedValue(enabled)
    const user = userEvent.setup()
    renderPanel()

    const checkbox = await screen.findByRole('checkbox', {
      name: '同时保留原始报文',
    })
    expect(checkbox).not.toBeChecked()
    await user.click(checkbox)
    await user.click(screen.getByRole('button', { name: '更新设置' }))

    await waitFor(() =>
      expect(saveContentCaptureMock).toHaveBeenCalledWith(
        expect.objectContaining({ enabled: true, capture_raw: true }),
        expect.anything()
      )
    )
  })

  test('new detail records show dialogue and disclose raw data on demand', async () => {
    getContentCaptureMock.mockResolvedValue(enabled)
    getRecordMock.mockResolvedValue({
      ...enabled.items[0],
      content_extracted: true,
      request_text: '翻译这一句',
      response_text: 'Translation\nwith a newline',
      request_body: '{"tools":["raw definition"]}',
      response_body: 'data: [DONE]',
    })
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: '查看请求 r1' }))
    const detail = await screen.findByRole('dialog', { name: '请求内容' })
    const conversation = within(detail).getByRole('region', {
      name: '本轮对话内容',
    })
    expect(await within(conversation).findByText('翻译这一句')).toBeVisible()
    expect(
      within(conversation).getByText(/Translation\s+with a newline/)
    ).toBeVisible()
    const raw = within(detail).getByRole('button', { name: '原始报文' })
    expect(raw).toHaveAttribute('aria-expanded', 'false')
    expect(within(detail).queryByText(/raw definition/)).not.toBeInTheDocument()

    raw.focus()
    await user.keyboard('{Enter}')
    expect(raw).toHaveAttribute('aria-expanded', 'true')
    expect(await within(detail).findByText(/raw definition/)).toBeVisible()
  })

  test('clicking a user summary filters records to that user', async () => {
    getContentCaptureMock.mockResolvedValue(enabled)
    const user = userEvent.setup()
    renderPanel()

    expect(await screen.findByText('hello world')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /alice（#7）2 条/ }))

    expect(screen.getByLabelText('按用户筛选')).toHaveValue('7')
    expect(screen.getByLabelText('筛选抓取记录')).toHaveValue('')
    expect(screen.queryByText('hello world')).not.toBeInTheDocument()
    expect(screen.getByText('translate this')).toBeInTheDocument()
  })

  test('combines channel, user, model and API Key filters', async () => {
    getContentCaptureMock.mockResolvedValue(enabled)
    const user = userEvent.setup()
    renderPanel()

    expect(await screen.findByText('hello world')).toBeInTheDocument()
    await user.selectOptions(screen.getByLabelText('按渠道筛选'), '2')
    await user.selectOptions(screen.getByLabelText('按用户筛选'), '7')
    await user.selectOptions(screen.getByLabelText('按模型筛选'), 'claude-test')
    await user.selectOptions(screen.getByLabelText('按 API Key 筛选'), '71')

    expect(screen.getByText('translate that')).toBeVisible()
    expect(screen.queryByText('translate this')).not.toBeInTheDocument()
    expect(screen.queryByText('hello world')).not.toBeInTheDocument()

    await user.selectOptions(screen.getByLabelText('按渠道筛选'), '1')
    expect(screen.queryByText('translate that')).not.toBeInTheDocument()
  })

  test('shows an overview of captured records before the record list', async () => {
    getContentCaptureMock.mockResolvedValue(enabled)
    renderPanel()

    const overview = await screen.findByLabelText('抓取数据概览')
    expect(within(overview).getByText('当前记录')).toBeVisible()
    expect(within(overview).getByText('涉及用户')).toBeVisible()
    expect(within(overview).getByText('涉及模型')).toBeVisible()
    expect(within(overview).getByText('流式请求')).toBeVisible()
    expect(within(overview).getByText('失败请求')).toBeVisible()
    expect(within(overview).getByText('本机跳过抓取')).toBeVisible()
    expect(within(overview).getByText('本机跳过抓取').parentElement).toHaveTextContent('7')
    expect(screen.getByText(/其他实例的跳过数量不包含在内/)).toBeVisible()
    expect(
      within(overview).getByText('当前记录').parentElement
    ).toHaveTextContent('3')
    expect(
      within(overview).getByText('涉及用户').parentElement
    ).toHaveTextContent('2')
    expect(
      within(overview).getByText('涉及模型').parentElement
    ).toHaveTextContent('3')
    expect(
      within(overview).getByText('流式请求').parentElement
    ).toHaveTextContent('3')
    expect(
      within(overview).getByText('失败请求').parentElement
    ).toHaveTextContent('0')
  })

  test('stopping capture asks before clearing records', async () => {
    getContentCaptureMock.mockResolvedValue(enabled)
    saveContentCaptureMock.mockResolvedValue(disabled)
    const user = userEvent.setup()
    renderPanel()

    await user.click(await screen.findByRole('button', { name: '停止并清空' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '停止并清空' }))

    await waitFor(() =>
      expect(saveContentCaptureMock).toHaveBeenCalledWith(
        { enabled: false },
        expect.anything()
      )
    )
  })
})
