import type { Allocation } from "../api/calendar";
import { Button } from "@vrooli/react-component-library/Button/2";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";

const copy = strings.schedulePlanning;

export function DatedAllocations({ allocations, onEdit }: { allocations: readonly Allocation[]; onEdit?: (allocation: Allocation) => void }) {
  const { t } = useTranslation();
  if (!allocations.length) return null;

  return (
    <section className="plan-capacity-list" aria-label={t(copy.datedRegion)}>
      <h2>{t(copy.datedHeading)}</h2>
      <ul>
        {allocations.map((allocation) => (
          <li key={allocation.id}>
            <span>{allocation.title}</span>
            <small>{t(copy.datedDuration, { minutes: allocation.durationMinutes, source: allocation.sourceLabel || t(copy.planner) })}{allocation.locked && ` · ${t(copy.locked)}`}</small>
            {onEdit && (
              <Button type="button" variant="secondary" onClick={() => onEdit(allocation)} aria-label={t(copy.adjustTitle, { title: allocation.title })}>
                {t(copy.adjust)}
              </Button>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}
