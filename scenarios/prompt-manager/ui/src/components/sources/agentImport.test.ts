import { expect, it } from 'vitest'
import { parseAgentDefinition } from './agentImport'

it('parses a Markdown heading and frontmatter into a safe starting profile', () => {
  const definition = parseAgentDefinition(`---
name: Field Scout
description: Reads local sources without editing them.
---
# Ignored heading

You inspect approved folders and report findings with evidence.
`)
  expect(definition.displayName).toBe('Field Scout')
  expect(definition.description).toBe('Reads local sources without editing them.')
  expect(definition.soul).toContain('You inspect approved folders')
})

it('parses a JSON definition using common field aliases', () => {
  expect(parseAgentDefinition(JSON.stringify({
    name: 'Review Bot',
    summary: 'Checks work before release',
    instructions: 'Review the diff and cite evidence.',
  }))).toEqual({
    displayName: 'Review Bot',
    description: 'Checks work before release',
    soul: 'Review the diff and cite evidence.',
  })
})

it('rejects empty or malformed definitions', () => {
  expect(() => parseAgentDefinition('')).toThrow(/Paste a definition/)
  expect(() => parseAgentDefinition('{', 'bad.json')).toThrow(/JSON file could not be read/)
  expect(() => parseAgentDefinition('No heading here')).toThrow(/Agent name/)
})
