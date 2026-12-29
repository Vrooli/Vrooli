import { useMemo } from "react";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

import {
  type ReviewDetail,
  type ReviewEvent,
  type ReviewFinding,
} from "../api/review";

import { basisGlyph } from "./reviewBasis";
function FindingRow({ row }: { row: ReviewFinding }) {
  const { t } = useTranslation();

  return (
    <li
      className="rounded-control border border-app-border p-3 text-sm"
      data-severity={row.severity}
    >
      <span className="font-medium">{row.finding}</span>
      <span className="block text-xs text-app-muted-foreground">
        {row.severity} {t(strings.reviewLedger.owner)} {row.owner ?? "unrouted"}{" "}
        · {row.action}
      </span>
    </li>
  );
}

/** One reading in the thread: an operator verdict, a critic score, or an owner's reply. */
function ThreadEvent({ event }: { event: ReviewEvent }) {
  const { t } = useTranslation();

  const glyph = basisGlyph(event.judge);
  const who =
    event.judge === "operator" || !event.judge
      ? "you"
      : event.judge.startsWith("critic:check-")
        ? "check"
        : event.judge.replace("critic:", "AI · ");
  const head = [
    event.aspect ?? "overall",
    typeof event.score === "number" ? `${String(event.score)}/10` : null,
    event.decision && event.decision !== "rate_only" ? event.decision : null,
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <li
      className="flex gap-3 border-l-2 border-app-border pl-3 text-sm"
      data-judge={event.judge ?? "owner"}
    >
      <span aria-hidden className="pt-0.5" title={who}>
        {glyph}
      </span>
      <div className="flex flex-col gap-1">
        <span className="text-xs text-app-muted-foreground">
          {who}
          {event.at ? ` · ${event.at}` : ""}
        </span>
        {head && <span className="font-medium">{head}</span>}
        {event.owner && (
          <span className="text-xs">
            {t(strings.reviewLedger.about)}{" "}
            <span className="font-medium">{event.owner}</span>
          </span>
        )}
        {event.parts?.length ? (
          <ul className="flex flex-col gap-1">
            {event.parts.map((part) => (
              <li
                key={`${part.kind}:${part.ref}`}
                className="text-xs italic text-app-muted-foreground"
              >
                “{part.quote ?? part.ref}”
              </li>
            ))}
          </ul>
        ) : null}
        {event.note && <p className="whitespace-pre-wrap">{event.note}</p>}
      </div>
    </li>
  );
}

function Thread({ detail }: { detail: ReviewDetail }) {
  const { t } = useTranslation();

  const events = useMemo(() => {
    const rows: ReviewEvent[] = [
      ...detail.critiques.map((row) => ({
        ...row,
        judge: row.judge ?? "critic:unstated",
      })),
      ...detail.verdicts.map((row) => ({
        ...row,
        judge: row.judge ?? "operator",
      })),
      ...detail.dispositions,
    ];
    return rows.sort((a, b) => (a.at ?? "").localeCompare(b.at ?? ""));
  }, [detail]);
  if (events.length === 0) {
    return (
      <p className="text-sm text-app-muted-foreground">
        {t(strings.reviewLedger.noReviewsYet)}
      </p>
    );
  }
  return (
    <ul className="flex flex-col gap-3" data-testid="review-thread">
      {events.map((event, index) => (
        <ThreadEvent
          key={`${event.judge ?? "owner"}-${String(index)}`}
          event={event}
        />
      ))}
    </ul>
  );
}

/** The draft list: the sidebar rail. Filter by name; each row shows its number and open work. */

export { FindingRow, Thread };
