import { uid, type Document, type World } from '../model'
import { curves, isRelease, isSettings, money, settingsFor, type Release } from '../strategy/model'
import { currentComparison, objective } from '../strategy/snapshot'
import { estimatedRelease } from '../systems/graph'
import { changedComparison, comparisons, entry, hasText, isRecord, oneOf, record, strings, title, type ContextIndex, type Evidence, type Understanding } from './records'

export interface Work {
  scope: string; limits: string; checks: string[]
}
export interface Step extends Work {
  id: string; name: string; deps: string[]; path: string; weeks: number; providers: string[]
}
const origins = ['Systems','Compare paths','Investigation'] as const
export interface Plan {
  id: string; origin: typeof origins[number]; subject: string; label: string; at: string
  world: string; revision: number; basis: string; steps: Step[]; warning: string; assumptions?:string[]; shortlist?:string
}
export interface Owner {
  type: 'Agent'|'Person'; name: string; reviewer: string
}
interface Observation {
  number: number; result: string; evidence: string
}
export interface Reply {
  ticket: string; summary: string; replay: string; checks: Observation[]
}
export type Action =
  | {type:'edit'; work:Work}
  | {type:'claim'; owner:Owner; ticket:string}
  | {type:'return'; reply:Reply}
  | {type:'accept'; note:string}
  | {type:'correct'; note:string; ticket:string}
  | {type:'release'; note:string}
export interface Activity {
  id: string; brief: string; step: string; at: string; sequence: number; planSequence?:number; requirements?:string; action: Action
}
export interface Task extends Step {
  owner?: Owner; ticket?: string; submission?: Reply; feedback?: string
  accepted?: {by:string; note:string; at:string; submission:Reply}
  history: Activity[]
}
export interface Board {
  plan: Plan; tasks: Task[]; stale: string
}

const normalized = (s: string) => s.normalize('NFKC').toLowerCase().replace(/[\s\p{Default_Ignorable_Code_Point}]/gu, '')
const valid = (s: unknown, max: number) => typeof s === 'string' && !!normalized(s) && s.length <= max
export function workError(work: Work) {
  if (!valid(work.scope,900) || !valid(work.limits,500) || !work.checks.length) return 'Add scope, limits and at least one check.'
  if (work.checks.length > 8 || work.checks.some(c => !valid(c,400))) return 'Use up to eight checks of 400 characters each.'
  if (new Set(work.checks.map(normalized)).size !== work.checks.length) return 'Give each check a distinct requirement.'
  return ''
}
function isWork(x: unknown): x is Work {
  return isRecord(x) && typeof x.scope === 'string' && typeof x.limits === 'string' && strings(x.checks)
}
function isStep(x: unknown): x is Step {
  return isRecord(x) && typeof x.id === 'string' && typeof x.name === 'string' && typeof x.path === 'string'
    && strings(x.deps) && strings(x.providers) && typeof x.weeks === 'number' && isWork(x) && !workError(x)
}
function isPlan(x: unknown): x is Plan {
  return isRecord(x) && typeof x.id === 'string' && oneOf(origins,x.origin) && typeof x.label === 'string'
    && typeof x.subject === 'string' && typeof x.at === 'string' && typeof x.world === 'string' && typeof x.revision === 'number'
    && typeof x.basis === 'string' && (x.shortlist === undefined || typeof x.shortlist === 'string')
    && (x.assumptions == null || strings(x.assumptions)) && typeof x.warning === 'string' && Array.isArray(x.steps) && x.steps.length > 0
    && x.steps.every(isStep) && !pathError(x.steps)
}
function isOwner(x: unknown): x is Owner {
  return isRecord(x) && (x.type === 'Person' || x.type === 'Agent') && typeof x.name === 'string' && typeof x.reviewer === 'string'
}
function exactKeys(x: Record<string,unknown>, keys: string[]) {
  return Object.keys(x).length === keys.length && keys.every(key => Object.prototype.hasOwnProperty.call(x,key))
}
function isResult(x: unknown): x is Observation {
  return isRecord(x) && exactKeys(x,['number','result','evidence']) && typeof x.number === 'number'
    && typeof x.result === 'string' && typeof x.evidence === 'string'
}
function isReply(x: unknown): x is Reply {
  return isRecord(x) && exactKeys(x,['ticket','summary','replay','checks']) && typeof x.ticket === 'string'
    && typeof x.summary === 'string' && typeof x.replay === 'string' && Array.isArray(x.checks) && x.checks.every(isResult)
}
function isAction(x: unknown): x is Action {
  if (!isRecord(x)) return false
  switch(x.type) {
    case 'edit': return isWork(x.work)
    case 'claim': return isOwner(x.owner) && typeof x.ticket === 'string'
    case 'return': return isReply(x.reply)
    case 'correct': return typeof x.note === 'string' && typeof x.ticket === 'string'
    case 'release':
    case 'accept': return typeof x.note === 'string'
    default: return false
  }
}
function isActivity(x: unknown): x is Activity {
  return isRecord(x) && typeof x.id === 'string' && typeof x.brief === 'string' && typeof x.step === 'string'
    && typeof x.at === 'string' && typeof x.sequence === 'number' && isAction(x.action)
    && (x.requirements === undefined || typeof x.requirements === 'string')
    && (x.planSequence === undefined || typeof x.planSequence === 'number' && Number.isSafeInteger(x.planSequence) && x.planSequence > 0)
}

export function blankReply(task: Task): Reply {
  return {ticket:task.ticket ?? '', summary:'', replay:'',
    checks:task.checks.map((_,i) => ({number:i+1,result:'',evidence:''}))}
}
function replyError(task: Task, reply: Reply) {
  if (!task.ticket || reply.ticket !== task.ticket) return 'This ticket belongs to an old brief. Export the current brief.'
  if (!valid(reply.summary,500) || !valid(reply.replay,900)) return 'Describe the change and how to repeat it.'
  if (reply.checks.length !== task.checks.length || reply.checks.some((v,i) =>
    v.number !== i+1 || !['Pass','Fail'].includes(v.result) || !valid(v.evidence,500))) {
    return 'Keep the numbered checks in order. Include Pass or Fail and an observation for every check.'
  }
  return ''
}
export function parseReply(task: Task, text: string): Reply {
  let parsed: unknown
  try { parsed = JSON.parse(text) } catch { throw new Error('Paste one JSON reply object.') }
  if (!isReply(parsed)) throw new Error('Use only the fields in the reply template.')
  const error = replyError(task, parsed)
  if (error) throw new Error(error)
  return parsed
}

function pathError(steps: Pick<Step,'id'|'deps'>[]) {
  const previous = new Set<string>()
  for (const {id,deps} of steps) {
    if (previous.has(id) || deps.some(dep => !previous.has(dep))) return 'Include each app once, after all its prerequisites.'
    previous.add(id)
  }
  return ''
}
function releaseStep(index: ContextIndex, item: Release): Step {
  const tile = index.tree.byId.get(item.id)
  const name = tile?.name ?? item.id
  const supplied = tile && 'checks' in tile && strings(tile.checks) && tile.checks.length <= 8 ? tile.checks : []
  const checks = supplied.length && !workError({checks:supplied,scope:name,limits:name}) ? [...supplied] : [
    'Replay one complete workflow in ' + name + '. Record the input and resulting change.',
    'Retry the same input and show how ' + name + ' prevents a duplicate change.',
  ]
  if (item.deps.length && checks.length < 8) checks.push('Replay the accepted prerequisite examples, then show how the app handles a missing result.')
  return {
    id:item.id, name, deps:item.deps, providers:item.providers, weeks:item.weeks,
    path:index.tree.path(item.id).slice(0,-1).map(t => t.name).join(' / '),
    scope:(tile?.outcome || tile?.description || 'Demonstrate one complete workflow in ' + name + '.').slice(0,900),
    limits:'Use test data. Keep changes inside the assigned app. Leave production systems untouched.', checks,
  }
}
function comparisonCurrent(index: ContextIndex, world: World, id:string, plan?:Plan) {
  const {active,valid,saved} = comparisons(index)
  const entry = saved.get(id)
  const raw = index.docs.get('comparison/'+id)?.data
  if (!valid || !isRecord(raw) || raw.id !== id || !strings(raw.path)) return false
  // Legacy orders carried only an ID and a path. A failed financial replay
  // must never be treated as an order with no economic claims.
  if (!entry && !exactKeys(raw,['id','path'])) return false
  const path = raw.path
  if (plan && (path.length !== plan.steps.length || plan.steps.some((step,i) => step.id !== path[i]))) return false
  if (entry && (entry !== raw || !currentComparison(entry,world,active))) return false
  // An older plan may lack a shortlist. Its saved comparison still pins the original inputs.
  return !plan || (plan.shortlist === undefined ? !!entry : plan.shortlist === active)
}

function planBasis(plan: Plan, data: Understanding) {
  const {index} = data
  if (plan.origin === 'Investigation') {
    const thread = data.threads.get(plan.subject)
    return thread ? index.basis(thread,plan.id) + index.stamp('resolution',thread.latest?.id ?? '') : ''
  }
  const comparing = plan.origin === 'Compare paths'
  const refs = [comparing ? index.stamp('comparison',plan.subject) : index.stamp('preference','forecast')]
  // Reproduce the original basis when reading pre-signature plans. New plans use
  // the active shortlist for competitors and the full evidence on the assigned path.
  if (comparing && plan.shortlist === undefined) for (const doc of index.docs.values()) {
    if (doc.kind !== 'release') continue
    refs.push(index.stamp('release',doc.id))
    if (isRelease(doc.data) && doc.data.pool) refs.push(index.stamp('market',doc.data.pool))
  }
  refs.push(...index.targets(plan.steps.map(step => step.id)))
  return JSON.stringify([...new Set(refs)].sort())
}
export function draft(data: Understanding, world: World, subject: string): Plan {
  const {index} = data
  const {docs,tiles} = index.snapshot
  const plan: Plan = {id:uid(),origin:'Systems',subject,label:'',at:new Date().toISOString(),
    world:world.id,revision:world.revision,basis:'',steps:[],warning:''}
  const thread = data.threads.get(subject)
  const comparison = index.docs.get('comparison/'+subject)?.data
  if (thread) {
    if (index.comparison(thread.thought,world)?.current === false) throw new Error(changedComparison)
    plan.origin = 'Investigation'
    plan.label = title(thread)
    const suggested = thread.thought.checks
    const checked = suggested && !workError({scope:plan.label,limits:plan.label,checks:suggested})
    plan.steps = [{
      id:subject, name:plan.label, deps:[], weeks:0, providers:[], path:'Understanding',
      scope:thread.belief.structure.investigation || thread.belief.structure.unknown || 'Compare the proposed change with the current approach. Edit the scope to include the question you want answered.',
      limits:'Investigate one claim. Use available project records. Keep private material inside the workspace.',
      checks:checked ? [...suggested] : [
        'Identify the strongest supporting observation and give its source and date.',
        'Test a competing explanation. Show conflicting evidence and what remains unknown.',
        'Propose a revision and name the result that would change your recommendation.',
      ],
    }]
  } else {
    let items: Release[]
    let settings = settingsFor(docs)
    if (index.docs.has('comparison/'+subject)) {
      if (!isRecord(comparison) || !strings(comparison.path) || !comparison.path.length ||
          !comparisonCurrent(index,world,subject)) throw new Error(changedComparison)
      plan.shortlist = comparisons(index).active
      plan.origin = 'Compare paths'
      plan.label = typeof comparison.name === 'string' ? comparison.name : 'Saved comparison'
      if (isSettings(comparison.settings)) settings = comparison.settings
      items = comparison.path.map(id => {
        const item = index.docs.get('release/'+id)?.data
        if (!isRelease(item) || !index.tree.has(id)) throw new Error('An app left this path. Compare the current shortlist again.')
        return item
      })
    } else {
      const estimate = estimatedRelease(docs,tiles,subject)
      if (estimate.error || !estimate.items.length) throw new Error(estimate.error ?? 'Choose an app on the shortlist.')
      items = estimate.items
      plan.label = index.tree.byId.get(subject)?.name ?? subject
    }
    const error = pathError(items)
    if (error) throw new Error(error)
    const warnings: string[] = []
    const priced = items.filter(r => !r.costUnknown)
    const cost = priced.reduce((n,r) => n+r.cost,0)
    const missingCost = priced.length < items.length
    const end = items.reduce((n,r) => n+r.weeks,settings.delay)
    plan.assumptions = [
      `One crew · finish in week ${end} of ${settings.horizon}`,
      (missingCost ? 'Build cost incomplete' : money(cost,true)+' build')+' · '+money(settings.budget,true)+' limit · USD',
    ]
    if (plan.origin==='Compare paths') {
      const names = (ids:string[]) => ids.map(id => index.tree.byId.get(id)?.name ?? id).join(', ')
      plan.assumptions.push([objective(settings), (curves[settings.curve] ?? 'Unknown')+' substitution',
        settings.first && 'Start with '+names([settings.first]),
        settings.require && 'Must deliver '+names([settings.require]),
        settings.ignore ? 'Exclude missing receipts' : 'Missing receipts assumed zero',
      ].filter(Boolean).join(' · '))
      if (isRecord(comparison) && strings(comparison.lost) && comparison.lost.length) {
        plan.assumptions.push('Zero sales from '+names(comparison.lost))
      }
    }
    if (missingCost) warnings.push('missing build costs')
    if (cost > settings.budget) warnings.push('over budget')
    if (end > settings.horizon) warnings.push('outside the time limit')
    if (warnings.length) plan.warning = 'This path is '+warnings.join(' and ')+'. Revisit the constraints before scheduling.'
    plan.steps = items.map(item => releaseStep(index,item))
  }
  plan.basis = planBasis(plan,data)
  return plan
}
function staleReason(plan: Plan, data: Understanding, world: World) {
  if (plan.world !== world.id) return 'This plan was prepared in a different world.'
  if (plan.origin !== 'Investigation') for (const step of plan.steps) {
    const current = data.index.docs.get('release/'+step.id)?.data
    if (!isRelease(current) || !data.index.tree.has(step.id)) return step.name+' left the shortlist.'
    if (step.weeks !== current.weeks) return step.name+' changed from '+String(step.weeks)+' to '+String(current.weeks)+' weeks.'
    if (current.deps.length !== step.deps.length || current.deps.some(id => !step.deps.includes(id))) {
      return step.name+' has different prerequisites. Revisit the release before assigning work.'
    }
  }
  if (plan.origin==='Investigation') {
    const thought = data.threads.get(plan.subject)?.thought
    if (thought && data.index.comparison(thought,world)?.current === false) return changedComparison
  }
  if (plan.origin==='Compare paths' && !comparisonCurrent(data.index,world,plan.subject,plan)) return changedComparison
  if (plan.basis === planBasis(plan,data)) return ''
  return plan.origin === 'Investigation' ? 'The thought, its evidence, a linked system or a prerequisite changed.' :
    'The path, release assumptions, providers or contract evidence changed.'
}

export function waiting(board: Board, task: Task) {
  return board.tasks.filter(t => task.deps.includes(t.id) && !t.accepted)
}
export function conflict(all: Board[], board: Board, task: Task) {
  return all.find(b => b.plan.id !== board.plan.id && !b.stale && b.tasks.some(t => t.id === task.id && t.owner && !t.accepted))
}
export function state(all: Board[], board: Board, task: Task) {
  if (board.stale) return 'Read only'
  if (task.accepted) return 'Accepted'
  if (task.submission) return 'In review'
  if (task.feedback) return 'Changes requested'
  if (task.owner) return 'Claimed'
  if (waiting(board,task).length) return 'Blocked'
  if (conflict(all,board,task)) return 'Claimed elsewhere'
  return 'Ready to claim'
}

/** Replaying stored events uses the same checks as the form. A malformed stream can
 * be inspected but cannot admit a claim, unlock prerequisites, or approve a reply. */
function validate(action: Action, board: Board, task: Task) {
  if (task.accepted) return 'This work has already been accepted.'
  if (action.type === 'edit') return task.owner ? 'Release the claim first.' : workError(action.work)
  if (action.type === 'claim') {
    if (!hasText(action.ticket) || task.owner || waiting(board,task).length) return 'This step is unavailable.'
    const {name,reviewer} = action.owner
    if (!valid(name,80) || !valid(reviewer,80) || normalized(name) === normalized(reviewer)) return 'Provide two different names for ownership and review.'
    return ''
  }
  if (!task.owner) return 'Claim the brief first.'
  if (action.type === 'return') return task.submission ? 'A return is already in review.' : replyError(task,action.reply)
  if (!valid(action.note,900)) return 'Give a reason for this decision.'
  if (action.type === 'release') return ''
  if (!task.submission) return 'Save the evidence before reviewing it.'
  if (action.type === 'accept' && task.submission.checks.some(c => c.result !== 'Pass')) return 'Every check must pass before acceptance.'
  if (action.type === 'correct' && (!hasText(action.ticket) || action.ticket === task.submission.ticket)) return 'A correction requires a fresh ticket.'
  return ''
}
// Numbered results only make sense against the exact ordered checks issued.
// Retain readable event histories from before the binding was introduced.
function requirements(task: Task) {
  return JSON.stringify([task.id,task.scope,task.limits,task.checks,task.deps,task.providers])
}
function apply(board: Board, event: Activity) {
  const task = board.tasks.find(t => t.id === event.step)
  if (!task || event.sequence !== task.history.length+1 || validate(event.action,board,task)) return false
  if (event.requirements !== undefined && event.requirements !== requirements(task)) return false
  const a = event.action
  switch(a.type) {
    case 'edit': task.scope = a.work.scope; task.limits = a.work.limits; task.checks = a.work.checks; break
    case 'claim': task.owner = a.owner; task.ticket = a.ticket; break
    case 'return': task.submission = a.reply; delete task.feedback; delete task.ticket; break
    case 'correct': task.feedback = a.note; task.ticket = a.ticket; delete task.submission; break
    case 'release': delete task.ticket; delete task.owner; delete task.submission; delete task.feedback; break
    case 'accept': {
      if (!task.owner || !task.submission) return false
      task.accepted = {by:task.owner.reviewer,note:a.note,at:event.at,submission:task.submission}
      delete task.submission
      break
    }
  }
  task.history.push(event)
  return true
}
// Only events replayed in sequence may establish a claim or an acceptance. Ignore any derived
// task state supplied in the original step, including imported worksheet fields.
function freshTask(step: Step): Task {
  const {id,name,deps,path,weeks,providers,scope,limits,checks} = step
  return {id,name,deps,path,weeks,providers,scope,limits,checks,history:[]}
}

function replay(board:Board, documents:Document[], inherited:boolean) {
  const timeline: {event: Activity; revision:number}[] = []
  for (const {data,id,revision} of documents) {
    if (!isActivity(data) || id !== data.id) return false
    timeline.push({event:data,revision:revision ?? 0})
  }
  const order = new Map(board.tasks.map((task,i) => [task.id,i]))
  timeline.sort((a,b) => {
    if (a.revision !== b.revision) return a.revision - b.revision
    // Forked documents share revision 1 even after repeated forks. New events
    // carry a plan-wide sequence that survives loss of the source revision.
    if (a.event.planSequence || b.event.planSequence) return (a.event.planSequence ?? 0) - (b.event.planSequence ?? 0)
    if (!inherited || a.revision !== 1) return 0
    // Legacy events have only a per-step sequence. A validated plan already
    // orders prerequisites before dependents. The inherited record stays read-only.
    return (order.get(a.event.step) ?? -1) - (order.get(b.event.step) ?? -1) || a.event.sequence - b.event.sequence
  })
  let numbered = false
  for (const [i,{event}] of timeline.entries()) {
    if (event.planSequence !== undefined) numbered = true
    if (numbered && event.planSequence !== i+1) return false
    if (!apply(board,event)) return false
  }
  return true
}

function issuedTicket(action: Action) {
  return action.type === 'claim' || action.type === 'correct' ? action.ticket : undefined
}
// Stale work can become relevant again when an assumption is reversed. A
// subsequent assignment must still take precedence, even after it is released.
// Only the server revision orders claims across plans. Imported ties are held.
function retireSupersededClaims(boards: Board[], index: ContextIndex, world: World) {
  const latest = new Map<string,{revision:number; plan:string}>()
  const issued = new Map<Task, number>()
  for (const board of boards) {
    if (board.plan.world !== world.id) continue
    for (const task of board.tasks) {
      const claim = [...task.history].reverse().find(event => event.action.type === 'claim')
      if (!claim) continue
      const revision = index.docs.get('brief-event/'+claim.id)?.revision ?? 0
      issued.set(task,revision)
      const previous = latest.get(task.id)
      if (!previous || revision > previous.revision) latest.set(task.id,{revision,plan:board.plan.id})
      else if (revision === previous.revision) previous.plan = ''
    }
  }
  for (const board of boards) {
    if (board.stale) continue
    for (const task of board.tasks) {
      const last = latest.get(task.id)
      if (!task.owner || task.accepted || !last || last.plan === board.plan.id) continue
      board.stale = last.revision === issued.get(task)
        ? 'Two claims for '+task.name+' share one revision. Review the assignments before issuing a new plan.'
        : 'A newer claim replaced this assignment for '+task.name+'. Review the saved work plans.'
      break
    }
  }
}

export function projectBoards(data: Understanding, world: World) {
  const boards: Board[] = []
  const events = new Map<string,Document[]>()
  const tickets = new Map<string,string>()
  const ambiguous = new Set<string>()
  let unreadable = 0
  for (const doc of data.index.docs.values()) {
    if (doc.kind === 'brief-event') {
      if (!isRecord(doc.data) || typeof doc.data.brief !== 'string') { unreadable++; continue }
      if (isActivity(doc.data)) {
        const ticket = issuedTicket(doc.data.action)
        if (ticket) {
          const first = tickets.get(ticket)
          if (first) {
            ambiguous.add(first)
            ambiguous.add(doc.data.brief)
          }
          tickets.set(ticket, doc.data.brief)
        }
      }
      const list = events.get(doc.data.brief) ?? []
      list.push(doc)
      events.set(doc.data.brief,list)
    }
  }
  for (const doc of data.index.docs.values()) {
    const plan = doc.data
    if (doc.kind !== 'brief') continue
    if (!isPlan(plan) || plan.id !== doc.id) { unreadable++; continue }
    const board = {plan, tasks:plan.steps.map(freshTask),stale:staleReason(plan,data,world)}
    if (ambiguous.has(plan.id)) {
      board.stale = 'One ticket was issued more than once. Review the work history and issue a fresh brief.'
    } else if (!replay(board,events.get(plan.id) ?? [],plan.world !== world.id)) {
      board.stale = 'A work record is missing or invalid. Inspect the world history before proceeding.'
    }
    boards.push(board)
    events.delete(plan.id)
  }
  retireSupersededClaims(boards,data.index,world)
  return {boards:boards.sort((a,b) => b.plan.at.localeCompare(a.plan.at)), unreadable:unreadable+events.size}
}
export function advance(all: Board[], board: Board, task: Task, action: Action) {
  if (board.stale) throw new Error(board.stale)
  if (action.type === 'claim' && conflict(all,board,task)) throw new Error('Another path has an open claim for this work.')
  const ticket = issuedTicket(action)
  if (ticket && all.some(b => b.tasks.some(t => t.history.some(e => issuedTicket(e.action) === ticket)))) {
    throw new Error('Use a fresh ticket. This ticket belongs to a previous claim or correction.')
  }
  const error = validate(action,board,task)
  if (error) throw new Error(error)
  const activity: Activity = {id:uid(),at:new Date().toISOString(),brief:board.plan.id,step:task.id,
    requirements:requirements(task),sequence:task.history.length+1,planSequence:1+board.tasks.reduce((sum,t) => sum+t.history.length,0),action}
  const changes: Document[] = [record('brief-event',activity)]
  if (action.type === 'accept' && board.plan.origin === 'Investigation' && task.submission) {
    const evidence: Evidence = {
      ...entry(board.plan.subject), brief:board.plan.id, source:'Contributor review · '+(task.owner?.reviewer ?? ''),
      stance:'Inconclusive', expires:'', finding:task.submission.summary+'\n'+task.submission.checks.map(c => c.evidence).join('\n'),
    }
    changes.push(record('evidence',evidence))
  }
  return changes
}
