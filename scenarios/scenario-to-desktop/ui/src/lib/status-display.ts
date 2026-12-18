/**
 * Shared status display utilities for pipeline and stage statuses.
 * Extracted from SectionHeader.tsx and SidebarHeader.tsx to eliminate duplication.
 */

import type { LucideIcon } from "lucide-react";
import {
  Loader2,
  CheckCircle2,
  XCircle,
  Circle,
  Clock,
  AlertCircle,
  Play,
} from "lucide-react";
import {
  StageName,
  StageStatus,
} from "@vrooli/proto-types/scenario-to-desktop/v1/shared/common_pb";

/** Pipeline status types (superset of stage statuses) */
export type PipelineStatus =
  | StageStatus
  | "idle"
  | "starting"
  | "running"
  | "completed"
  | "failed"
  | "cancelled"
  | null
  | undefined;

/** Status display configuration */
export interface StatusDisplayConfig {
  label: string;
  icon: LucideIcon;
  className: string;
}

/** Badge-style status display with separate badge and icon classes */
export interface BadgeStatusDisplay {
  label: string;
  icon: LucideIcon;
  badgeClass: string;
  iconClass: string;
}

/** Base status display configuration for stages */
export const STAGE_STATUS_CONFIG: Partial<
  Record<StageStatus, StatusDisplayConfig>
> = {
  [StageStatus.PENDING]: {
    label: "Pending",
    icon: Clock,
    className: "text-app-muted-foreground",
  },
  [StageStatus.RUNNING]: {
    label: "Running",
    icon: Clock,
    className: "text-app-primary animate-pulse",
  },
  [StageStatus.COMPLETED]: {
    label: "Completed",
    icon: CheckCircle2,
    className: "text-[color:var(--color-success-green-400)]",
  },
  [StageStatus.FAILED]: {
    label: "Failed",
    icon: XCircle,
    className: "text-app-danger",
  },
  [StageStatus.SKIPPED]: {
    label: "Skipped",
    icon: Circle,
    className: "text-app-muted-foreground",
  },
} as const;

/** Badge-style status display for section headers */
export const HEADER_STATUS_CONFIG: Partial<
  Record<StageStatus, BadgeStatusDisplay>
> = {
  [StageStatus.PENDING]: {
    label: "Pending",
    icon: Circle,
    badgeClass: "bg-[color:var(--color-neutral-slate-500)]/20 text-app-muted-foreground border-[color:var(--color-neutral-slate-500)]/30",
    iconClass: "text-[color:var(--color-neutral-slate-500)]",
  },
  [StageStatus.RUNNING]: {
    label: "Running",
    icon: Loader2,
    badgeClass: "bg-[color:var(--color-primary-blue-500)]/20 text-app-primary border-[color:var(--color-primary-blue-500)]/30",
    iconClass: "text-app-primary animate-spin",
  },
  [StageStatus.COMPLETED]: {
    label: "Completed",
    icon: CheckCircle2,
    badgeClass: "bg-app-success/20 text-[color:var(--color-success-green-400)] border-app-success/30",
    iconClass: "text-[color:var(--color-success-green-400)]",
  },
  [StageStatus.FAILED]: {
    label: "Failed",
    icon: XCircle,
    badgeClass: "bg-[color:var(--color-danger-red-500)]/20 text-app-danger border-[color:var(--color-danger-red-500)]/30",
    iconClass: "text-app-danger",
  },
  [StageStatus.SKIPPED]: {
    label: "Skipped",
    icon: Circle,
    badgeClass: "bg-[color:var(--color-neutral-slate-500)]/20 text-app-muted-foreground border-[color:var(--color-neutral-slate-500)]/30",
    iconClass: "text-[color:var(--color-neutral-slate-500)]",
  },
} as const;

/**
 * Get stage status display configuration with optional custom labels.
 * @param status - Stage status
 * @param labels - Optional custom labels for specific statuses
 */
export function getStageStatusDisplay(
  status: StageStatus | undefined,
  labels?: Partial<Record<StageStatus, string>>,
): StatusDisplayConfig {
  const s = status ?? StageStatus.PENDING;
  const base =
    STAGE_STATUS_CONFIG[s] ?? STAGE_STATUS_CONFIG[StageStatus.PENDING];
  if (!base) throw new Error("Missing pending stage status configuration");
  const customLabel = labels?.[s];
  if (customLabel) {
    return { ...base, label: customLabel };
  }
  return base;
}

/**
 * Get pipeline status display for sidebar header.
 * Handles additional statuses like 'idle', 'starting', 'cancelled', and null.
 */
export function getPipelineStatusDisplay(
  status: PipelineStatus,
): StatusDisplayConfig {
  switch (status) {
    case "idle":
      // Pipeline created but not started - ready for user to configure and run
      return {
        label: "Ready",
        icon: Play,
        className: "bg-[color:var(--color-success-emerald-500)]/20 text-[color:var(--color-success-emerald-400)] border-[color:var(--color-success-emerald-500)]/30",
      };
    case StageStatus.RUNNING:
    case "running":
    case "starting":
      return {
        label: "Running",
        icon: Loader2,
        className: "bg-[color:var(--color-primary-blue-500)]/20 text-app-primary border-[color:var(--color-primary-blue-500)]/30",
      };
    case StageStatus.COMPLETED:
    case "completed":
      return {
        label: "Completed",
        icon: CheckCircle2,
        className: "bg-app-success/20 text-[color:var(--color-success-green-400)] border-app-success/30",
      };
    case StageStatus.FAILED:
    case "failed":
      return {
        label: "Failed",
        icon: AlertCircle,
        className: "bg-[color:var(--color-danger-red-500)]/20 text-app-danger border-[color:var(--color-danger-red-500)]/30",
      };
    case "cancelled":
      return {
        label: "Cancelled",
        icon: AlertCircle,
        className: "bg-[color:var(--color-warning-yellow-500)]/20 text-[color:var(--color-warning-yellow-400)] border-[color:var(--color-warning-yellow-500)]/30",
      };
    case StageStatus.PENDING:
      return {
        label: "Pending",
        icon: Circle,
        className: "bg-[color:var(--color-neutral-slate-500)]/20 text-app-muted-foreground border-[color:var(--color-neutral-slate-500)]/30",
      };
    default:
      return {
        label: "No Pipeline",
        icon: Play,
        className: "bg-[color:var(--color-neutral-slate-500)]/20 text-app-muted-foreground border-[color:var(--color-neutral-slate-500)]/30",
      };
  }
}

/** Format stage name for display (capitalize first letter) */
export function formatStageName(stage: StageName | null): string {
  switch (stage) {
    case StageName.RESOLVE_DEPLOYMENT:
      return "Resolve deployment";
    case StageName.BUNDLE:
      return "Bundle";
    case StageName.PREFLIGHT:
      return "Preflight";
    case StageName.GENERATE:
      return "Generate";
    case StageName.BUILD:
      return "Build";
    case StageName.SMOKE_TEST:
      return "Smoke test";
    case StageName.DEPLOY:
      return "Deploy";
    default:
      return "";
  }
}
