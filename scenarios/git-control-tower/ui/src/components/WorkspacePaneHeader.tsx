import type { ReactNode } from "react";
import { CardHeader } from "@vrooli/react-component-library/Card/1";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { ChevronDown, ChevronRight } from "lucide-react";
import { cn } from "../lib/utils";

/** Shared top edge for the four desktop workspace panes. Pane-specific actions
 * stay in the child content; the frame owns height, alignment, and surface. */
export function WorkspacePaneHeader({
  children,
  className,
}: {
  children: ReactNode;
  className?: string;
}) {
  return (
    <CardHeader
      className={cn(
        "flex min-h-11 shrink-0 flex-row items-center justify-between gap-2 space-y-0 border-b border-app-border bg-app-surface/90 px-3 py-2",
        className,
      )}
    >
      {children}
    </CardHeader>
  );
}

/** One accessible, consistently sized collapse affordance for desktop panes. */
export function WorkspacePaneCollapseButton({
  collapsed,
  onToggle,
  label,
}: {
  collapsed: boolean;
  onToggle?: () => void;
  label: string;
}) {
  if (!onToggle) return null;
  return (
    <IconButton
      type="button"
      size="sm"
      surface="ghost"
      className="shrink-0"
      onClick={onToggle}
      aria-expanded={!collapsed}
      aria-label={`${collapsed ? "Expand" : "Collapse"} ${label}`}
    >
      {collapsed ? <ChevronRight className="h-3 w-3 text-app-muted-foreground" /> : <ChevronDown className="h-3 w-3 text-app-muted-foreground" />}
    </IconButton>
  );
}
