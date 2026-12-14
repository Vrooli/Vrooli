import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const { connectSlice4Request } = vi.hoisted(() => ({
  connectSlice4Request: vi.fn(async () => ({ handled: false, data: undefined })),
}))

vi.mock('@/lib/api', () => ({
  API_BASE: 'http://prompt-manager.test/api/v1',
  connectSlice4Request,
}))

import { dropInboxEntry } from './memberFlowService'

describe('dropInboxEntry', () => {
  beforeEach(() => {
    connectSlice4Request.mockResolvedValue({ handled: false, data: undefined })
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({}) })) as unknown as typeof fetch)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  it('records an append-only stale closure instead of deleting inbox history', async () => {
    await dropInboxEntry('meta-optimization', 'entry-123')

    expect(connectSlice4Request).toHaveBeenCalledWith(
      '/teams/meta-optimization/knowledge/entry-123/close',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ reason: 'stale', note: 'Dropped from member inbox UI' }),
      }),
    )
    expect(fetch).toHaveBeenCalledWith(
      expect.stringContaining('/teams/meta-optimization/knowledge/entry-123/close'),
      expect.objectContaining({ method: 'POST' }),
    )
  })
})
