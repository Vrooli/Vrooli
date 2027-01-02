/**
 * GraphNodePopover - Click-anchored detail panel for graph nodes.
 *
 * Shows:
 * - Header: node label + type badge + close button
 * - Health section: overall score (color-coded) + factor breakdown
 * - Connections section: grouped edge counts by kind
 * - Footer: "Go to editor" button
 */

import { cn } from '@/lib/utils'
import type { CSSProperties } from 'react'
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1'
import { Progress } from '@vrooli/react-component-library/Progress/1'
import type { GraphNode, GraphEdge, HealthScore, EdgeKind } from '@/lib/schemas'
import './GraphNodePopover.css'

const popoverPositionStyle = (x: number, y: number): CSSProperties => ({ '--popover-left': `${x}px`, '--popover-top': `${y}px` } as CSSProperties)

const EDGE_KIND_LABELS: Record<EdgeKind, string> = {
  'cli-read': 'CLI Read',
  'bold-listed': 'Bold Listed',
  'default-scope': 'Default Scope',
  'path-ref': 'Path Reference',
  'declared-skill': 'Declared Skill',
  'membership': 'Membership',
  'code-usage': 'Code Usage',
  'action-use': 'Action Use',
  'action-command': 'Action Command',
}

const TYPE_BADGES: Record<string, { label: string; className: string }> = {
  team: { label: 'Team', className: 'bg-app-primary/20 text-app-primary dark:text-app-primary border-app-primary/40' },
  agent: { label: 'Agent', className: 'bg-app-success/20 text-app-success dark:text-app-success border-app-success/40' },
  skill: { label: 'Skill', className: 'bg-app-accent/20 text-app-accent dark:text-app-accent border-app-accent/40' },
  action: { label: 'Action', className: 'bg-app-info/20 text-app-info dark:text-app-info border-app-info/40' },
  cli: { label: 'CLI', className: 'bg-app-warning/20 text-app-warning dark:text-app-warning border-app-warning/40' },
}

interface GraphNodePopoverProps {
  node: GraphNode
  healthScore?: HealthScore | null
  edges: GraphEdge[]
  screenX: number
  screenY: number
  onClose: () => void
  onNavigate: () => void
  variant?: 'desktop' | 'mobile'
}

function GraphNodeDetails({
  node,
  healthScore,
  edges,
  onClose,
  onNavigate,
  variant,
}: {
  node: GraphNode
  healthScore?: HealthScore | null
  edges: GraphEdge[]
  onClose: () => void
  onNavigate: () => void
  variant: 'desktop' | 'mobile'
}) {
  const badge = TYPE_BADGES[node.type] ?? { label: node.type, className: 'bg-muted text-muted-foreground border-border' }

  // Group edges by kind with counts
  const edgeCounts = new Map<EdgeKind, { inbound: number; outbound: number }>()
  for (const edge of edges) {
    const entry = edgeCounts.get(edge.kind) ?? { inbound: 0, outbound: 0 }
    if (edge.to === node.id) {
      entry.inbound++
    } else {
      entry.outbound++
    }
    edgeCounts.set(edge.kind, entry)
  }

  return (
    <>
      {/* Header */}
      {variant !== 'mobile' && <div className="flex items-start justify-between gap-2 px-3 pt-3 pb-2">
        <div className="min-w-0">
          <p className="font-semibold text-sm break-words">{node.label}</p>
          <span className={cn('inline-block mt-1 px-1.5 py-0.5 text-[10px] border rounded', badge.className)}>
            {badge.label}
          </span>
        </div>
        <button
          type="button"
          onClick={onClose}
          className="shrink-0 p-1 rounded hover:bg-muted text-muted-foreground hover:text-foreground transition-colors"
          aria-label="Close"
        >
          <svg width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round">
            <path d="M3 3l8 8M11 3l-8 8" />
          </svg>
        </button>
      </div>}

      {/* Health section */}
      <div className="px-3 py-2 border-t border-border">
        {healthScore ? (
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="text-muted-foreground">Health</span>
              <span className={cn(
                'font-semibold',
                healthScore.score < 0.3 && 'text-app-danger',
                healthScore.score >= 0.3 && healthScore.score < 0.6 && 'text-app-warning',
                healthScore.score >= 0.6 && 'text-app-success',
              )}>
                {Math.round(healthScore.score * 100)}%
              </span>
            </div>

            {/* Health bar */}
            <Progress
              className="graph-health-progress"
              label={`Node health ${String(Math.round(healthScore.score * 100))}%`}
              value={Math.round(healthScore.score * 100)}
              max={100}
              showValue={false}
              size="sm"
              tone={healthScore.score < 0.3 ? 'danger' : healthScore.score < 0.6 ? 'warning' : 'success'}
            />

            {Object.keys(healthScore.factors).length > 0 && (
              <div className="space-y-0.5 pt-1">
                {Object.entries(healthScore.factors).map(([name, value]) => (
                  <div key={name} className="flex items-center justify-between">
                    <span className="text-muted-foreground truncate mr-2">{name}</span>
                    <span className="tabular-nums">{Math.round(value * 100)}%</span>
                  </div>
                ))}
              </div>
            )}

            {healthScore.messages.length > 0 && (
              <div className="space-y-1.5 pt-2 border-t border-border/70">
                <p className="text-muted-foreground">Recommendations</p>
                {healthScore.messages.slice(0, 3).map((message) => (
                  <div key={message.key} className="space-y-0.5">
                    <p className={cn(
                      'font-medium',
                      message.severity === 'critical' && 'text-app-danger',
                      message.severity === 'warning' && 'text-app-warning',
                      message.severity === 'info' && 'text-app-info',
                    )}>
                      {message.summary}
                    </p>
                    {message.recommendation && (
                      <p className="text-muted-foreground">{message.recommendation}</p>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
        ) : (
          <p className="text-muted-foreground italic">Neutral (not scored)</p>
        )}
      </div>

      {/* Connections section */}
      {edgeCounts.size > 0 && (
        <div className="px-3 py-2 border-t border-border">
          <p className="text-muted-foreground mb-1.5">Connections</p>
          <div className="space-y-0.5">
            {Array.from(edgeCounts.entries()).map(([kind, counts]) => (
              <div key={kind} className="flex items-center justify-between">
                <span className="text-muted-foreground truncate mr-2">
                  {EDGE_KIND_LABELS[kind]}
                </span>
                <span className="tabular-nums whitespace-nowrap">
                  {counts.inbound > 0 && <span title="Inbound">{counts.inbound} in</span>}
                  {counts.inbound > 0 && counts.outbound > 0 && ' / '}
                  {counts.outbound > 0 && <span title="Outbound">{counts.outbound} out</span>}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Footer */}
      {(node.type === 'skill' || node.type === 'agent' || node.type === 'team') && (
        <div className="px-3 py-2 border-t border-border">
          <button
            type="button"
            onClick={onNavigate}
            className="w-full px-3 py-1.5 text-xs bg-primary text-primary-foreground rounded-md hover:bg-primary/90 transition-colors"
          >
            Go to editor
          </button>
        </div>
      )}
    </>
  )
}

export function GraphNodePopover({
  node,
  healthScore,
  edges,
  screenX,
  screenY,
  onClose,
  onNavigate,
  variant = 'desktop',
}: GraphNodePopoverProps) {
  if (variant === 'mobile') {
    const badge = TYPE_BADGES[node.type] ?? { label: node.type, className: 'bg-muted text-muted-foreground border-border' }
    return (
      <ResponsiveDialog
        open
        onClose={onClose}
        title={node.label}
        ariaLabel={`Graph node ${node.label}`}
        closeLabel="Close graph node details"
        dismissAffordance="close"
        headerActions={<span className={cn('px-1.5 py-0.5 text-[10px] border rounded', badge.className)}>{badge.label}</span>}
        size="sm"
        contentPadding="none"
        panelClassName="max-h-[80vh] text-xs"
        testId="graph-node-popover-mobile"
      >
          <GraphNodeDetails
            node={node}
            healthScore={healthScore}
            edges={edges}
            onClose={onClose}
            onNavigate={onNavigate}
            variant={variant}
          />
      </ResponsiveDialog>
    )
  }

  return (
    <div
      data-testid="graph-node-popover-desktop"
      className="fixed left-[var(--popover-left)] top-[var(--popover-top)] z-[100] w-[280px] bg-popover border border-border rounded-lg shadow-xl text-popover-foreground text-xs motion-safe:animate-in motion-safe:fade-in-0 motion-safe:zoom-in-95 motion-safe:duration-150"
      style={popoverPositionStyle(screenX, screenY)}
      onClick={(e) => e.stopPropagation()}
    >
      <GraphNodeDetails
        node={node}
        healthScore={healthScore}
        edges={edges}
        onClose={onClose}
        onNavigate={onNavigate}
        variant={variant}
      />
    </div>
  )
}
