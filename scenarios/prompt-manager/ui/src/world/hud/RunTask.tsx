import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { ArrowUpRight, ChevronDown, ChevronUp } from 'lucide-react'
import { Link } from 'react-router-dom'
import { runDetailPath } from '@/app/routes/route-paths'
import { getRunTask } from '@/lib/api/heartbeat'
import { isOwnerId } from '@/services/runIdentity'

interface Props { scope: string; runId: string; taskId: string }

export function RunTask({ scope, runId, taskId }: Props) {
  const [open, setOpen] = useState(false)
  const query = useQuery({
    queryKey: ['world','run-task',scope,runId,taskId],
    enabled: open, gcTime: 0, retry: false, refetchOnWindowFocus: false,
    queryFn: async ({signal}) => {
      const task = await getRunTask(runId, signal)
      if (task.runId !== runId || task.taskId !== taskId ||
          (task.currentRunId && !isOwnerId(task.currentRunId))) throw new Error('Unverified task')
      return task
    },
  })
  const task = query.data
  const other = task?.currentRunId && task.currentRunId !== runId
  return <section className="pm-run-task">
    <h3><button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>
      Execution task {open ? <ChevronUp /> : <ChevronDown />}
    </button></h3>
    {open && (query.isFetching ? <p role="status">Checking the task…</p>
      : query.isError || !task ? <>
        <p role="alert">Couldn’t verify this task with Agent Manager.</p>
        <button type="button" onClick={() => void query.refetch()}>Retry task</button>
      </> : <>
        <strong><bdi>{task.title || 'Untitled task'}</bdi></strong>
        <dl>
          <div><dt>Task status</dt><dd>{task.status.toLowerCase().replace(/^task_status_/, '').replace(/_/g,' ') || 'Unknown'}</dd></div>
          <div><dt>Task ID</dt><dd>{task.taskId}</dd></div>
          <div><dt>Current run</dt><dd>{!task.currentRunId ? 'Unknown' : other ? task.currentRunId : 'This run'}</dd></div>
        </dl>
        {other && <Link to={runDetailPath(task.currentRunId)} state={{workScope:scope, fromReport:true}}>
          Open current run <ArrowUpRight size={18} />
        </Link>}
      </>)}
  </section>
}
