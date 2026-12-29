import { useQuery } from '@tanstack/react-query'
import { getGraph } from '@/lib/api/graph'
import { useLocalProfile } from '@/components/account/localProfile'

export function useWorldGraph(enabled = true) {
  const { profile } = useLocalProfile()
  return useQuery({
    queryKey: ['graph', 'world', profile?.scope],
    queryFn: () => getGraph(),
    enabled: Boolean(profile) && enabled,
    staleTime: 120_000,
    gcTime: 10 * 60_000,
  })
}
