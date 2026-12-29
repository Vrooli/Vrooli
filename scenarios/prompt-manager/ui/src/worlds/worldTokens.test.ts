import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const read = (relative: string) => readFileSync(fileURLToPath(new URL(relative, import.meta.url)), 'utf8')
const surfaces = [
  'worlds.css',
  'world/world.css',
  'ShellSkeleton.css',
].map(name => ({ name, css: read(name) }))
const tokens = read('worldTokens.css')

function parenDelta(css: string) {
  let delta = 0
  for (const char of css) {
    if (char === '(') delta++
    if (char === ')') delta--
  }
  return delta
}

describe('Worlds design tokens', () => {
  it('has balanced parentheses in every surface stylesheet', () => {
    for (const file of surfaces) expect(parenDelta(file.css), file.name).toBe(0)
    expect(parenDelta(tokens), 'worldTokens.css').toBe(0)
  })

  it('uses valid CSS custom-property names (no corrupted declaration tokens)', () => {
    for (const file of [...surfaces, { name: 'worldTokens.css', css: tokens }]) {
      expect(file.css, file.name).not.toMatch(/var\(--[a-z0-9-]+\)\s*-[a-z]/)
      expect(file.css, file.name).not.toMatch(/:\s*var\(--[a-z0-9-]+\)\)\s*;/)
    }
  })

  it('keeps surface stylesheets free of hardcoded hex colors', () => {
    for (const file of surfaces) expect(file.css, file.name).not.toMatch(/#[0-9a-fA-F]{3,8}\b/)
  })

  it('defines every world theme, dark variants and high contrast', () => {
    for (const selector of [
      'html[data-world="orbit"]',
      'html[data-world="honeywood"]',
      'html.dark',
      'html.dark[data-world="orbit"]',
      'html.dark[data-world="honeywood"]',
      'html[data-contrast="high"]',
    ]) expect(tokens, selector).toContain(selector)
    for (const token of ['--paper', '--ink', '--sand', '--edge', '--accent', '--body', '--display', '--tone-mint-bg', '--color-background']) {
      expect(tokens, token).toContain(`${token}:`)
    }
    for (const token of ['--line', '--line-strong', '--shadow-card', '--shadow-pop', '--shadow-control']) {
      expect(tokens, token).toContain(`${token}:`)
    }
  })

  it('keeps the refined surface language free of heavy ink outlines', () => {
    for (const file of surfaces) {
      expect(file.css, file.name).not.toMatch(/border:\s*2px solid var\(--ink\)/)
      expect(file.css, file.name).not.toMatch(/box-shadow:\s*0 [234]px var\(--ink\)/)
    }
  })
})
