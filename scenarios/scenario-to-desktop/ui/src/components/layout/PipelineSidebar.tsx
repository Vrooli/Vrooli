/**
 * Collapsible sidebar containing pipeline info and section navigation.
 *
 * When rendered inside the mobile drawer (via GeneratorLayout), the
 * `hideCollapseToggle` prop suppresses the collapse button since the
 * drawer handles its own open/close.
 */

import { ChevronLeft, ChevronRight } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { SidebarHeader } from "./SidebarHeader";
import { SidebarNavigation } from "./SidebarNavigation";
import { useSidebarStore, type SectionId } from "../../store/sidebarStore";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { cn } from "../../lib/utils";

interface PipelineSidebarProps {
  /** Callback when a section is clicked */
  onSectionClick: (section: SectionId) => void;
}

export function PipelineSidebar({ onSectionClick }: PipelineSidebarProps) {
  const collapsed = useSidebarStore((s) => s.collapsed);
  const toggleCollapsed = useSidebarStore((s) => s.toggleCollapsed);
  const isMobile = useMediaQuery("(max-width: 767px)");

  // On mobile the sidebar is always expanded inside the drawer
  const isCollapsed = isMobile ? false : collapsed;

  return (
    <aside
      className={cn(
        "relative flex h-full flex-col border-r border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-950)]/50 transition-all duration-300",
        isMobile ? "w-full" : isCollapsed ? "w-14" : "w-72",
      )}
    >
      {/* Scrollable content */}
      <div className="flex-1 overflow-y-auto">
        {!isCollapsed && (
          <>
            <SidebarHeader />
            <SidebarNavigation onSectionClick={onSectionClick} />
          </>
        )}
        {isCollapsed && (
          <div className="flex flex-col items-center gap-2 py-4">
            <SidebarNavigation onSectionClick={onSectionClick} collapsed />
          </div>
        )}
      </div>

      {/* Collapse toggle button — hidden on mobile (drawer handles open/close) */}
      {!isMobile && (
        <div className="border-t border-[color:var(--color-contrast-light)]/10 p-2">
          <Button
            variant="ghost"
            size="sm"
            onClick={toggleCollapsed}
            aria-label={
              isCollapsed
                ? "Expand pipeline sidebar"
                : "Collapse pipeline sidebar"
            }
            className={cn(
              "w-full justify-center text-app-muted-foreground hover:text-[color:var(--color-neutral-slate-200)]",
              isCollapsed && "px-0",
            )}
           shape="square">
            {isCollapsed ? (
              <ChevronRight className="h-4 w-4" />
            ) : (
              <>
                <ChevronLeft className="h-4 w-4 mr-2" />
                Collapse
              </>
            )}
          </Button>
        </div>
      )}
    </aside>
  );
}
