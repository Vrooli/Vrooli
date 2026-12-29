const SEAT_STORAGE_KEY = 'world-seats-v1'
const MAX_STORED_SEATS = 5000

/** Read a bounded, opaque seat placement snapshot. Invalid entries become vacancies. */
export function readStoredSeats(storage: Pick<Storage, 'getItem'>): readonly (string | null)[] {
  try {
    const raw = storage.getItem(SEAT_STORAGE_KEY)
    if (!raw) return []
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    const seats = parsed.slice(0, MAX_STORED_SEATS).map(value =>
      typeof value === 'string' && value.length > 0 ? value.slice(0, 256) : null)
    while (seats.length && seats[seats.length - 1] === null) seats.pop()
    return seats
  } catch {
    return []
  }
}

/** Persist seat placement; unavailable storage must never break the world. */
export function writeStoredSeats(storage: Pick<Storage, 'setItem'>, seats: readonly (string | null)[]) {
  try {
    storage.setItem(SEAT_STORAGE_KEY, JSON.stringify(seats.slice(0, MAX_STORED_SEATS)))
  } catch { /* Storage disabled or full; in-session seating still applies. */ }
}

// A district is a directory, independent of simulated positions. Retain seats
// across roster changes and fill vacancies before allocating another island.
// When a team lookup is supplied, new members first look for a vacancy on an
// island already identified with their team so neighborhoods stay together.
export function seatRoster(
  previous: readonly (string | null)[],
  roster: readonly { id: string }[],
  teamOf?: (id: string) => string | undefined,
) {
  const incoming = new Map(roster.map(actor => [actor.id, actor]))
  const next: (string | null)[] = previous.map(id => id && incoming.delete(id) ? id : null)

  // Determine the team a group of five seats is already associated with.
  const islandTeam = new Map<number, string>()
  if (teamOf) {
    for (let index = 0; index < next.length; index++) {
      const id = next[index]
      if (!id) continue
      const island = Math.floor(index / 5)
      const team = teamOf(id)
      if (team && !islandTeam.has(island)) islandTeam.set(island, team)
    }
  }

  const placeAt = (index: number, id: string) => {
    while (next.length <= index) next.push(null)
    next[index] = id
    const team = teamOf?.(id)
    if (team) {
      const island = Math.floor(index / 5)
      if (!islandTeam.has(island)) islandTeam.set(island, team)
    }
  }
  const firstVacancy = (island?: number) => {
    const start = island === undefined ? 0 : island * 5
    const end = island === undefined ? next.length : Math.min(next.length, island * 5 + 5)
    for (let index = start; index < end; index++) {
      if (!next[index]) return index
    }
    return -1
  }

  const newIds = [...incoming.keys()]
  // Group incoming members by team so the first assignment keeps neighbors
  // together without moving anyone already seated.
  if (teamOf) {
    const teamOrder = new Map<string, number>()
    for (const id of newIds) {
      const team = teamOf(id)
      if (team && !teamOrder.has(team)) teamOrder.set(team, teamOrder.size)
    }
    newIds.sort((a, b) => {
      const teamA = teamOf(a)
      const teamB = teamOf(b)
      const orderA = teamA ? teamOrder.get(teamA) ?? 0 : Number.MAX_SAFE_INTEGER
      const orderB = teamB ? teamOrder.get(teamB) ?? 0 : Number.MAX_SAFE_INTEGER
      return orderA - orderB
    })
  }

  for (const id of newIds) {
    const team = teamOf?.(id)
    let index = -1
    if (team) {
      for (const island of islandTeam.keys()) {
        if (islandTeam.get(island) !== team) continue
        index = firstVacancy(island)
        if (index >= 0) break
      }
    }
    if (index < 0) index = firstVacancy()
    if (index >= 0) placeAt(index, id)
    else placeAt(next.length, id)
  }

  while (next.length && !next[next.length - 1]) next.pop()
  return next.length === previous.length && next.every((id, i) => previous[i] === id) ? previous : next
}

// Use actual words from the full name. Compare against every occupied seat
// on this island so typing in search never renames a visible agent.
export function seatLabels(names: readonly string[]) {
  const words = names.map(name => name.trim().split(/[\s_-]+/u).filter(Boolean))
  const counts = new Map<string, number>()
  for (const parts of words) {
    for (const word of new Set(parts.map(part => part.toLowerCase()))) {
      counts.set(word, (counts.get(word) ?? 0) + 1)
    }
  }
  return words.map((parts, i) => {
    const distinctive = parts.find(word => counts.get(word.toLowerCase()) === 1 && word.length <= 10)
    if (distinctive) return distinctive
    if (parts.length > 1) return parts.map(word => Array.from(word)[0]).join('')
    return names[i]
  })
}

/** Stable team-first ordering for initial seating. Existing seats are kept by seatRoster. */
export function groupRosterByTeam<T extends { id: string }>(
  roster: readonly T[],
  teams: readonly { id: string; memberIds: readonly string[] }[],
): T[] {
  if (!teams.length) return [...roster]
  const byId = new Map(roster.map(actor => [actor.id, actor]))
  const ordered: T[] = []
  const seen = new Set<string>()
  for (const team of teams) {
    for (const id of team.memberIds) {
      const actor = byId.get(id)
      if (!actor || seen.has(id)) continue
      seen.add(id)
      ordered.push(actor)
    }
  }
  for (const actor of roster) {
    if (seen.has(actor.id)) continue
    ordered.push(actor)
  }
  return ordered
}
