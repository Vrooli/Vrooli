import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { useWords } from "../app/words";
import { JobState } from "../api/jobs";
import { type ModelEvidence } from "../api/evidence";
import type { ModelStorageReport } from "../api/models";
import { bytes, refreshModels } from "./data";
import { InlineError } from "./fields";
import { active, heldUntil, jobPath, outcomeUnavailable, useJob } from "./jobs";
import { JobProgress, TaskActions } from "./ActivityPageControls";

// A file arrives on the computer, then the runtime checks it. The checkmark
// only appears after a successful receipt. Meaning also appears in the text.
function Transfer({ done = false, moving = false }: { done?: boolean; moving?: boolean }) {
  return (
    <div className="ht-illustration" data-moving={moving} aria-hidden="true">
      <svg
        fill="none"
        stroke="currentColor"
        viewBox="0 0 220 72"
        width={220}
        height={72}
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <path d="M51 53H33a13 13 0 0 1-2-26 17 17 0 0 1 33 6 10 10 0 0 1 0 20H51Z" fill="var(--card)" />
        <path d="M41 35h12m-12 6h8" />
        {!done && <path d="M76 41h55" className="ht-track" />}
        <rect x="136" y="14" width="64" height="44" rx="6" fill="var(--card)" />
        <path d="M136 49h64m-42 15h20m-15-6v6m10-6v6" />
        <g className="ht-marker">
          <rect x="156" y="22" width="24" height="20" rx="3" stroke="none" />
          <path stroke="white" d={done ? "m162 32 4 4 8-8" : "M168 26v11m-4-4 4 4 4-4"} />
        </g>
      </svg>
    </div>
  );
}

export function SetupReceipt({
  download,
  evidence,
  storage,
  check = false,
  freeSpace,
}: {
  download: number;
  evidence?: ModelEvidence;
  storage?: ModelStorageReport | null;
  check?: boolean;
  freeSpace: () => void;
}) {
  const w = useWords();
  const size = evidence?.local_file ? 0 : evidence?.model_bytes || download;
  const extra = evidence?.setup_bytes ?? 0;
  const peak = (evidence?.peak_bytes || size) + extra;
  const short = storage && !check && peak > Number(storage.headroomBytes);
  return (
    <>
      {!check && !evidence?.local_file && <Transfer />}
      <div className="ht-receipt">
        {evidence?.local_file ? (
          <p>{w("Use the original file on this computer.")}</p>
        ) : (
          <div className="ht-stat">
            <span>{w(check ? "Files to check" : "Model files")}</span>
            <b dir={size > 0 ? "ltr" : "auto"}>{size > 0 ? "≈ " + bytes(size) : w("Size unknown")}</b>
          </div>
        )}
        {extra > 0 && (
          <p className="ht-stat">
            <span>{w("Extra space for Python on first use")}</span>
            <b dir="ltr">≈ {bytes(extra)}</b>
          </p>
        )}
        {!check && !!evidence?.peak_bytes && (
          <>
            <div className="ht-stat ht-total">
              <span>{w("Including temporary files")}</span>
              <b dir="ltr">≈ {bytes(peak)}</b>
            </div>
            <small>{w("Size varies by system.")}</small>
          </>
        )}
        {storage && (
          <div className="ht-stat">
            <span>{w("Available above the disk reserve")}</span>
            <b dir="ltr">{bytes(Math.max(0, Number(storage.headroomBytes)))}</b>
          </div>
        )}
      </div>
      {short && (
        <p role="status">
          {w("Space may run short during setup. The computer checks again before downloading.")}{" "}
          <button type="button" className="line" onClick={freeSpace}>
            {w("Free up space")}
          </button>
        </p>
      )}
    </>
  );
}

export function SetupProgress({ id, onRetry, inline = false }: { id: string; onRetry?: () => void; inline?: boolean }) {
  const w = useWords();
  const client = useQueryClient();
  const lookup = useJob(id);
  const job = lookup.data;
  const unresolved = !!job && outcomeUnavailable(job);
  const running = !!job && !unresolved && active(job);
  const success = !unresolved && job?.state === JobState.SUCCEEDED;
  const failed = !unresolved && job?.state === JobState.FAILED;
  const stopped = !unresolved && job?.state === JobState.CANCELED;
  const done = success || failed || stopped;
  useEffect(() => {
    if (!done) return;
    refreshModels(client);
    void client.invalidateQueries({ queryKey: ["jobs"] });
  }, [client, id, done]);

  return (
    <div className="ht-setup">
      <InlineError error={lookup.error} retry={() => void lookup.refetch()} />
      {!job && !lookup.error && <p role="status">{w("Checking progress…")}</p>}
      {job && (
        <>
          {!inline && (running || success) && (
            <Transfer done={success} moving={job.state === JobState.RUNNING && !heldUntil(job) && !lookup.error} />
          )}
          <div role={failed || unresolved ? "alert" : "status"}>
            <JobProgress job={job} compact={inline} />
          </div>
          {!inline && running && <small>{w("You can close this window. Follow setup in Activity.")}</small>}
        </>
      )}
      <div className="ht-actions">
        {(!inline || unresolved) && <Link className="line" to={jobPath(id)}>
          {w("Open in Activity")}
        </Link>}
        {job && running && <TaskActions job={job} detailed={!inline} />}
        {(done || (inline && !!lookup.error && !job)) && onRetry && (
          <button className="line" type="button" onClick={onRetry}>
            {w(failed || stopped ? "Review setup" : "Continue")}
          </button>
        )}
      </div>
    </div>
  );
}
