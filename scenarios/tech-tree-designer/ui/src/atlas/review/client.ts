import { createClient } from '@connectrpc/connect'
import { ReviewService, type Proposal, type ProposalSummary } from '@vrooli/proto-types/tech-tree-designer/v1/review/review_pb'

import { transport } from '../../api/client'
import { uid, type Change, type World } from '../model'

export const reviews = createClient(ReviewService, transport)

export function pinned(summary: ProposalSummary | undefined) {
  if (!summary) throw new Error('The proposal has no revision.')
  return summary.id + '@' + String(summary.revision)
}

export function reference(focus: string) {
  const [id, revision, extra] = focus.split('@')
  if (!id || extra !== undefined || (revision !== undefined && !/^[1-9]\d*$/.test(revision))) {
    throw new Error('This proposal link has no valid revision.')
  }
  return { id, revision: Number(revision ?? 0) }
}

export async function proposeChanges(world: World, changes: Change[], title: string) {
  const proposal = await reviews.reviseProposal({
    id: uid(), requestId: uid(), worldId: world.id, worldRevision: world.revision,
    title,
    entries: changes.map(change => ({
      path: ['atlas', change.kind, change.id].join('/'),
      remove: change.remove,
      text: change.remove ? undefined : JSON.stringify(change.data),
    })),
  })
  return pinned(proposal.summary)
}

export async function content(path: string, proposal?: Proposal, base = false, signal?: AbortSignal) {
  const { id, revision } = proposal ? reference(pinned(proposal.summary)) : { id: '', revision: 0 }
  const request = { path, id, revision, base }
  const result = await reviews.readContent(request, { signal })
  let text = result.text
  let offset = result.nextOffset
  while (offset) {
    const next = await reviews.readContent({ ...request, expectedDigest: result.digest, offset }, { signal })
    text += next.text
    offset = next.nextOffset
  }
  return { text, baseDigest: result.digest, baseMode: result.mode, absent: result.absent }
}
