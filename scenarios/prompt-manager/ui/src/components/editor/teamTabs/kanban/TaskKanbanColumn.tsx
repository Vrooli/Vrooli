/**
 * TaskKanbanColumn - A single status column in the Kanban board.
 * Columns are flush (no gaps, no border radius) to maximize space,
 * matching the ecosystem-manager layout.
 */

import { useDroppable } from '@dnd-kit/core'
import { SortableContext, verticalListSortingStrategy } from '@dnd-kit/sortable'
import { cn } from '@/lib/utils'
import { TaskKanbanCard, type TaskKanbanCardProps } from './TaskKanbanCard'
import type { TeamTask } from '@/services/heartbeatService'

type TaskStatus = 'todo' | 'in-progress' | 'blocked' | 'done'

const STATUS_COLORS: Record<TaskStatus, { bg: string; border: string; header: string }> = {
  todo: {
    bg: 'bg-app-surface-muted dark:bg-app-surface/30',
    border: 'border-app-border dark:border-app-border/50',
    header: 'bg-app-surface-muted text-app-muted-foreground dark:bg-app-surface/50 dark:text-app-muted-foreground',
  },
  'in-progress': {
    bg: 'bg-app-primary dark:bg-app-primary/20',
    border: 'border-app-primary dark:border-app-primary/50',
    header: 'bg-app-primary text-app-primary dark:bg-app-primary/30 dark:text-app-primary',
  },
  blocked: {
    bg: 'bg-app-warning dark:bg-app-warning/20',
    border: 'border-app-warning dark:border-app-warning/50',
    header: 'bg-app-warning text-app-warning dark:bg-app-warning/30 dark:text-app-warning',
  },
  done: {
    bg: 'bg-app-success dark:bg-app-success/20',
    border: 'border-app-success dark:border-app-success/50',
    header: 'bg-app-success text-app-success dark:bg-app-success/30 dark:text-app-success',
  },
}

const STATUS_LABELS: Record<TaskStatus, string> = {
  todo: 'To Do',
  'in-progress': 'In Progress',
  blocked: 'Blocked',
  done: 'Done',
}

interface TaskKanbanColumnProps {
  status: TaskStatus
  tasks: TeamTask[]
  members: TaskKanbanCardProps['members']
  allAgents: TaskKanbanCardProps['allAgents']
  onUpdateTask: TaskKanbanCardProps['onUpdateTask']
  onDeleteTask: TaskKanbanCardProps['onDeleteTask']
}

export function TaskKanbanColumn({
  status,
  tasks,
  members,
  allAgents,
  onUpdateTask,
  onDeleteTask,
}: TaskKanbanColumnProps) {
  const { setNodeRef, isOver } = useDroppable({
    id: status,
    data: { type: 'column', status },
  })

  const colors = STATUS_COLORS[status]
  const taskIds = tasks.map(t => t.id)

  return (
    <div className="shrink-0 w-80 flex flex-col h-full min-h-0">
      {/* Column Header — no border radius, flush with neighbors */}
      <div className={cn('px-4 py-3 border', colors.border, colors.header)}>
        <div className="flex items-center gap-2">
          <h2 className="text-sm font-semibold">{STATUS_LABELS[status]}</h2>
          <span className="text-xs px-2 py-0.5 rounded-full bg-foreground/10 text-foreground">
            {tasks.length}
          </span>
        </div>
      </div>

      {/* Column Content (Droppable Area) — no border radius */}
      <div
        ref={setNodeRef}
        className={cn(
          'kanban-column-body flex-1 min-h-0 overflow-y-auto',
          'px-3 py-3 border-x border-b',
          colors.bg, colors.border,
          isOver && 'ring-2 ring-app-focus/50 bg-app-primary/10 dark:bg-app-primary/10',
          'transition-all',
        )}
      >
        <SortableContext items={taskIds} strategy={verticalListSortingStrategy}>
          <div className="space-y-3">
            {tasks.length === 0 ? (
              <div className="text-center py-8 text-sm text-muted-foreground">
                No tasks
              </div>
            ) : (
              tasks.map(task => (
                <TaskKanbanCard
                  key={task.id}
                  task={task}
                  members={members}
                  allAgents={allAgents}
                  onUpdateTask={onUpdateTask}
                  onDeleteTask={onDeleteTask}
                />
              ))
            )}
          </div>
        </SortableContext>
      </div>
    </div>
  )
}
