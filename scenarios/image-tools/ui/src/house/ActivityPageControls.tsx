import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Moon, Pause, Play, X } from "lucide-react";
import { IconButton, Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { useWords } from "../app/words";
import { explainError } from "../app/problems";
import { type Job, jobsClient, JobState } from "../api/jobs";
import { schedule } from "../api/evidence";
import { formatNumber, formatTimestamp } from "../i18n/format";
import { active, assetName, download, failureKind, heldUntil, jobStatus, taskName } from "./jobs";
import { InlineError } from "./fields";
import "./ActivityPage.css";

export function TaskActions({ job, detailed = false }: { job: Job; detailed?: boolean }) {
  const w = useWords();
  const client = useQueryClient();
  const { notify, phone } = useWorkspace();
  const [cancel, set] = useState(false);
  const control = useMutation({
    mutationFn: async (action: "resume" | "tonight" | "pause" | "cancel") => {
      if (action === "cancel") await jobsClient.cancelJob({ id: job.id });
      else await schedule(job.id, action);
    },
    onSuccess: () => set(false),
    onError: (error) => notify(w(explainError(error).message)),
    onSettled: () => client.invalidateQueries({ queryKey: ["jobs"] }),
  });
  if (!active(job) || job.state === JobState.CANCELING) return null;
  const time = heldUntil(job);
  const settling = time && job.state !== JobState.QUEUED;
  const canPause = job.canPause ?? (job.state === JobState.QUEUED || download(job));
  const shortcuts = !phone || detailed;
  const disabled = control.isPending;
  if (!shortcuts && !time && !canPause) return null;
  return (
    <div className="ht-actions work-actions" aria-busy={disabled}>
      {time && !settling ? (
        <button type="button" className="line" disabled={disabled} onClick={() => control.mutate("resume")}>
          <Play size={16} />
          {w(time === "paused" ? "Carry on" : "Start now")}
        </button>
      ) : (
        canPause &&
        !settling && (
          <IconButton label={w("Pause")} disabled={disabled} onClick={() => control.mutate("pause")}>
            <Pause size={17} />
          </IconButton>
        )
      )}
      {shortcuts &&
        canPause &&
        (!time || time === "paused") &&
        (detailed ? (
          <button type="button" className="line" disabled={disabled} onClick={() => control.mutate("tonight")}>
            <Moon size={17} /> {w("Start at 11 PM")}
          </button>
        ) : (
          <IconButton label={w("Start at 11 PM")} disabled={disabled} onClick={() => control.mutate("tonight")}>
            <Moon size={17} />
          </IconButton>
        ))}
      {shortcuts &&
        (detailed ? (
          <button className="line tz-danger" type="button" disabled={disabled} onClick={() => set(true)}>
            {w("Cancel job")}
          </button>
        ) : (
          <IconButton label={w("Cancel job")} disabled={disabled} onClick={() => set(true)}>
            <X size={19} />
          </IconButton>
        ))}
      {disabled && (
        <span role="status" className="soft">
          {w("Updating…")}
        </span>
      )}
      {!cancel && <InlineError error={control.error} />}
      {cancel && (
        <Sheet title={w("Cancel this job?")} onClose={() => set(false)}>
          <div className="tz-form work-detail">
            <b>{[w(taskName(job)), assetName(job)].filter(Boolean).join(" · ")}</b>
            <p>
              {w(
                download(job)
                  ? "This stops the download."
                  : "This stops the work. Your original picture stays as it was.",
              )}
            </p>
            <InlineError error={control.error} />
            <button className="solid" type="button" disabled={disabled} onClick={() => control.mutate("cancel")}>
              {w("Cancel job")}
            </button>
          </div>
        </Sheet>
      )}
    </div>
  );
}

/** Keep terminal and scheduling facts authoritative even when the worker's
 * last free-form message still describes the previous phase. */
export function JobProgress({ job, compact = false }: { job: Job; compact?: boolean }) {
  const w = useWords();
  const hold = heldUntil(job);
  const running = !hold && (job.state === JobState.RUNNING || job.state === JobState.ADMITTING);
  const status = jobStatus(job);
  const progress = running ? Math.min(100, Math.max(0, job.progress || 0)) : 0;
  const estimate = job.estimatedSeconds;
  const elapsed = job.startedAt ? Math.max(0, Date.now() / 1000 - Number(job.startedAt.seconds)) : 0;
  const remaining =
    estimate > 0 && running && job.state === JobState.RUNNING
      ? Math.ceil(Math.min(estimate - elapsed, estimate * (1 - progress / 100)))
      : 0;
  const wait =
    remaining > 0
      ? "≈ " +
        formatNumber(remaining >= 90 ? Math.ceil(remaining / 60) : remaining) +
        " " +
        w(remaining >= 90 ? "min" : "s")
      : estimate > 0 && running && elapsed > estimate
        ? w("Taking longer than expected")
        : "";
  const message = job.state === JobState.FAILED ? job.error : job.message;
  // Keep the specific correction for invalid input. Capacity, policy
  // and restart failures already have localized guidance in the sheet.
  const reason = job.state === JobState.FAILED && failureKind(job);
  const summary =
    (reason && reason !== "fault" && (compact || reason !== "invalid_input")) ||
    (compact &&
      ((download(job) && message && message.toLowerCase().startsWith("downloading ")) ||
        (job.state === JobState.QUEUED && status !== "Waiting its turn")));
  const detail =
    !hold &&
    !summary &&
    job.state !== JobState.CANCELING &&
    job.state !== JobState.CANCELED &&
    job.message !== "pausing" &&
    message &&
    !["canceling", "canceled", "started", "completed", "waiting for capacity", status.toLowerCase()].includes(
      message.toLowerCase(),
    )
      ? explainError(message).message
      : "";
  const time =
    hold && hold !== "paused"
      ? formatTimestamp(hold, {
          month: "short",
          day: "numeric",
          hour: "numeric",
          minute: "2-digit",
          timeZoneName: "short",
        })
      : job.finishedAt
        ? formatTimestamp(Number(job.finishedAt.seconds) * 1000)
        : "";
  return (
    <span className="work-progress">
      <small>
        {w(status)}
        {progress > 0 && (
          <>
            {" "}
            · <bdi dir="ltr">{formatNumber(progress / 100, { style: "percent" })}</bdi>
          </>
        )}
        {wait && <> · {remaining > 0 ? <bdi dir="ltr">{wait}</bdi> : wait}</>}
        {time && " · " + time}
      </small>
      {detail && detail !== "Try again" && <small className="work-message">{w(detail)}</small>}
      {running && <progress aria-label={w(taskName(job))} value={progress || undefined} max={100} />}
    </span>
  );
}
