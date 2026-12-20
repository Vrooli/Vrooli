import { AlertOctagon, AlertTriangle, Circle, Info, ShieldAlert } from "lucide-react";

import { Badge } from "@vrooli/react-component-library/Badge/1";
import { selectors } from "../consts/selectors";
import { cn } from "../lib/utils";

export type SeverityLevel = "info" | "low" | "medium" | "high" | "critical";

interface Style {
  tone: "info" | "neutral" | "warning" | "danger";
  Icon: React.ComponentType<{ className?: string }>;
}

const STYLE_BY_LEVEL: Record<SeverityLevel, Style> = {
  info: { tone: "info", Icon: Info },
  low: { tone: "neutral", Icon: Circle },
  medium: { tone: "warning", Icon: AlertTriangle },
  high: { tone: "danger", Icon: AlertOctagon },
  critical: { tone: "danger", Icon: ShieldAlert },
};

export interface SeverityBadgeProps {
  level: SeverityLevel;
  /** Pre-translated text label; must accompany the icon (no color-only). */
  label: string;
  className?: string;
}

export function SeverityBadge({ level, label, className }: SeverityBadgeProps) {
  const { tone, Icon } = STYLE_BY_LEVEL[level];
  return (
    <Badge
      tone={tone}
      data-testid={selectors.shared.severityBadge.root({ level })}
      className={cn("uppercase tracking-wide", className)}
      aria-label={label}
    >
      <Icon className="h-3 w-3" aria-hidden="true" />
      <span>{label}</span>
    </Badge>
  );
}
