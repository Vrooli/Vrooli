import type { SavedPlanAssessment } from "../../api/profile";
import { Link } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate, formatNumber } from "../../i18n/format";
import { localDateString } from "../../lib/dates";
import { mealSlots } from "./setupDraft";
import { savedPlanFindingStatusKey, savedPlanReasonText } from "./savedPlanLabels";

const copy = strings.setupPlanImpact;

export function SavedPlanImpact({ impact, workspaceId }: { impact: SavedPlanAssessment; workspaceId?: string }) {
  const { t } = useTranslation();
  const first = impact.findings.find(({ previousStatus }) => previousStatus === "eligible") ?? impact.findings[0];
  if (!first || impact.unavailable) return null;
  const monday = new Date(`${first.date}T12:00:00`);
  monday.setDate(monday.getDate() - (monday.getDay() + 6) % 7);
  const week = workspaceId
    ? `/week?${new URLSearchParams({ workspace: workspaceId, start: localDateString(monday), date: first.date, range: "day" })}`
    : undefined;
  return <section aria-label={t(copy.title)} className="space-y-3 rounded-lg border border-app-border bg-app-surface-muted p-3 sm:p-4">
    <div>
      <h3 className="text-lg font-semibold">{t(copy.title)}</h3>
      <p className="mt-1 text-sm text-app-muted-foreground">{t(copy.keepPlan)}</p>
    </div>
    <ul className="divide-y divide-app-border">
      {impact.findings.map((finding) => {
        const slot = mealSlots.find((item) => item === finding.slotName);
        const slotLabel = slot ? t(strings.setupWizard.mealLabels[slot]) : finding.slotName;
        return <li key={`${finding.date}:${finding.slotName}:${finding.recipeId}`} className="space-y-1 break-words py-3 text-sm">
          <p className="text-app-muted-foreground">
            {formatDate(new Date(`${finding.date}T12:00:00`), { dateStyle: "medium" })} · {slotLabel}
          </p>
          <p className="font-semibold">{finding.recipeName || t(copy.unknownMeal)}
            {finding.recipeRevision > 0n && <span className="ms-2 font-normal text-app-muted-foreground">
              {t(strings.recipe.revision, { revision: formatNumber(finding.recipeRevision) })}
            </span>}
          </p>
          <ul className="flex flex-wrap gap-2" aria-label={t(copy.mealStatus)}>
            <li className="rounded-full border border-app-border bg-app-surface px-2 py-0.5 font-semibold">
              {t(savedPlanFindingStatusKey(finding.status))}
            </li>
            {finding.previousStatus === "eligible" && <li className="rounded-full border border-app-border bg-app-surface px-2 py-0.5">{t(copy.newlyAffected)}</li>}
            {finding.locked && <li className="rounded-full border border-app-border bg-app-surface px-2 py-0.5">{t(copy.locked)}</li>}
          </ul>
          {finding.reasons.length > 0 && <ul className="list-disc ps-5 text-app-muted-foreground">
            {finding.reasons.map((reason, index) => <li key={`${reason.code}:${reason.rule}:${index}`}>{savedPlanReasonText(t, reason)}</li>)}
          </ul>}
        </li>;
      })}
    </ul>
    {week && <Link to={week} className="inline-flex min-h-11 items-center text-app-primary underline">{t(copy.reviewWeek)}</Link>}
  </section>;
}
