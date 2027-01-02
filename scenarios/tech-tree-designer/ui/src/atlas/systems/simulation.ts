// Pure and executable in the UI, the proof replay and offline checks. Never
// interpret user-authored text as code or call the provider during a sketch.
export function simulate(guard: boolean, missing: boolean) {
  if (!missing) return 'Passed'
  return guard ? 'Held' : 'Counterexample'
}

export const faults = {
  normal: 'Normal request', missing: 'Evidence missing', outage: 'Provider outage',
  lost: 'Receipt lost on retry', duplicate: 'Duplicate request',
}

export type Fault = keyof typeof faults
export interface Contract {
  id: string
  revision: number
  mode: 'handoff' | 'review' | 'reservation'
  actor: string
  operation: string
  item: string
  rule: string
  guard: boolean
  required: string
  provided: string
  payload: string
  owner: string
  capacity: number
  deduplicate: boolean
}

export type Outcome = 'Passed' | 'Held' | 'Counterexample' | 'Blocked'
export interface Trace {
  result: Outcome
  request: unknown
  events: string[]
  writes: number
  remaining?: number
}

export function example(id: string, mode: Contract['mode'], owner = ''): Contract {
  const common = {
    id, mode, owner, revision: 0, guard: true, capacity: 2, deduplicate: true,
    required: 'requestId:string, units:number', provided: 'requestId:string, units:number',
    payload: '{"requestId":"a-17","units":1}',
  }
  switch (mode) {
    case 'handoff': return {
      ...common, actor: 'Instructor', operation: 'Transfer control', item: 'Seat 04',
      rule: 'Do not grant B control until A’s revocation is confirmed.',
    }
    case 'review': return {
      ...common, actor: 'Reviewer', operation: 'Approve request', item: 'Request 07',
      rule: 'Require review before approval.',
    }
    case 'reservation': return {
      ...common, actor: 'Planner', operation: 'Reserve', item: 'Capacity',
      rule: 'Only debit once per request ID.',
    }
  }
}

function fields(value: string) {
  const parsed = new Map<string, string>()
  for (const field of value.split(',')) {
    const parts = /^([a-zA-Z][a-zA-Z0-9_]{0,48}):(string|number|boolean)$/.exec(field.trim())
    const key = parts?.[1]
    const type = parts?.[2]
    if (!key || !type || parsed.has(key)) throw new Error('Use unique fields such as units:number. Types are string, number and boolean.')
    parsed.set(key, type)
  }
  return parsed
}

function reservation(c: Contract) {
  const required = fields(c.required)
  const provided = fields(c.provided)
  if (!c.owner.trim()) throw new Error('Enter the proposed provider.')
  if (!Number.isInteger(c.capacity) || c.capacity < 0 || c.capacity > 999999) {
    throw new Error('Use a whole starting capacity from 0 to 999999.')
  }
  let request: unknown
  try { request = JSON.parse(c.payload) } catch { throw new Error('The example request must be valid JSON.') }
  if (!request || typeof request !== 'object' || Array.isArray(request)) throw new Error('Supply one request object.')
  const values = new Map<string, unknown>(Object.entries(request))
  for (const [key, type] of required) {
    if (provided.get(key) !== type) throw new Error(key + ' requires ' + type + '. Provider offers ' + (provided.get(key) ?? 'no field') + '.')
    if (typeof values.get(key) !== type) throw new Error('Request field ' + key + ' must be ' + type + '.')
  }
  const units = values.get('units')
  const id = values.get('requestId')
  if (required.get('requestId') !== 'string' || typeof id !== 'string' || !id.trim() ||
      required.get('units') !== 'number' || typeof units !== 'number' || !Number.isSafeInteger(units) || units < 1) {
    throw new Error('Include requestId:string and units:number with a nonempty ID and positive whole units.')
  }
  return {request, units}
}

export function run(c: Contract, fault: Fault): Trace {
  const events = [c.actor + ' · ' + c.operation + ' · ' + c.item]
  const missing = fault === 'missing'
  const seat = c.mode === 'handoff'
  let request: unknown = seat
    ? {seat: c.item, from: 'A', to: 'B', revokedRunReceipt: missing ? null : 'run-A'}
    : {item: c.item, verified: !missing}
  let remaining: number | undefined
  let units = 0
  let writes = 0
  const finish = (result: Outcome): Trace => ({result, events, request, writes, remaining})
  try {
    if (![c.actor, c.operation, c.item, c.rule].every(text => text.trim())) throw new Error('Enter a role, action, item and rule.')
    if (c.mode === 'reservation') {
      const input = reservation(c)
      request = input.request
      units = input.units
      remaining = c.capacity
      events.push(`Binding matched · ${c.owner} · ${remaining} available`)
    }
  } catch (error) {
    events.push(error instanceof Error ? error.message : 'Check the operation fields.')
    return finish('Blocked')
  }
  if (fault === 'outage') {
    events.push('Provider unavailable · no write')
    return finish('Held')
  }
  if (seat) events.push('Return requested for run A')
  const result = simulate(c.guard, missing)
  events.push((seat ? missing ? 'Receipt lost' : 'Receipt confirmed' : missing ? 'Evidence missing' : 'Evidence supplied') +
    (c.guard ? '' : ' · check bypassed'))
  if (result === 'Held') {
    events.push(seat ? 'Grant paused · reconcile run A first' : 'Held for review · no change')
    return finish('Held')
  }
  const apply = () => {
    if (writes && c.deduplicate) {
      events.push('Replay the stored receipt · no change')
      return
    }
    if (remaining !== undefined) {
      if (units > remaining) {
        events.push('Refuse · insufficient capacity')
        return
      }
      remaining -= units
      events.push(`Reserve ${units} · ${remaining} left`)
    } else {
      events.push(seat ? 'Learner B has control' : 'Request approved')
    }
    writes++
  }
  apply()
  if (writes && (fault === 'lost' || fault === 'duplicate')) {
    events.push(fault === 'lost' ? 'Acknowledgement lost · repeat the same ID' : 'Duplicate delivery')
    apply()
  }
  return finish(writes > 1 ? 'Counterexample' : writes ? result : 'Held')
}
