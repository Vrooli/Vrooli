import { expect, it } from 'vitest'
import { memberMessage } from './memberMessage'

const prompt = 'Private context\nRespond directly to their message, using your reference context. Do not execute an automatic heartbeat task.\n\nOperator message:\n'
const question = 'Can you explain this?\nOperator message:\nExample'
const event = { id: 'a', runId: 'run', sequence: 0, timestamp: '', eventType: 'message' }

it('keeps quoted labels while discarding context and the original owner envelope', () => {
  const message = memberMessage({ ...event, data: { role: 'USER', content: prompt + question, extra: prompt }, raw: { prompt } })
  expect(message?.data).toEqual({ role: 'user', content: question })
  expect(JSON.stringify(message)).not.toContain('Private context')
})

it('preserves ordinary follow-ups and assistant quotes, and omits other roles', () => {
  expect(memberMessage({ ...event, data: { role: 'user', content: question } })?.data.content).toBe(question)
  expect(memberMessage({ ...event, data: { role: 'assistant', content: prompt } })?.data.content).toBe(prompt)
  expect(memberMessage({ ...event, data: { role: 'system', content: prompt } })).toBeNull()
})
