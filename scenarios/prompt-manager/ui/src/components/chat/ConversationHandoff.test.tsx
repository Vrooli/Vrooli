import { expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { copyToClipboard } from '@/lib/clipboard'
import { ConversationHandoff } from './ConversationHandoff'

vi.mock('@/lib/clipboard', () => ({ copyToClipboard: vi.fn().mockResolvedValue(undefined) }))

it('copies only the exact membership and original turn on explicit request', async () => {
  render(<ConversationHandoff agentId="ada" teamId="garden" runId="run-1" firstRequestId="first" />)
  fireEvent.click(screen.getByText('Check with another agent'))
  expect(copyToClipboard).not.toHaveBeenCalled()
  fireEvent.click(screen.getByText('Copy command'))
  expect(copyToClipboard).toHaveBeenCalledWith('prompt-manager agent verify-conversation ada --run run-1 --first-request first --team garden --json')
  expect(await screen.findByText('Copied')).toBeVisible()
})

it.each(['-option', 'a b', 'a;echo', 'a\nb', '$(whoami)'])('never makes a command from unsafe argument %s', teamId => {
  const { container } = render(<ConversationHandoff agentId="ada" teamId={teamId} runId="run-1" firstRequestId="first" />)
  expect(container).toBeEmptyDOMElement()
})
