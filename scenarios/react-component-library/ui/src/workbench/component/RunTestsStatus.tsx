import { CircleAlert, Info } from "lucide-react";

import { useTranslation } from "../../i18n";
import { formatDay, timestampToDate } from "../data";
import { Banner } from "../primitives";
import type { RunOutcome, RunQueueState } from "./useRunComponentTest";

/**
 * What the last "Run tests" did, when it did something a person cannot see in
 * the rollup: it failed, or it found nothing changed and reused the old report.
 */
export function RunTestsStatus({
  error,
  outcome,
  queue = null,
}: {
  error: unknown;
  outcome: RunOutcome | null;
  /** Where the run in flight stands in the API's browser queue; null when none is in flight or the API did not say. */
  queue?: RunQueueState;
}) {
  const { t } = useTranslation();
  if (queue?.state === "waiting") {
    return (
      <Banner tone="ice" icon={<Info aria-hidden size={15} />}>
        {t("workbench.component.runQueued", {
          defaultValue: "Waiting for the test browser: place {{position}} in the queue.",
          position: queue.position,
        })}
      </Banner>
    );
  }
  if (error) {
    return (
      <Banner tone="red" icon={<CircleAlert aria-hidden size={15} />}>
        {error instanceof Error
          ? error.message
          : t("workbench.component.runFailed", { defaultValue: "The test run failed." })}
      </Banner>
    );
  }
  if (!outcome?.reused) return null;
  const testedAt = timestampToDate(outcome.report.createdAt);
  return (
    <Banner tone="ice" icon={<Info aria-hidden size={15} />}>
      {testedAt
        ? t("workbench.component.runReused", {
            defaultValue: "Reused the existing report: no source change since {{date}}.",
            date: formatDay(testedAt),
          })
        : t("workbench.component.runReusedUndated", {
            defaultValue: "Reused the existing report: no source change since it ran.",
          })}
    </Banner>
  );
}
