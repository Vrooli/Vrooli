import { afterEach, describe, expect, it, vi } from 'vitest'
import { connectSlice4Request } from './api'

describe('connectSlice4Request CloseKnowledge', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('routes inbox closure through the generated TeamsService client', async () => {
    const fetchMock = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => new Response(JSON.stringify({ id: 'entry-123' }), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    }))
    vi.stubGlobal('fetch', fetchMock)

    const result = await connectSlice4Request('/teams/meta-optimization/knowledge/entry-123/close', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ reason: 'stale', note: 'Dropped from member inbox UI' }),
    })

    expect(result.handled).toBe(true)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const call = fetchMock.mock.calls[0]
    expect(call).toBeDefined()
    if (!call) throw new Error('generated Connect request was not captured')
    const [url, init] = call
    expect(String(url)).toContain('/vrooli.prompt_manager.v1.teams.TeamsService/CloseKnowledge')
    expect(init?.method).toBe('POST')
    expect(init?.body).toBeTruthy()
  })
})
