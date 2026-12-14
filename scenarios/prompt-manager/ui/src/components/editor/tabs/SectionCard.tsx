/**
 * SectionCard - Reusable card for displaying a single prompt section.
 *
 * Used by PromptTab, MemberPromptPreview, and TeamPromptMatrixTab.
 */

import {
  ChevronDown,
  ChevronRight,
  ExternalLink,
  FileText,
  GitBranch,
  Heart,
  Inbox,
  Users,
  Map,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import type { PromptSection } from '@/lib/schemas'
import { MarkdownRenderer } from '@/components/markdown/MarkdownRenderer'

// ---------------------------------------------------------------------------
// Constants
// ---------------------------------------------------------------------------

const KIND_META: Record<
  string,
  { icon: typeof FileText; color: string; badgeLabel: string }
> = {
  'agent-file': {
    icon: FileText,
    color: 'bg-app-primary/15 text-app-primary border-app-primary/25',
    badgeLabel: 'Agent file',
  },
  'active-task-brief': {
    icon: Heart,
    color: 'bg-app-info/15 text-app-info border-app-info/25',
    badgeLabel: 'Brief',
  },
  'team-operating-policy': {
    icon: FileText,
    color: 'bg-app-surface/15 text-app-muted-foreground border-app-border/25',
    badgeLabel: 'Policy',
  },
  'team-responsibilities': {
    icon: Users,
    color: 'bg-app-success/15 text-app-success border-app-success/25',
    badgeLabel: 'Team',
  },
  'team-org-context': {
    icon: GitBranch,
    color: 'bg-app-accent/15 text-app-accent border-app-accent/25',
    badgeLabel: 'Team',
  },
  'team-inbox': {
    icon: Inbox,
    color: 'bg-app-warning/15 text-app-warning border-app-warning/25',
    badgeLabel: 'Team',
  },
  'team-storage-map': {
    icon: Map,
    color: 'bg-app-info/15 text-app-info border-app-info/25',
    badgeLabel: 'Storage',
  },
  'last-handoff': {
    icon: GitBranch,
    color: 'bg-app-primary/15 text-app-primary border-app-primary/25',
    badgeLabel: 'History',
  },
  'heartbeat-task': {
    icon: Heart,
    color: 'bg-app-danger/15 text-app-danger border-app-danger/25',
    badgeLabel: 'Team',
  },
  'task-reminder': {
    icon: Heart,
    color: 'bg-app-danger/15 text-app-danger border-app-danger/25',
    badgeLabel: 'Reminder',
  },
}

const FALLBACK_META: { icon: typeof FileText; color: string; badgeLabel: string } = {
  icon: FileText,
  color: 'bg-app-primary/15 text-app-primary border-app-primary/25',
  badgeLabel: 'Agent file',
}

// ---------------------------------------------------------------------------
// SectionCard
// ---------------------------------------------------------------------------

export interface SectionCardProps {
  index: number
  section: PromptSection
  isCollapsed: boolean
  onToggle: () => void
  viewMode: 'markdown' | 'raw'
  onNavigateToFile?: (filePath: string) => void
}

export function SectionCard({
  index,
  section,
  isCollapsed,
  onToggle,
  viewMode,
  onNavigateToFile,
}: SectionCardProps) {
  const meta = KIND_META[section.kind] ?? FALLBACK_META
  const Icon = meta.icon

  return (
    <div className="rounded-lg border border-border bg-card/50 overflow-hidden">
      {/* Header */}
      <button
        type="button"
        onClick={onToggle}
        className="flex w-full items-center gap-2 px-3 py-2 text-left hover:bg-muted/50 transition-colors"
      >
        {/* Order number */}
        <span className="flex h-5 w-5 flex-shrink-0 items-center justify-center rounded text-[10px] font-bold text-muted-foreground bg-muted">
          {index + 1}
        </span>

        {/* Icon */}
        <Icon className="h-3.5 w-3.5 flex-shrink-0 text-muted-foreground" />

        {/* Label */}
        <span className="min-w-0 flex-1 truncate text-sm font-medium text-foreground">
          {section.label}
        </span>

        {/* Kind badge */}
        <span
          className={cn(
            'flex-shrink-0 rounded-full border px-2 py-0.5 text-[10px] font-medium',
            meta.color,
          )}
        >
          {meta.badgeLabel}
        </span>

        {/* Char count */}
        <span className="flex-shrink-0 text-[10px] tabular-nums text-muted-foreground">
          {section.content.length.toLocaleString()}
        </span>

        {/* Chevron */}
        {isCollapsed ? (
          <ChevronRight className="h-3.5 w-3.5 flex-shrink-0 text-muted-foreground" />
        ) : (
          <ChevronDown className="h-3.5 w-3.5 flex-shrink-0 text-muted-foreground" />
        )}
      </button>

      {/* Content */}
      {!isCollapsed && (
        <div className="border-t border-border">
          <div className="max-h-80 overflow-y-auto px-4 py-3 text-sm">
            {viewMode === 'markdown' ? (
              <MarkdownRenderer content={section.content} />
            ) : (
              <pre className="whitespace-pre-wrap text-xs leading-relaxed text-foreground">
                {section.content}
              </pre>
            )}
          </div>

          {/* Footer: navigate link for agent files */}
          {section.kind === 'agent-file' && onNavigateToFile && (
            <div className="border-t border-border px-3 py-1.5">
              <button
                type="button"
                onClick={() => onNavigateToFile(section.label)}
                className="inline-flex items-center gap-1 text-xs text-primary hover:underline"
              >
                <ExternalLink className="h-3 w-3" />
                Edit in Files
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
