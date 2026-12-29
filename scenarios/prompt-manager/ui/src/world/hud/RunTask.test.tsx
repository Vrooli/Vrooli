import { cleanup } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { render, screen, fireEvent } from '@/test-utils/renderWithProviders'
import { getRunTask } from '@/lib/api/heartbeat'
import { RunTask } from './RunTask'

vi.mock('@/lib/api/heartbeat', () => ({ getRunTask: vi.fn() }))
const runId = '65cd25dd-812a-49be-b363-e5c0ae985c41'
const taskId = '27826024-3230-4939-8512-59041dc1efdf'
const currentRunId = '4db0f26c-2520-453c-85f7-c9765886a6a2'
const task = { $typeName:'vrooli.prompt_manager.v1.heartbeat.RunTask', runId, taskId, currentRunId,
  title:'Draft notes', status:'TASK_STATUS_NEEDS_REVIEW' } as const
afterEach(() => { cleanup(); vi.resetAllMocks() })

it('reads only on demand and distinguishes the current attempt from the reported one', async () => {
  vi.mocked(getRunTask).mockResolvedValue(task)
  render(<RunTask scope="owner" runId={runId} taskId={taskId} />)
  expect(getRunTask).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', {name:'Execution task'}))
  expect(await screen.findByText('Draft notes')).toBeVisible()
  expect(screen.getByText('needs review')).toBeVisible()
  expect(screen.getByRole('link')).toHaveAttribute('href','/runs/'+currentRunId)
})

it.each([{runId:currentRunId},{taskId:currentRunId},{currentRunId:'../bad'}])('rejects a changed identity and allows retry %o',async change => {
  vi.mocked(getRunTask).mockResolvedValueOnce({...task,...change}).mockResolvedValueOnce({...task,currentRunId:runId})
  render(<RunTask scope="owner" runId={runId} taskId={taskId} />)
  fireEvent.click(screen.getByRole('button', {name:'Execution task'}))
  expect(await screen.findByRole('alert')).toBeVisible()
  expect(screen.queryByText('Draft notes')).toBeNull()
  fireEvent.click(screen.getByRole('button', {name:'Retry task'}))
  expect(await screen.findByText('This run')).toBeVisible()
  expect(screen.queryByRole('link')).toBeNull()
})
