import { describe, it, expect } from 'vitest'
import starter from '../../../../api/internal/atlas/direction.json'
import { project } from '../projection'
import { draft, workError } from './briefs'
import { buildInsightMeasures } from './measures'
import { settled, understand } from './records'

const docs = starter.map(d => ({...d,revision:1}))
const snapshot = {...project(docs),docs,systems:[]}
const world = {id:'atlas',name:'Atlas direction',revision:1}

describe('Atlas direction',() => {
  it('preserves the chosen design, its scope and the evidence needed to reconsider it',() => {
    const knowledge = understand(snapshot)
    expect(knowledge.unreadable).toBe(0)
    const purpose = knowledge.threads.get('atlas-purpose')
    if (!purpose?.latest) throw new Error('No recorded Compass decision')
    expect(settled(purpose)).toBe(true)
    expect(purpose.latest.basis).toBe(knowledge.index.basis(purpose))
    expect(purpose.latest.choice).toContain('Compass')
    expect(purpose.thought.body).toMatch(/original chat/)
    const changed = snapshot.tiles.map(tile => tile.id==='understanding' ? {...tile,name:'New remit'} : tile)
    expect(understand({...snapshot,tiles:changed}).threads.get(purpose.thought.id)?.reasons).toHaveLength(1)
  })
  it('lets a new operator investigate every question with concrete checks and find its sources',() => {
    const data = understand(snapshot)
    const sources = new Set<string>()
    for (const {thought,belief} of data.threads.values()) {
      expect(belief.targets.length).toBeGreaterThan(0)
      for (const target of belief.targets) expect(data.index.tree.has(target)).toBe(true)
      for (const key of ['alternative','unknown','investigation','trigger'] as const) {
        expect(belief.structure[key]).toBeTruthy()
      }
      const reference = new URL(thought.reference)
      expect(reference.pathname).toContain('atlas-living-systems')
      sources.add(reference.hash)
      const plan = draft(data,world,thought.id)
      const step = plan.steps[0]
      if (!step) throw new Error('No investigation for '+thought.id)
      expect(workError(step)).toBe('')
      expect(step.scope).toBe(belief.structure.investigation)
      expect(step.checks).toEqual(thought.checks)
    }
    expect(sources).toEqual(new Set(['#readiness','#matching','#models','#field','#team','#logic','#assurance']))
  })
  it('retains disputed claims as hypotheses and grants no provider, economic or execution status',() => {
    const value = buildInsightMeasures(snapshot)
    expect(value('architecture','contradictions').value).toBeGreaterThan(0)
    expect(value('planning','importance').value).toBeNull()
    expect(snapshot.links.every(link => link.status==='proposed')).toBe(true)
    expect(docs.some(d => ['brief-event','market','release','review'].includes(d.kind))).toBe(false)
  })
})
