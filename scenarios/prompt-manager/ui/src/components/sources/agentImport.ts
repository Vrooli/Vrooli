import { parse as parseYaml } from 'yaml'

export interface ImportedAgentDefinition {
  displayName: string
  description?: string
  soul: string
}

function cleanName(value: unknown): string {
  return typeof value === 'string' ? value.trim().replace(/\s+/g, ' ').slice(0, 100) : ''
}

function cleanDescription(value: unknown): string | undefined {
  return typeof value === 'string' && value.trim() ? value.trim().slice(0, 500) : undefined
}

function fromJson(text: string): ImportedAgentDefinition {
  const parsed: unknown = JSON.parse(text)
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error('JSON definitions must be an object.')
  }
  const record = parsed as Record<string, unknown>
  const displayName = cleanName(record.displayName ?? record.name ?? record.title)
  if (!displayName) throw new Error('The JSON definition needs a displayName or name.')
  const soulValue = record.soul ?? record.instructions ?? record.systemPrompt ?? record.prompt ?? record.content ?? record.body
  const soul = typeof soulValue === 'string' ? soulValue.trim() : ''
  return {
    displayName,
    description: cleanDescription(record.description ?? record.summary),
    soul: soul || `# ${displayName}\n\n${cleanDescription(record.description) ?? ''}`.trim(),
  }
}

function splitFrontmatter(text: string): { frontmatter: Record<string, unknown>; body: string } {
  const normalized = text.replace(/\r\n?/g, '\n')
  if (!normalized.startsWith('---\n')) return { frontmatter: {}, body: normalized.trim() }
  const end = normalized.indexOf('\n---\n', 4)
  if (end < 0) return { frontmatter: {}, body: normalized.trim() }
  const raw = normalized.slice(4, end)
  const parsed: unknown = parseYaml(raw)
  return {
    frontmatter: parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed as Record<string, unknown> : {},
    body: normalized.slice(end + 5).trim(),
  }
}

function fromMarkdown(text: string): ImportedAgentDefinition {
  const { frontmatter, body } = splitFrontmatter(text)
  const heading = body.match(/^#\s+(.+)$/m)?.[1]
  const fmName = frontmatter.name ?? frontmatter.displayName ?? frontmatter.title
  const displayName = cleanName(fmName ?? heading)
  if (!displayName) throw new Error('Add a “# Agent name” heading or a name in frontmatter.')
  const fmDescription = cleanDescription(frontmatter.description ?? frontmatter.summary)
  const description = fmDescription ?? cleanDescription(
    body.split('\n').map(line => line.trim()).find(line => line && !line.startsWith('#')) ?? '',
  )
  return {
    displayName,
    description,
    soul: body || `# ${displayName}`,
  }
}

/** Parse a portable Markdown or JSON agent definition without executing it. */
export function parseAgentDefinition(text: string, fileName = ''): ImportedAgentDefinition {
  const trimmed = text.trim()
  if (!trimmed) throw new Error('Paste a definition or choose a file first.')
  const looksJson = trimmed.startsWith('{') || fileName.toLowerCase().endsWith('.json')
  if (looksJson) {
    try { return fromJson(trimmed) } catch (error) {
      if (error instanceof SyntaxError) throw new Error('That JSON file could not be read. Check the syntax and try again.')
      throw error
    }
  }
  return fromMarkdown(trimmed)
}
