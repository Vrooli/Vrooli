/**
 * TopicsGraphNode - Custom React Flow node for the topics-mode team graph.
 *
 * Renders members with their team/role identity, plus boundary nodes
 * (external producers, PoR sinks, capability work registry,
 * skill proposals, backlog) using kind-specific styling.
 *
 * DOC: scenarios/prompt-manager/docs/internal/TOPICS_SCHEMA.md
 */

import { memo } from 'react'
import { Handle, Position, type NodeProps, type Node } from '@xyflow/react'
import {
  AlertCircle,
  AlertTriangle,
  FileText,
  Globe,
  Inbox,
  ListTodo,
  Sparkles,
  User,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import type { TopicsFlowNodeData, TopicNodeKind } from '@/types/topicsGraph'

type TopicsGraphNodeProps = NodeProps<Node<TopicsFlowNodeData, 'topicsNode'>>

const KIND_ICON: Record<TopicNodeKind, typeof User> = {
  member: User,
  external: Globe,
  por_file: FileText,
  work_item: AlertTriangle,
  skill_proposal: Sparkles,
  backlog: ListTodo,
  knowledge_sink: Inbox,
}

const KIND_LABEL: Record<TopicNodeKind, string> = {
  member: 'Member',
  external: 'External',
  por_file: 'PoR',
  work_item: 'Swarm Manager work',
  skill_proposal: 'Skill proposal',
  backlog: 'Backlog',
  knowledge_sink: 'Topic',
}

const KIND_STYLES: Record<TopicNodeKind, string> = {
  member: 'bg-card border-border',
  external: 'bg-app-warning/10 border-app-warning/40',
  por_file: 'bg-app-primary/10 border-app-primary/40',
  work_item: 'bg-app-danger/10 border-app-danger/40',
  skill_proposal: 'bg-app-success/10 border-app-success/40',
  backlog: 'bg-app-surface/10 border-app-border/40',
  knowledge_sink: 'bg-app-info/10 border-app-info/40',
}

function nodeLabel(label: string | undefined, fallbackId: string): string {
  if (label && label.length > 0) return label
  return fallbackId
}

function TopicsGraphNodeComponent({ data }: TopicsGraphNodeProps) {
  const { graphNode, errorCount, warningCount, isSelected, onSelect } = data
  const Icon = KIND_ICON[graphNode.kind]
  const label = nodeLabel(graphNode.label, graphNode.id)

  // Trim long PoR paths for readability — keep last segment + parent.
  const displayLabel =
    graphNode.kind === 'por_file' && label.includes('/')
      ? label.split('/').slice(-2).join('/')
      : label

  const subtitle =
    graphNode.kind === 'member'
      ? graphNode.ref?.team
      : KIND_LABEL[graphNode.kind]

  return (
    <button
      type="button"
      onClick={() => onSelect?.(graphNode.id)}
      className={cn(
        'relative px-3 py-2 border rounded-lg text-left transition-all',
        'min-w-[160px] max-w-[220px]',
        'hover:bg-muted/50 hover:border-primary/50',
        KIND_STYLES[graphNode.kind],
        isSelected && 'ring-2 ring-primary/60',
        errorCount > 0 && 'ring-2 ring-app-danger/70'
      )}
      data-node-id={graphNode.id}
      data-node-kind={graphNode.kind}
    >
      <Handle
        type="target"
        position={Position.Left}
        className="!w-2 !h-2 !bg-primary/50 !border-2 !border-background"
      />

      <div className="flex items-start gap-2">
        <Icon className="h-4 w-4 mt-0.5 flex-shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1">
          <p
            className="text-sm font-medium truncate"
            title={label}
          >
            {displayLabel}
          </p>
          {subtitle && (
            <p className="text-[10px] text-muted-foreground/80 truncate">
              {subtitle}
            </p>
          )}
        </div>
        {errorCount + warningCount > 0 && (
          <span
            className={cn(
              'flex items-center gap-0.5 text-[10px] font-mono px-1 py-0.5 rounded',
              errorCount > 0
                ? 'bg-app-danger/20 text-app-danger'
                : 'bg-app-warning/20 text-app-warning'
            )}
            title={`${errorCount} error(s), ${warningCount} warning(s)`}
          >
            <AlertCircle className="h-3 w-3" />
            {errorCount > 0 ? errorCount : warningCount}
          </span>
        )}
      </div>

      <Handle
        type="source"
        position={Position.Right}
        className="!w-2 !h-2 !bg-primary/50 !border-2 !border-background"
      />
    </button>
  )
}

export const TopicsGraphNode = memo(TopicsGraphNodeComponent)
