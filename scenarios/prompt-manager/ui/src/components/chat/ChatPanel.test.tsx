import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { ChatPanel } from './ChatPanel'

function transcript(length: number) {
  return <ChatPanel events={Array.from({ length }, (_, sequence) => ({
    id: String(sequence), sequence, runId: 'run', eventType: 'message',
    timestamp: '2026-12-14T14:26:00Z', data: { role: 'assistant', content: 'Message ' + String(sequence) },
  }))} run={null} eventsLoading={false} onContinue={vi.fn()} agentName="Pip" />
}

describe('ChatPanel', () => {
  it('offers observed activity separately from the conversation', () => {
    render(<ChatPanel events={[]} run={{ id: 'run', taskId: 'task', status: 'running' }} eventsLoading={false}
      activity={[{ id: 'a', sequence: 1, timestamp: '2026-12-14T14:26:00Z', label: 'Tool requested' }]}
      onContinue={vi.fn()} />)
    fireEvent.click(screen.getByText('Activity · 1 observed'))
    expect(screen.getByText(/Tool requested/)).toBeVisible()
    expect(screen.getByText(/details may be incomplete/)).toBeVisible()
  })
  it('holds earlier messages in place until the reader returns to live', () => {
    const view = render(transcript(70))
    const history = screen.getByRole('region', { name: 'Conversation history' })
    Object.defineProperties(history, { scrollHeight: { value: 900 }, clientHeight: { value: 200 } })
    expect(screen.getAllByRole('article')).toHaveLength(60)
    fireEvent.scroll(history, { target: { scrollTop: 0 } })
    fireEvent.click(screen.getByText('Show earlier messages'))
    expect(screen.getByText('Message 0')).toBeVisible()
    view.rerender(transcript(72))
    expect(history.scrollTop).toBe(0)
    expect(screen.getByText('2 new')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: /Jump to live/ }))
    expect(history).toHaveFocus()
    expect(screen.queryByText('Message 0')).toBeNull()
    expect(screen.getByText('Message 71')).toBeVisible()
    expect(screen.queryByText('2 new')).toBeNull()
  })

  it('keeps composition and line breaks separate from a send', async () => {
    const send = vi.fn().mockResolvedValue(true)
    render(<ChatPanel events={[]} run={null} eventsLoading={false} onContinue={send} canStart onStart={send} agentName="Pip" />)
    const field = screen.getByRole('textbox', { name: 'Message Pip' })
    fireEvent.change(field, { target: { value: '你好' } })
    fireEvent.keyDown(field, { key: 'Enter', isComposing: true })
    fireEvent.keyDown(field, { key: 'Enter', shiftKey: true })
    expect(send).not.toHaveBeenCalled()
    fireEvent.keyDown(field, { key: 'Enter' })
    expect(send).toHaveBeenCalledTimes(1)
    expect(send).toHaveBeenCalledWith('你好')
    await waitFor(() => expect(field).toHaveValue(''))
  })
})

it('separates drafts by membership and run and clears only an accepted message', async () => {
  sessionStorage.clear()
  const send = vi.fn().mockResolvedValueOnce(false).mockResolvedValue(true)
  const pane = (draftIdentity: string, id: string) => <ChatPanel draftIdentity={draftIdentity}
    run={{ id, taskId: 'task', status: 'completed', actions: { canContinue: true, canStop: false, canRetry: false,
      canDelete: false, canInvestigate: false, canApplyInvestigation: false } }}
    events={[]} eventsLoading={false} onContinue={send} />
  const view = render(pane('garden', 'a'))
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'My draft' } })
  fireEvent.click(screen.getByRole('button', { name: 'Send message' }))
  await waitFor(() => expect(screen.getByRole('textbox')).toBeEnabled())
  view.rerender(pane('garden', 'b'))
  expect(screen.getByRole('textbox')).toHaveValue('')
  view.rerender(pane('other', 'a'))
  expect(screen.getByRole('textbox')).toHaveValue('')
  view.rerender(pane('garden', 'a'))
  expect(screen.getByRole('textbox')).toHaveValue('My draft')
  fireEvent.click(screen.getByRole('button', { name: 'Send message' }))
  await waitFor(() => expect(screen.getByRole('textbox')).toHaveValue(''))
  expect(sessionStorage.length).toBe(0)
})

it('keeps the draft private until review succeeds and the operator explicitly sends', async () => {
  const send = vi.fn().mockResolvedValue(true)
  const preview = vi.fn().mockRejectedValueOnce(new Error('private failure'))
    .mockResolvedValue({ profileKey:'member.test',roleRef:'coding',maxTurns:12 })
  render(<ChatPanel events={[]} run={null} eventsLoading={false} onContinue={send} canStart onStart={send}
    agentId="pip" teamId="garden" previewStart={preview} />)
  fireEvent.change(screen.getByRole('textbox'),{target:{value:'private draft'}})
  fireEvent.click(screen.getByRole('button',{name:'Review message'}))
  await screen.findByRole('alert')
  expect(screen.queryByText('Start and send')).toBeNull()
  expect(preview).toHaveBeenCalledWith('pip','garden',expect.any(AbortSignal))
  fireEvent.click(screen.getByText('Check again'))
  await screen.findByText('member.test')
  fireEvent.click(screen.getByText('Edit message'))
  expect(screen.getByRole('textbox')).toHaveValue('private draft')
  expect(send).not.toHaveBeenCalled()
  fireEvent.keyDown(screen.getByRole('textbox'),{key:'Enter'})
  fireEvent.click(await screen.findByText('Start and send'))
  expect(send).toHaveBeenCalledWith('private draft', JSON.stringify({ profileKey:'member.test',roleRef:'coding',maxTurns:12 }))
  await waitFor(() => expect(screen.getByRole('textbox')).toHaveValue(''))
})

it('copies the response text and reports clipboard failures', async () => {
  const writeText = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error('denied'))
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
  render(transcript(2))
  fireEvent.click(screen.getAllByRole('button', { name: 'Copy response' })[0]!)
  await waitFor(() => expect(screen.getByRole('button', { name: 'Copied response' })).toBeVisible())
  expect(writeText).toHaveBeenCalledWith('Message 0')
  fireEvent.click(screen.getByRole('button', { name: 'Copy response' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t copy')
})
