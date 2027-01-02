import { describe, expect, it } from 'vitest'

import { EdgeKindSchema, HealthScoreSchema } from '../graph.schema'

describe('HealthScoreSchema', () => {
  it('defaults omitted zero-valued protobuf scores', () => {
    const score = HealthScoreSchema.parse({
      nodeId: 'cli:external-tool',
      factors: {},
      messages: [],
    })

    expect(score.score).toBe(0)
  })
})

it('accepts explicit skill declarations from the graph owner', () => {
  expect(EdgeKindSchema.parse('declared-skill')).toBe('declared-skill')
})
