/**
 * Unified section card wrapper with optional pipeline integration.
 * Supports both pipeline sections (with status) and simple sections.
 */

import {
  forwardRef,
  useImperativeHandle,
  useRef,
  useState,
  type ReactNode,
  type HTMLAttributes,
} from "react";
import type { LucideIcon } from "lucide-react";
import { Card } from "@vrooli/react-component-library/Card/1";
import { SectionHeader } from "./SectionHeader";
import {
  useSidebarStore,
  SECTION_TO_STAGE,
  SECTION_ICONS,
  type SectionId,
} from "../../../store/sidebarStore";
import { usePipelineStore, selectStageStatus } from "../../../store";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { cn } from "../../../lib/utils";
import { StageStatus } from "@vrooli/proto-types/scenario-to-desktop/v1/shared/common_pb";

/** Status-based border colors for pipeline variant */
const STATUS_BORDER_STYLES: Partial<Record<StageStatus, string>> = {
  [StageStatus.PENDING]: "border-app-border/50",
  [StageStatus.RUNNING]: "border-[color:var(--color-primary-blue-500)]/50 shadow-[color:var(--color-primary-blue-500)]/10 shadow-lg",
  [StageStatus.COMPLETED]: "border-app-success/30",
  [StageStatus.FAILED]: "border-[color:var(--color-danger-red-500)]/30",
  [StageStatus.SKIPPED]: "border-app-border/50",
};

interface SectionCardProps extends HTMLAttributes<HTMLDivElement> {
  /** Section title */
  title: string;
  /** Card content */
  children: ReactNode;
  /** Optional icon (auto-resolved from sectionId for pipeline variant) */
  icon?: LucideIcon;
  /** Optional subtitle/description */
  subtitle?: string;
  /** Card variant - 'pipeline' integrates with pipeline store, 'simple' is standalone */
  variant?: "pipeline" | "simple";
  /** Section identifier (required for pipeline variant, optional otherwise) */
  sectionId?: SectionId;
  /** Whether to show the header (default: true) */
  showHeader?: boolean;
  /** Whether the section is collapsible (default: false) */
  collapsible?: boolean;
  /** Initial collapsed state (default: false) */
  defaultCollapsed?: boolean;
  /** Additional className for the content area */
  contentClassName?: string;
}

export const SectionCard = forwardRef<HTMLDivElement, SectionCardProps>(
  function SectionCard({
    title,
    children,
    icon,
    subtitle,
    variant = "simple",
    sectionId,
    showHeader = true,
    collapsible = false,
    defaultCollapsed = false,
    contentClassName,
    className,
    ...props
  },
  forwardedRef,
) {
    const hostRef = useRef<HTMLDivElement>(null);
    useImperativeHandle(
      forwardedRef,
      () =>
        hostRef.current?.querySelector<HTMLDivElement>("[data-rcl-card]") ?? hostRef.current!,
      [],
    );
    const [collapsed, setCollapsed] = useState(defaultCollapsed);
    const isMobile = useMediaQuery("(max-width: 767px)");

    // Pipeline-specific state (only used when variant='pipeline' and sectionId is provided)
    const activeSection = useSidebarStore((s) => s.activeSection);
    const isActive =
      variant === "pipeline" && sectionId ? activeSection === sectionId : false;

    // Get stage status for pipeline sections
    const stage = sectionId ? SECTION_TO_STAGE[sectionId] : undefined;
    const stageStatus = usePipelineStore(
      stage ? selectStageStatus(stage) : () => null,
    );

    // Only apply status styling for pipeline variant with non-configuration sections
    const isPipelineWithStatus =
      variant === "pipeline" && sectionId && sectionId !== "configuration";
    const status = isPipelineWithStatus
      ? (stageStatus ?? StageStatus.PENDING)
      : null;
    const borderStyle = status ? STATUS_BORDER_STYLES[status] : "";

    // Resolve icon: explicit prop > sectionId lookup > undefined
    const resolvedIcon =
      icon ?? (sectionId ? SECTION_ICONS[sectionId] : undefined);

    const handleToggleCollapse = () => {
      setCollapsed((prev) => !prev);
    };

    return (
      <div className="contents" ref={hostRef}>
      <Card
        className={cn(
          "transition-all duration-200",
          borderStyle,
          isActive && "ring-2 ring-[color:var(--color-primary-blue-500)]/20",
          className,
        )}
        {...props}
      >
        {showHeader && (
          <SectionHeader
            title={title}
            subtitle={subtitle}
            icon={resolvedIcon}
            sectionId={sectionId}
            variant={variant}
            collapsible={collapsible}
            collapsed={collapsed}
            onToggleCollapse={handleToggleCollapse}
          />
        )}
        {/* Content area with internal padding */}
        {!collapsed && (
          <div
            className={cn(
              isMobile ? "p-2.5" : "p-4",
              showHeader && "pt-0",
              contentClassName,
            )}
          >
            {children}
          </div>
        )}
      </Card>
      </div>
    );
  },
);

SectionCard.displayName = "SectionCard";
