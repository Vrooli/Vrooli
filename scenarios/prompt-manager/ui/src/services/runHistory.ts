import { getRunEventPage } from './heartbeatService'

// Cursors belong to one run. Never advance past a foreign, reordered or
// stalled page. Gaps may be retention boundaries and must remain visible.
export async function readHistoryPage(id: string, afterSequence?: number, limit = 25) {
  const { events, hasMore } = await getRunEventPage(id, { afterSequence, limit })
  let last = afterSequence
  let gap = false
  for (const event of events) {
    if (event.runId !== id || (last !== undefined && event.sequence <= last)) {
      throw new Error('Unexpected event identity or sequence')
    }
    if (event.sequence > (last ?? 0) + 1) gap = true
    last = event.sequence
  }
  if (!events.length && hasMore) throw new Error('Missing event page')
  return { events, last, hasMore, gap }
}
