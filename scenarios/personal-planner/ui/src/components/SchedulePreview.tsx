import { useId, useState, type Ref } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import type { ScheduleProposal } from "../api/calendar";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { scheduleDateLabel } from "../lib/scheduleRange";

const pageSize = 20;

export function SchedulePreview({ proposal, start, expanded, selected, pending, disabled, state, focusRef, onSelect, onSelectAll, onApply, onRefresh, onDiscard, discarding }: {
  proposal: ScheduleProposal;
  start: string;
  expanded: boolean;
  selected: string[];
  pending: boolean;
  disabled: boolean;
  state: "ready" | "stale" | "uncertain";
  focusRef: Ref<HTMLElement>;
  onSelect: (id: string, include: boolean) => void;
  onSelectAll: (ids: string[]) => void;
  onApply: () => void;
  onRefresh: () => void;
  onDiscard?: () => void;
  discarding?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const id = useId();
  const [page, setPage] = useState(0);
  const copy = strings.schedulePlanning;
  const rangeCopy = strings.scheduleRange;
  const recovery = strings.pages.plan.applyRecovery;
  const formatter = new Intl.DateTimeFormat(i18n.resolvedLanguage, { dateStyle: "medium", timeZone: "UTC" });
  const showDate = (date: string) => scheduleDateLabel(date, formatter);
  const firstDay = proposal.localDate || start;
  const lastDay = proposal.horizonEnd || firstDay;
  const firstSession = new Map<string, number>();
  proposal.placements.forEach((placement, index) => {
    if (placement.state === "feasible" && !firstSession.has(placement.workItemId)) firstSession.set(placement.workItemId, index);
  });
  const feasibleIds = [...firstSession.keys()];
  const feasibleCount = feasibleIds.length;
  const selection = new Set(selected);
  const lastPage = Math.max(0, Math.ceil(proposal.placements.length / pageSize) - 1);
  const currentPage = Math.min(page, lastPage);
  const visiblePlacements = proposal.placements.slice(currentPage * pageSize, (currentPage + 1) * pageSize);

  return (
    <section ref={focusRef} tabIndex={-1} data-testid={selectors.planPage.backlogProposal}
      className={`placement-proposal schedule-proposal ${proposal.state}`} aria-label={t(copy.previewRegion)}>
      <strong>{t(expanded ? rangeCopy.previewTitle : rangeCopy.quickPreviewTitle)}</strong>
      <p>{firstDay === lastDay ? showDate(firstDay) : t(rangeCopy.dates, { start: showDate(firstDay), end: showDate(lastDay) })}</p>
      <p>{proposal.reason}</p>
      {lastPage > 0 && feasibleCount > 0 && <>
        <p>{t(strings.scheduleWorkPolicy.selected, { selected: selection.size, total: feasibleCount })}</p>
        <div className="schedule-composer-actions">
          <Button type="button" variant="secondary" size="sm" disabled={pending || disabled || state !== "ready" || selection.size === feasibleCount}
            onClick={() => onSelectAll(feasibleIds)}>{t(rangeCopy.selectAll)}</Button>
          <Button type="button" variant="secondary" size="sm" disabled={pending || disabled || state !== "ready" || selection.size === 0}
            onClick={() => onSelectAll([])}>{t(rangeCopy.clear)}</Button>
        </div>
      </>}
      <ul>
        {visiblePlacements.map((placement, index) => {
          const feasible = placement.state === "feasible";
          const indexInProposal = currentPage * pageSize + index;
          const selectable = feasible && firstSession.get(placement.workItemId) === indexInProposal;
          const inputId = `${id}-placement-${index}`;
          const time = `${String(Math.floor(placement.startMinutes / 60)).padStart(2, "0")}:${String(placement.startMinutes % 60).padStart(2, "0")}`;
          return (
            <li key={`${placement.workItemId}-${indexInProposal}`}>
              <span>
                {selectable && (
                  <Checkbox id={inputId} aria-label={t(copy.include, { title: placement.title })}
                    checked={selection.has(placement.workItemId)}
                    disabled={pending || disabled || state !== "ready"}
                    onCheckedChange={(checked) => onSelect(placement.workItemId, checked)} />
                )}
                {selectable ? <label htmlFor={inputId}>{placement.title}</label> : placement.title}
              </span>
              {feasible ? (
                <span><time dateTime={placement.localDate || firstDay}>{showDate(placement.localDate || firstDay)}</time>{` · ${time} · `}{t(strings.planRanges.duration, { minutes: placement.durationMinutes })}
                  {placement.setupMinutes > 0 && t(strings.scheduleWorkPolicy.setupDuration, { minutes: placement.setupMinutes })}
                  {expanded && placement.reason && <small>{placement.reason}</small>}
                </span>
              ) : <span>{placement.reason}</span>}
            </li>
          );
        })}
      </ul>
      {lastPage > 0 && <div className="schedule-composer-actions">
        <Button type="button" variant="secondary" size="sm" disabled={currentPage === 0} onClick={() => setPage(currentPage - 1)}>{t(rangeCopy.previous)}</Button>
        <span>{t(rangeCopy.page, { page: currentPage + 1, total: lastPage + 1 })}</span>
        <Button type="button" variant="secondary" size="sm" disabled={currentPage === lastPage} onClick={() => setPage(currentPage + 1)}>{t(rangeCopy.next)}</Button>
      </div>}
      {state === "stale" && <p>{t(recovery.staleDetails)}</p>}
      {state === "uncertain" && <p>{t(recovery.uncertainDetails)}</p>}
      {state === "stale" && expanded && (
        <Button type="button" variant="secondary" onClick={onRefresh} disabled={pending || disabled}>{t(rangeCopy.refresh)}</Button>
      )}
      {feasibleCount > 0 && state !== "stale" && (
        <Button data-testid={selectors.planPage.backlogApply} type="button" className="primary-action"
          onClick={onApply} disabled={!selected.length || pending || disabled} pending={pending} pendingLabel={t(rangeCopy.accepting)}>
          {state === "uncertain" ? t(recovery.retrySameApply) : t(copy.acceptSelection)}
        </Button>
      )}
      {onDiscard && <Button type="button" variant="secondary" onClick={onDiscard}
        disabled={pending || disabled || state === "uncertain"} pending={discarding} pendingLabel={t(rangeCopy.canceling)}>
        {t(rangeCopy.discard)}
      </Button>}
      <small>{t(recovery.confirmationBoundary)}</small>
    </section>
  );
}
