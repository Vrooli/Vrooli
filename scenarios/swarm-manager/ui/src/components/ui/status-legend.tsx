/**
 * Status Legend Component
 *
 * Displays a collapsible legend explaining status colors and their meanings.
 * Helps new users understand the visual coding system at a glance.
 *
 * Experience Architecture (Phase 29 Iteration 5):
 * - Addresses F1-DISCOVERABILITY: status meaning wasn't immediately obvious
 * - Reduces cognitive load by explaining the visual language
 */

import { useState } from "react";
import { HelpCircle, ChevronDown, ChevronUp } from "lucide-react";
import type { StatusItem } from "./status-legend.types";

interface StatusLegendProps {
  items: StatusItem[];
  title?: string;
  compact?: boolean;
  "data-testid"?: string;
}

export function StatusLegend({
  items,
  title = "Status Guide",
  compact = false,
  "data-testid": testId,
}: StatusLegendProps) {
  const [isExpanded, setIsExpanded] = useState(false);

  return (
    <div className="relative" data-testid={testId}>
      <button
        onClick={() => setIsExpanded((prev) => !prev)}
        className="flex items-center gap-1.5 text-xs text-slate-300 hover:text-slate-200 transition-colors"
        aria-expanded={isExpanded}
        aria-label={`${isExpanded ? "Hide" : "Show"} status legend`}
        title={compact ? title : undefined}
      >
        <HelpCircle className="h-3.5 w-3.5" />
        <span className={compact ? "hidden sm:inline" : ""}>{title}</span>
        {isExpanded ? (
          <ChevronUp className={compact ? "hidden sm:inline h-3 w-3" : "h-3 w-3"} />
        ) : (
          <ChevronDown className={compact ? "hidden sm:inline h-3 w-3" : "h-3 w-3"} />
        )}
      </button>

      {isExpanded && (
        <div className="absolute top-full left-0 z-20 mt-2 w-64 rounded-lg border border-white/10 bg-app-surface-muted p-3 shadow-xl">
          <div className="space-y-2">
            {items.map((item) => (
              <div key={item.status} className="flex items-start gap-2">
                <span
                  className={`mt-1 inline-block h-2 w-2 rounded-full flex-shrink-0 ${item.colorClass}`}
                />
                <div className="flex-1 min-w-0">
                  <span className="text-xs font-medium text-slate-200">{item.label}</span>
                  <p className="text-xs text-app-muted-foreground">{item.description}</p>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
