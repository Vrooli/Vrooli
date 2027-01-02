import { vi } from 'vitest'

export type FetchResponseInit = {
  ok?: boolean
  status?: number
  body?: unknown
}

export interface FetchResponse {
  ok: boolean
  status: number
  json: () => Promise<unknown>
  text: () => Promise<string>
}

export const createFetchResponse = (init: FetchResponseInit = {}): FetchResponse => {
  const { ok = true, status = 200, body = {} } = init
  return {
    ok,
    status,
    json: vi.fn().mockResolvedValue(body),
    text: vi.fn().mockResolvedValue(JSON.stringify(body)),
  }
}

export const mockFetchResolved = (init: FetchResponseInit = {}): FetchResponse => {
  const response = createFetchResponse(init)
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(response))
  return response
}
