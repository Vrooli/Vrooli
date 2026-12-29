import { resolvePromptManagerConnectBase } from '@/lib/api/core'
import { useQuery } from '@tanstack/react-query'

export function useOwnerUrl(scenario: 'agent-manager' | 'notification-hub', enabled = true) {
  const owner = scenario === 'agent-manager' ? 'Agent Manager' : 'Notification Hub'
  return useQuery({
    queryKey: ['pm-owner-url', scenario],
    enabled,
    queryFn: async ({ signal }) => {
      const controller = new AbortController()
      const abort = () => controller.abort()
      signal.addEventListener('abort', abort, { once: true })
      if (signal.aborted) controller.abort()
      const timeout = setTimeout(abort, 10_000)
      try {
        const response = await fetch(`${resolvePromptManagerConnectBase()}/embedded/${scenario}/external-url`, { signal: controller.signal })
        if (!response.ok) throw new Error(owner + ' link unavailable')
        const data: unknown = await response.json()
        if (!data || typeof data !== 'object' || !('url' in data) || typeof data.url !== 'string') throw new Error(owner + ' link unavailable')
        const url = new URL(data.url)
        if (('scenario' in data && data.scenario !== scenario) ||
          url.username || url.password || url.search || url.hash ||
          !['http:', 'https:'].includes(url.protocol)) throw new Error('Invalid ' + owner + ' link')
        return url.toString().replace(/\/$/, '')
      } finally {
        clearTimeout(timeout)
        signal.removeEventListener('abort', abort)
      }
    },
    staleTime: 60_000,
    retry: false,
    refetchOnWindowFocus: false,
  })
}
