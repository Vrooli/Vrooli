import { Button } from "@vrooli/react-component-library/Button/2";
import type { SchedulePreviewJob } from "../api/calendar";
import type { useSchedulePreviewJob } from "../hooks/useSchedulePreviewJob";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

export function ScheduleJobStatus({ background, reviewDisabled, reviewed, onReview }: {
  background: ReturnType<typeof useSchedulePreviewJob>;
  reviewDisabled: boolean;
  reviewed: boolean;
  onReview: (job: SchedulePreviewJob) => void;
}) {
  const { t } = useTranslation();
  const copy = strings.scheduleRange;
  const { job } = background;
  const showJob = job && !reviewed && !background.starting;
  if (!showJob && !background.starting && !background.commandError) return null;

  return (
    <section className="schedule-job-status" aria-label={t(copy.background)}>
      {background.starting && <p role="status">{t(copy.startingBackground)}</p>}
      {showJob && (
        <>
          {background.canCancel && <>
            <p role="status">{t(job.state === "queued" ? copy.queued : copy.running, { completed: job.completed, total: job.total })}</p>
            <progress aria-label={t(copy.progress)} value={job.completed} max={Math.max(job.total, 1)} />
            <Button type="button" variant="secondary" disabled={background.canceling || Boolean(background.retryStart)}
              pending={background.canceling} pendingLabel={t(copy.canceling)} onClick={background.cancel}>{t(copy.cancelBackground)}</Button>
          </>}
          {job.state === "ready" && (job.proposal && job.input
            ? <Button type="button" variant="primary" disabled={reviewDisabled || background.busy} onClick={() => onReview(job)}>{t(copy.reviewBackground)}</Button>
            : <p role="alert">{t(copy.incompleteBackground)}</p>)}
          {job.state === "canceled" && <p role="status">{t(copy.backgroundCanceled)}</p>}
          {job.state === "failed" && <p role="alert">{job.failure || t(copy.backgroundFailed)}</p>}
        </>
      )}
      {background.statusError && <p role="alert">{t(copy.backgroundStatusError)}</p>}
      {background.commandError && <p role="alert">{t(background.commandKind === "cancel" ? copy.cancelError
        : background.retryStart ? copy.startUnconfirmed : copy.startError)}</p>}
      {background.retryStart && <Button type="button" variant="secondary" onClick={background.retryStart}>{t(copy.retryBackgroundStart)}</Button>}
    </section>
  );
}
