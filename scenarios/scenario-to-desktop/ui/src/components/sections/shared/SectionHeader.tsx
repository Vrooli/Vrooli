/**
 * Section header with title, subtitle, optional icon, optional status badge, and collapse toggle.
 * Supports both pipeline (with section numbers and status) and simple variants.
 */

import { ChevronDown, ChevronUp } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  SECTION_IDS,
  SECTION_TO_STAGE,
  type SectionId,
} from "../../../store/sidebarStore";
import { usePipelineStore, selectStageStatus } from "../../../store";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { cn } from "../../../lib/utils";
import { HEADER_STATUS_CONFIG as HEADER_STATUS_DISPLAY } from "../../../lib/status-display";
import { StageStatus } from "@vrooli/proto-types/scenario-to-desktop/v1/shared/common_pb";

interface SectionHeaderProps {
  /** Section title */
  title: string;
  /** Optional subtitle */
  subtitle?: string;
  /** Optional icon component */
  icon?: LucideIcon;
  /** Section identifier (optional - used for section number and status) */
  sectionId?: SectionId;
  /** Variant - pipeline shows section numbers and status badges */
  variant?: "pipeline" | "simple";
  /** Whether the section is collapsible */
  collapsible?: boolean;
  /** Whether the section is currently collapsed */
  collapsed?: boolean;
  /** Callback when collapse toggle is clicked */
  onToggleCollapse?: () => void;
}

export function SectionHeader({
  title,
  subtitle,
  icon: Icon,
  sectionId,
  variant = "simple",
  collapsible,
  collapsed,
  onToggleCollapse,
}: SectionHeaderProps) {
  const isMobile = useMediaQuery("(max-width: 767px)");

  // Only show section number for pipeline variant (hidden on mobile to save space)
  const showSectionNumber = variant === "pipeline" && sectionId && !isMobile;
  const sectionIndex = sectionId ? SECTION_IDS.indexOf(sectionId) : -1;

  // Get stage status for pipeline variant (non-configuration sections)
  const stage = sectionId ? SECTION_TO_STAGE[sectionId] : undefined;
  const stageStatus = usePipelineStore(
    stage ? selectStageStatus(stage) : () => null,
  );

  // Only show status for pipeline variant with non-configuration sections
  const showStatus =
    variant === "pipeline" && sectionId && sectionId !== "configuration";
  const status = showStatus ? (stageStatus ?? StageStatus.PENDING) : null;
  const statusDisplay = status ? HEADER_STATUS_DISPLAY[status] : null;

  return (
    <div
      className={cn(
        "flex items-center justify-between gap-3",
        isMobile ? "p-2.5" : "p-4",
      )}
    >
      <div className="flex items-center gap-2 md:gap-3 min-w-0">
        {/* Section number (pipeline variant, desktop only) */}
        {showSectionNumber && sectionIndex >= 0 && (
          <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-app-surface-muted text-sm font-semibold text-[color:var(--color-neutral-slate-300)]">
            {sectionIndex}
          </div>
        )}

        {/* Title and subtitle */}
        <div className="min-w-0">
          <div className="flex items-center gap-1.5 md:gap-2">
            {Icon && (
              <Icon
                className={cn(
                  "shrink-0 text-app-muted-foreground",
                  isMobile ? "h-4 w-4" : "h-5 w-5",
                )}
              />
            )}
            <h2
              className={cn(
                "font-semibold text-[color:var(--color-neutral-slate-100)] truncate",
                isMobile ? "text-base" : "text-lg",
              )}
            >
              {title}
            </h2>
          </div>
          {subtitle && (
            <p
              className={cn(
                "text-app-muted-foreground truncate",
                isMobile ? "text-xs" : "text-sm",
              )}
            >
              {subtitle}
            </p>
          )}
        </div>
      </div>

      {/* Right side: status badge and collapse toggle */}
      <div className="flex items-center gap-1.5 md:gap-2 shrink-0">
        {/* Status badge (pipeline variant only) */}
        {statusDisplay && (
          <Badge
            tone="neutral"
            className={cn(
              "flex items-center gap-1 md:gap-1.5 text-xs",
              statusDisplay.badgeClass,
            )}
          >
            <statusDisplay.icon
              className={cn("h-3 w-3", statusDisplay.iconClass)}
            />
            {!isMobile && statusDisplay.label}
          </Badge>
        )}

        {/* Collapse toggle button */}
        {collapsible && onToggleCollapse && (
          <Button
            variant="ghost"
            size="sm"
            onClick={onToggleCollapse}
            className={cn(
              "p-0 text-app-muted-foreground hover:text-[color:var(--color-neutral-slate-200)]",
              isMobile ? "h-7 w-7" : "h-8 w-8",
            )}
            aria-label={collapsed ? "Expand section" : "Collapse section"}
           shape="square">
            {collapsed ? (
              <ChevronDown className={cn(isMobile ? "h-4 w-4" : "h-5 w-5")} />
            ) : (
              <ChevronUp className={cn(isMobile ? "h-4 w-4" : "h-5 w-5")} />
            )}
          </Button>
        )}
      </div>
    </div>
  );
}
