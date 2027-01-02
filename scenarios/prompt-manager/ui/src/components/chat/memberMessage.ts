import type { RunEvent } from '@/services/heartbeatService'

// Project once at ingestion so context and raw owner payloads never enter
// the transcript. A bare "Operator message:" is valid operator-authored text.
const launch = 'Respond directly to their message, using your reference context. Do not execute an automatic heartbeat task.\n\nOperator message:\n'
const wrappedContext = '</context>\nOperator message:\n'

function operatorText(text: string) {
  const boundary = text.includes(launch) ? launch : wrappedContext
  const offset = text.indexOf(boundary)
  return offset < 0 ? text : text.slice(offset + boundary.length)
}

export function memberMessage(event: RunEvent): RunEvent | null {
  if (event.eventType !== 'message' || typeof event.data.content !== 'string') return null
  const role = typeof event.data.role === 'string' ? event.data.role.toLowerCase() : ''
  if (role !== 'user' && role !== 'assistant') return null
  const content = role === 'user' ? operatorText(event.data.content) : event.data.content
  return { ...event, data: { role, content }, raw: undefined }
}
