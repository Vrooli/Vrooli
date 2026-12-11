import { type ReactNode } from "react";

import { useTranslation } from "../i18n";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import type { StatusDescriptor } from "../lib/planStatus";

/**
 * StatusBadge renders a domain enum (plan/phase status, staleness, verdict) as a
 * token-toned chip. It pairs the tone color with the translated label *and* a
 * leading dot so meaning never relies on color alone (WCAG 1.4.1). Pass the
 * descriptor from `lib/planStatus` so every surface renders the same enum
 * identically.
 */
export interface PlanStatusChipProps {
  descriptor: StatusDescriptor;
  /** Optional leading icon (e.g. a lucide glyph) for extra non-color signal. */
  icon?: ReactNode;
  "data-testid"?: string;
  className?: string;
}

export function PlanStatusChip({ descriptor, icon, className, ...rest }: PlanStatusChipProps) {
  const { t } = useTranslation();
  const tone = descriptor.tone === "active" ? "primary" : descriptor.tone;
  return (
    <StatusBadge
      data-testid={rest["data-testid"]}
      className={className}
      tone={tone}
    >
      {icon ? (
        <span aria-hidden="true" className="inline-flex gap-1.5">
          {icon}
          {t(descriptor.labelKey)}
        </span>
      ) : (
        t(descriptor.labelKey)
      )}
    </StatusBadge>
  );
}
