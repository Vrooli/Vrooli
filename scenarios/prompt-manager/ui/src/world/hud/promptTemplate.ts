import { z } from 'zod'
import type { LocalProfile } from '@/components/account/localProfile'

const prompt = z.object({ title: z.string().trim().min(1).max(100), body: z.string().max(20000).refine(v => v.trim().length > 0) })
const collection = z.array(prompt)
export type Prompt = z.infer<typeof prompt>
const key = 'library.prompts.v1'
export const example = { title: 'Compare two models', body: 'Compare {{models}} on speed and peak memory.' }

export function readPrompts(profile: LocalProfile) {
  const raw = profile.storage.getItem(key)
  return raw === null ? [] : collection.parse(JSON.parse(raw))
}

export function savePrompts(profile: LocalProfile, previous: Prompt[], next: Prompt[]) {
  if (profile.temporary) throw new Error('Temporary profile')
  if (JSON.stringify(readPrompts(profile)) !== JSON.stringify(previous)) throw new Error('Changed in another tab')
  const records = collection.parse(next)
  profile.storage.setItem(key, JSON.stringify(records))
  return records
}

// A single pass keeps pasted values literal, including dollar signs and braces.
export function renderPrompt(body: string, values: ReadonlyMap<string, string>) {
  const variables = new Set<string>()
  const missing = new Set<string>()
  const text = body.replace(/\{\{\s*([\p{L}_][\p{L}\p{N}_-]*)\s*\}\}/gu, (slot: string, name: string) => {
    variables.add(name)
    const value = values.get(name)
    if (value?.trim()) return value
    missing.add(name)
    return slot
  })
  return { text, variables: [...variables], missing: [...missing] }
}
