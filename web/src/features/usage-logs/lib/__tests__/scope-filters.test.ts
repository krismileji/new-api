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

import { describe, expect, test, vi } from 'vitest'

import { buildApiParams, buildBaseParams } from '../utils'

const searchParams = {
  channel: '12',
  username: 'alice',
  model: 'gpt-test',
  startTime: 1_000,
  endTime: 2_000,
}

describe('usage log scope filters', () => {
  test('uses the last 15 minutes across midnight in seconds for common and task logs and milliseconds for drawing logs', () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    try {
      const now = new Date(2026, 8, 8, 0, 5, 30, 456)
      vi.setSystemTime(now)
      const query = {
        page: 1,
        pageSize: 20,
        searchParams: {},
        scope: 'all',
      } as const
      const seconds = {
        start_timestamp: new Date(2026, 8, 7, 23, 50, 30).getTime() / 1000,
        end_timestamp: new Date(2026, 8, 8, 0, 5, 30).getTime() / 1000,
      }
      expect(buildApiParams(query)).toMatchObject(seconds)
      expect(buildBaseParams(query)).toMatchObject(seconds)
      expect(
        buildBaseParams({ ...query, useMilliseconds: true })
      ).toMatchObject({
        start_timestamp: new Date(2026, 8, 7, 23, 50, 30, 456).getTime(),
        end_timestamp: now.getTime(),
      })
    } finally {
      vi.useRealTimers()
    }
  })

  test('keeps a request lookup with only a start time open-ended', () => {
    const params = buildApiParams({
      page: 1,
      pageSize: 20,
      scope: 'all',
      searchParams: { startTime: 1000, requestId: 'req-1' },
    })
    expect(params.start_timestamp).toBe(1)
    expect(params.end_timestamp).toBeUndefined()
  })

  test('keeps administrator-only filters in the complete view', () => {
    const params = buildApiParams({
      page: 1,
      pageSize: 20,
      searchParams,
      scope: 'all',
    })

    assert.equal(params.channel, 12)
    assert.equal(params.username, 'alice')
  })

  test('keeps aggregate filters in user-visible view', () => {
    const params = buildApiParams({
      page: 1,
      pageSize: 20,
      searchParams,
      scope: 'user-visible',
    })

    assert.equal(params.channel, 12)
    assert.equal(params.username, 'alice')
  })

  test('removes aggregate filters from the self view', () => {
    const params = buildApiParams({
      page: 1,
      pageSize: 20,
      searchParams,
      scope: 'self',
    })

    assert.equal(params.channel, undefined)
    assert.equal(params.username, undefined)
  })

  test('sends task channel filters for both aggregate views', () => {
    const complete = buildBaseParams({
      page: 1,
      pageSize: 20,
      searchParams,
      scope: 'all',
    })
    const userVisible = buildBaseParams({
      page: 1,
      pageSize: 20,
      searchParams,
      scope: 'user-visible',
    })

    assert.equal(complete.channel_id, '12')
    assert.equal(userVisible.channel_id, '12')
  })
})
