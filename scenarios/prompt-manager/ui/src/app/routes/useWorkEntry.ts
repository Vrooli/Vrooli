import { useLocation, useNavigate } from 'react-router-dom'
import { z } from 'zod'

const reference = z.string().min(1).max(512).refine(value => value !== '.' && value !== '..')
const chatOrigin = z.object({ key:reference, requestId:reference })
export type ChatOrigin = z.infer<typeof chatOrigin>
const workEntry = z.discriminatedUnion('view', [
  z.object({view:z.literal('activity'), runId:reference.optional(), chat:chatOrigin.optional()}),
  z.object({view:z.literal('tasks'), teamId:reference.optional()}),
])
type WorkEntry = z.infer<typeof workEntry>

// A history entry is a destination, never an access grant. Restore only
// within the same profile and let each owner reload its data.
export function useWorkEntry(scope?: string) {
  const location = useLocation()
  const { pathname, search, hash } = location
  const navigate = useNavigate()
  const data: unknown = location.state
  const saved = scope && data && typeof data === 'object' && 'workScope' in data &&
    data.workScope === scope && 'work' in data ? workEntry.safeParse(data.work).data : undefined
  const show = (work?: WorkEntry) => {
    if (!scope) return
    navigate({pathname,search,hash}, {replace:true, state:work ? {workScope:scope,work} : null})
  }
  return { saved, show }
}
