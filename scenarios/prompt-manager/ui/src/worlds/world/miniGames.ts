export type MiniGameWorld = 'meadow' | 'orbit' | 'honeywood'

export interface MiniGameMeta {
  world: MiniGameWorld
  title: string
  intro: string
  hint: string
}

export const miniGameMeta: Record<MiniGameWorld, MiniGameMeta> = {
  meadow: {
    world: 'meadow',
    title: 'Firefly Echo',
    intro: 'A secret firefly dance hides among the reeds. Repeat each glowing pattern to bring the meadow lights home.',
    hint: 'Watch the fireflies, then tap them in the same order.',
  },
  orbit: {
    world: 'orbit',
    title: 'Constellation Match',
    intro: 'A forgotten star chart drifted past the observatory. Pair its hidden constellation signs to restore the map.',
    hint: 'Turn over two stars at a time and match the same sign.',
  },
  honeywood: {
    world: 'honeywood',
    title: 'Honeycomb Hunt',
    intro: 'The orchard bees hid three golden honey cells before the autumn fair. Find them all without waking the hive.',
    hint: 'Tap honeycomb cells to discover where the honey is hidden.',
  },
}

export const fireflyLabels = ['Clover', 'Dew', 'Maple', 'Moon'] as const

function randomIndex(random: () => number, length: number) {
  const value = Math.floor(random() * length)
  return Math.min(length - 1, Math.max(0, value))
}

export function nextFireflySequence(previous: readonly number[] = [], random: () => number = Math.random): number[] {
  if (previous.length === 0) {
    const first = randomIndex(random, 4)
    let second = randomIndex(random, 4)
    if (second === first) second = (first + 1) % 4
    return [first, second]
  }
  return [...previous, randomIndex(random, 4)]
}

export function createConstellationDeck(random: () => number = Math.random): string[] {
  const cards = ['✦', '✦', '✧', '✧', '❖', '❖']
  for (let index = cards.length - 1; index > 0; index--) {
    const swap = randomIndex(random, index + 1)
    const value = cards[index]
    cards[index] = cards[swap] ?? value ?? ''
    cards[swap] = value ?? ''
  }
  return cards
}

export function createHoneyCells(random: () => number = Math.random, count = 3): number[] {
  const cells = Array.from({ length: 9 }, (_, index) => index)
  for (let index = cells.length - 1; index > 0; index--) {
    const swap = randomIndex(random, index + 1)
    const value = cells[index]
    cells[index] = cells[swap] ?? value ?? 0
    cells[swap] = value ?? 0
  }
  return cells.slice(0, Math.min(9, Math.max(1, count))).sort((a, b) => a - b)
}
