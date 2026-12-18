import type { CSSProperties } from "react";
import { useState } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import type { Commitment } from "../../api/commitments";
import { fetchCommitmentWorkLinks } from "../../api/commitments";
import { fetchWorkItemsForLinking } from "../../api/work";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { calendarCategoryHue } from "../../lib/calendarCategoryColor";
import { commitmentClockUnresolved, commitmentDueDate } from "../../lib/commitmentCalendar";
import { CommitmentCard } from "./CommitmentsView";

type DatedCommitment = { commitment: Commitment; date: string };

export function CommitmentDueWorkAction({ rows, onPreviewWork, previewDisabled = false }: {
  rows: readonly DatedCommitment[];
  onPreviewWork?: (workItemIds: string[]) => void;
  previewDisabled?: boolean;
}) {
  const { t } = useTranslation();
  const links = useQueries({ queries: rows.map(({ commitment }) => ({
    queryKey: ["commitment-work-links", commitment.id],
    queryFn: ({ signal }: { signal: AbortSignal }) => fetchCommitmentWorkLinks(commitment.id, signal),
    enabled: Boolean(onPreviewWork),
  })) });
  const work = useQuery({ queryKey: ["work-items-for-linking"], queryFn: fetchWorkItemsForLinking, enabled: Boolean(onPreviewWork && rows.length) });
  if (!onPreviewWork || !rows.length) return null;
  const waiting = work.isPending || work.isFetching || links.some((query) => query.isPending || query.isFetching);
  const failed = work.isError || links.some((query) => query.isError);
  const availableIds = new Set(work.data?.map(({ id }) => id) ?? []);
  const unlinked = rows.filter((_, index) => links[index]?.data?.workItemIds.length === 0);
  const unavailable = rows.filter((_, index) => links[index]?.data?.workItemIds.some((id) => !availableIds.has(id)));
  const workIds = [...new Set(rows.flatMap((_, index) => links[index]?.data?.workItemIds ?? []))];
  const resolvable = !waiting && !failed && unavailable.length === 0 && workIds.length > 0;
  const labels = (items: DatedCommitment[]) => items.map(({ commitment }) => commitment.result).join(", ");
  return <div className="commitment-due-work-action" aria-live="polite">
    <p>{t(strings.commitmentEditor.previewDueWorkHint)}</p>
    {waiting && <p role="status">{t(strings.commitmentEditor.previewLinksLoading)}</p>}
    {failed && <p role="alert">{t(strings.commitmentEditor.previewLinksUnavailable)}</p>}
    {unlinked.length > 0 && <p role="note">{t(strings.commitmentEditor.previewUnlinked, { commitments: labels(unlinked) })}</p>}
    {unavailable.length > 0 && <p role="alert">{t(strings.commitmentEditor.previewUnresolvable, { commitments: labels(unavailable) })}</p>}
    <Button type="button" disabled={!resolvable || previewDisabled} onClick={() => onPreviewWork(workIds)}>{t(strings.commitmentEditor.previewDueWork, { count: workIds.length })}</Button>
  </div>;
}

export function CommitmentDeadlineMarker({ commitment, workspaceDate, calendarTimezone, dueDate }: {
  commitment: Commitment;
  workspaceDate: string;
  calendarTimezone: string;
  dueDate?: string;
}) {
  const { t, i18n } = useTranslation();
  const [detailsOpen, setDetailsOpen] = useState(false);
  const date = dueDate ?? commitmentDueDate(commitment, calendarTimezone);
  const overdue = date < workspaceDate;
  const formattedDate = date && new Intl.DateTimeFormat(i18n.resolvedLanguage, { dateStyle: "medium", timeZone: "UTC" }).format(new Date(`${date}T12:00:00Z`));

  return <article
    className={`calendar-source-deadline calendar-commitment-deadline${overdue ? " is-overdue" : ""}`}
    data-testid="calendar-commitment-deadline"
    data-overdue={overdue}
    data-commitment-id={commitment.id}
    style={{ "--calendar-category-hue": calendarCategoryHue("personal-planner/commitment") } as CSSProperties}
  >
    <span className="calendar-source-badge">{overdue && `${t(strings.commitmentEditor.overdue)} · `}{t(strings.commitmentEditor.calendarBadge)} · {t(strings.commitmentEditor[commitment.state === "active" ? "active" : "proposed"])}</span>
    <strong>{commitment.result}</strong>
    {formattedDate && <time dateTime={date}>{t(strings.commitmentEditor.calendarDueOn, { date: formattedDate })}</time>}
    <small>{t(strings.commitmentEditor.calendarBoundary)}</small>
    <details onToggle={(event) => setDetailsOpen(event.currentTarget.open)}>
      <summary data-testid="calendar-commitment-details">{t(strings.commitmentEditor.calendarDetails)}</summary>
      {commitmentClockUnresolved(commitment) && <p role="note">{t(strings.commitmentEditor.calendarClockUnresolved)}</p>}
      {detailsOpen && <CommitmentCard commitment={commitment} />}
    </details>
  </article>;
}

export function CommitmentDeadlineList({ commitments, workspaceDate, calendarTimezone, startDate, endDateExclusive, loading = false, unavailable = false, onPreviewWork, previewDisabled = false }: {
  commitments: readonly Commitment[];
  workspaceDate: string;
  calendarTimezone: string;
  startDate?: string;
  endDateExclusive?: string;
  loading?: boolean;
  unavailable?: boolean;
  onPreviewWork?: (workItemIds: string[]) => void;
  previewDisabled?: boolean;
}) {
  const { t } = useTranslation();
  const ranged = Boolean(startDate && endDateExclusive);
  const rows = commitments
    .filter((commitment) => commitment.state === "active" || commitment.state === "proposed")
    .map((commitment) => ({ commitment, date: commitmentDueDate(commitment, calendarTimezone) }))
    .filter(({ date }) => date && (ranged
      ? date >= (startDate ?? "") && date < (endDateExclusive ?? "")
      : date <= workspaceDate))
    .sort((left, right) => left.date.localeCompare(right.date) || left.commitment.result.localeCompare(right.commitment.result));

  return <section className="calendar-deadline-attention" aria-labelledby="calendar-commitments-heading" data-testid="calendar-commitments-attention">
    <h2 id="calendar-commitments-heading">{t(strings.commitmentEditor.calendarHeading)}</h2>
    {loading && !commitments.length && <p role="status">{t(strings.commitmentEditor.loading)}</p>}
    {unavailable && <p role="status">{t(strings.commitmentEditor.unavailable)}</p>}
    <CommitmentDueWorkAction rows={rows} onPreviewWork={onPreviewWork} previewDisabled={previewDisabled} />
    {rows.map(({ commitment, date }) => <CommitmentDeadlineMarker key={commitment.id} commitment={commitment} workspaceDate={workspaceDate} calendarTimezone={calendarTimezone} dueDate={date} />)}
    {!rows.length && !loading && !unavailable && <p>{t(strings.commitmentEditor.calendarNoDueItems)}</p>}
  </section>;
}
