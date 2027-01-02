/**
 * Local profile lookup over the Connect JSON unary endpoint.
 *
 * The route is a single tiny unary call, so a direct fetch keeps the generated
 * proto runtime and Connect client out of the application entry chunk.
 */
import { resolvePromptManagerConnectBase } from './core'

export interface LocalProfileResponse {
  kind: number
  storageScope: string
  expiresAtUnix: bigint
}

const KIND_VALUES: Record<string, number> = {
  LOCAL_PROFILE_KIND_DEVICE: 1,
  LOCAL_PROFILE_KIND_OPERATOR: 2,
}

function normaliseKind(value: unknown): number {
  if (typeof value === 'number') return value
  if (typeof value === 'string') return KIND_VALUES[value] ?? 0
  return 0
}

function statusCode(status: number): number {
  if (status === 400) return 3
  if (status === 401) return 16
  if (status === 403) return 7
  if (status === 404) return 5
  if (status === 409) return 6
  if (status === 429) return 8
  if (status === 501) return 12
  if (status === 503) return 14
  if (status === 504) return 4
  if (status >= 500) return 13
  return 2
}

export async function getLocalProfile(signal: AbortSignal): Promise<LocalProfileResponse> {
  const controller = new AbortController()
  const abort = () => controller.abort()
  signal.addEventListener('abort', abort, { once: true })
  const timer = setTimeout(abort, 10000)
  try {
    const url = `${resolvePromptManagerConnectBase()}/vrooli.prompt_manager.v1.profile.ProfileService/GetLocalProfile`
    const response = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Connect-Protocol-Version': '1' },
      body: '{}',
      signal: controller.signal,
      cache: 'no-store',
    })
    if (!response.ok) {
      throw Object.assign(new Error(`Local profile request failed (${response.status})`), {
        code: statusCode(response.status),
      })
    }
    const data = await response.json() as {
      kind?: unknown
      storageScope?: unknown
      expiresAtUnix?: unknown
    }
    return {
      kind: normaliseKind(data.kind),
      storageScope: typeof data.storageScope === 'string' ? data.storageScope : '',
      expiresAtUnix: BigInt(
        typeof data.expiresAtUnix === 'string' || typeof data.expiresAtUnix === 'number'
          ? data.expiresAtUnix
          : 0,
      ),
    }
  } finally {
    clearTimeout(timer)
    signal.removeEventListener('abort', abort)
  }
}
