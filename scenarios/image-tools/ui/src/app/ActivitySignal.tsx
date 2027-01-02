import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { Check, CircleAlert, Clock3, Pause, WifiOff } from "lucide-react";
import { JobState, type Job } from "../api/jobs";
import { refreshModels } from "../house/data";
import { active, heldUntil, jobPath, jobStatus, setup, taskName, useJobs } from "../house/jobs";
import { useWords } from "./words";
import "./activity-signal.css";

// Show the task in hand before paused or scheduled work. Do not announce old
// results on launch, or repeat the announcement on a progress-only tick.
function priority(job: Job) {
  if (heldUntil(job)) return 3;
  if (job.state === JobState.RUNNING) return 0;
  return job.state === JobState.QUEUED ? 2 : 1;
}

export default function ActivitySignal({ silent = false }: { silent?: boolean }) {
  const w = useWords();
  const client = useQueryClient();
  const { data, error } = useJobs();
  const jobs = data?.pages[0]?.jobs;
  const seen = useRef(new Map<string, Job>());
  const [result, setResult] = useState<Job>();
  useEffect(() => {
    if (!jobs || error) return;
    // Completed receipts can already be off the first history page after a
    // large batch. Invalidate dependencies even when there is no result to show.
    const live = new Map(jobs.filter(active).map(job => [job.id, job]));
    const finished = [...seen.current.values()].filter(job => !live.has(job.id));
    seen.current = live;
    if (!finished.length) return;
    if (finished.some(setup)) refreshModels(client);
    void client.invalidateQueries({ queryKey: ["spending"] });
    const ids = new Set(finished.map(job => job.id));
    setResult(jobs.find(job => ids.has(job.id)));
  }, [jobs, error, client]);
  useEffect(() => {
    if (!result) return;
    const timer = setTimeout(() => setResult(undefined), 10000);
    return () => clearTimeout(timer);
  }, [result]);

  const running = jobs?.filter(active).sort((a, b) => priority(a) - priority(b)) ?? [];
  const job = running[0] ?? result;
  if (!job || silent) return null;
  const paused = heldUntil(job);
  const progress = !error && !paused && job.state === JobState.RUNNING && job.progress > 0
    ? Math.min(100, Math.round(job.progress)) : undefined;
  const status = w(error ? "Reconnecting…" : jobStatus(job));
  const Icon = error ? WifiOff : paused ? Pause : active(job) ? Clock3 :
    job.state === JobState.SUCCEEDED ? Check : CircleAlert;
  const title = w(taskName(job));
  return (
    <Link className="tz-signal" to={running.length > 1 ? "/activity" : jobPath(job.id)}>
      <Icon size={18} />
      <span>
        <strong>{title}</strong>
        <span>{status}{progress ? " · " + String(progress) + "%" : ""}</span>
      </span>
      {running.length > 1 && <bdi>+{running.length - 1}</bdi>}
      {progress && <i aria-hidden="true" style={{ width: String(progress) + "%" }} />}
    </Link>
  );
}
