import type { RunEvent } from '@/services/heartbeatService'

// Only event categories cross into the conversation. Tool arguments, logs and
// other owner payloads can contain launch context or private data.
const labels: Record<string, string> = {
  tool_call: 'Tool requested',
  tool_result: 'Tool returned',
  status: 'Run status changed',
  error: 'Run reported an error',
  artifact: 'Artifact reported',
  progress: 'Progress reported',
  rate_limit: 'Rate limit reported',
  compaction: 'Context compacted',
}

export interface MemberActivity {
  id: string
  sequence: number
  timestamp: string
  label: string
}

export function memberActivity(event: RunEvent): MemberActivity | null {
  const label = Object.prototype.hasOwnProperty.call(labels, event.eventType) ? labels[event.eventType] : undefined
  return label ? { id: event.id, sequence: event.sequence, timestamp: event.timestamp, label } : null
}
