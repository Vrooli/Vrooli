import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, Eye, Trash2 } from "lucide-react";
import { Link } from "react-router-dom";
import { IconButton, Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { useGo } from "../app/navigation";
import { useWords } from "../app/words";
import { clearJobRating, type Job, JobState, MAX_RATING, MAX_RATING_NOTE, rateJob } from "../api/jobs";
import { type QuarantinedOutput } from "../api/quarantine";
import { recordSafetyFeedback, type FeedbackChoice } from "../api/safetyFeedback";
import { adaptersClient } from "../api/evidence";
import { blobUrl } from "../api/client";
import { stepsApi } from "../api/steps";
import { formatTimestamp } from "../i18n/format";
import { JobProgress, TaskActions } from "./ActivityPageControls";
import { JobReport } from "./ActivityPageReport";
import { hasReport } from "./ActivityPageReports";
import {
  type Activity,
  activityKey,
  active,
  assetName,
  download,
  heldUntil,
  outcomeUnavailable,
  setup,
  taskName,
  useJob,
  useJobs,
  jobPath,
} from "./jobs";
import { refreshModels } from "./data";
import { InlineError } from "./fields";

type DetailProps = { id: string; withheld: QuarantinedOutput[]; close: () => void };

export function ActivityDetail({ id, withheld, close }: DetailProps) {
  const w = useWords();
  const { data: job, error, refetch } = useJob(id);
  return (
    <Sheet title={w(job ? taskName(job) : "Job details")} onClose={close}>
      <div className="tz-form work-detail">
        <InlineError error={error} retry={() => void refetch()} />
        {!job && !error && <p role="status">{w("Checking status…")}</p>}
        {job && <JobDetail job={job} withheld={withheld} close={close} />}
      </div>
    </Sheet>
  );
}

function advice(job: Job) {
  if (outcomeUnavailable(job))
    return "The job stopped, but its final status could not be saved. Check your storage and saved work before starting again.";
  if (job.state === JobState.CANCELING || (heldUntil(job) && job.state !== JobState.QUEUED))
    return "Waiting for the worker to stop and release its resources.";
  if (heldUntil(job))
    return heldUntil(job) === "paused"
      ? "Paused until you choose to continue."
      : "The start time is shown in your time zone.";
  if (active(job)) return "You can leave this screen. Work continues in the background.";
  if (job.state === JobState.CANCELED) return "This job stopped without a result.";
  if (job.state !== JobState.FAILED) return;
  switch (job.resultMeta.failure_kind) {
    case "invalid_input":
      return "Check the photo, selection and settings before trying again.";
    case "capacity":
      return "Wait for other work to finish or choose a smaller model.";
    case "interrupted":
      return "The service restarted. Review the last saved step before trying again.";
    case "safety_unavailable":
      return "This computer needs the safety checker before it can finish the picture.";
    case "refused":
      switch (job.resultMeta.refusal_reason) {
        case "backend_unavailable":
          return "Open Models to check what still needs to be installed.";
        case "spending":
          return "Check the spending limit or choose a local tool.";
        case "spending_unavailable":
          return "Online work stopped because the spending record was unavailable. Try later or use a local tool.";
        case "consent":
          return "Review the permission to send this picture online.";
        case "cooldown":
          return "Use a local model while the online service is paused.";
        default:
          return "Check the rules for this picture. Changing models cannot override them.";
      }
    default:
      return download(job)
        ? "Check the connection and available space before retrying the download."
        : setup(job)
          ? "Open Models to check what still needs to be installed."
          : "Your original is safe. You can review this step or try another model.";
  }
}

function JobDetail({ job, withheld, close }: Omit<DetailProps, "id"> & { job: Job }) {
  const w = useWords();
  const { expert } = useWorkspace();
  const id = assetName(job);
  const failed = job.state === JobState.FAILED;
  const policy = job.resultMeta.failure_kind === "refused" || job.resultMeta.safety_review === "refused";
  const held =
    job.resultMeta.safety_review === "refused" ||
    (withheld.length > 0 && job.resultMeta.safety_review !== "partial_refused");
  const spending = ["spending", "spending_unavailable"].includes(job.resultMeta.refusal_reason ?? "");
  const note = advice(job);
  const submitted = job.createdAt && formatTimestamp(Number(job.createdAt.seconds) * 1000);
  const finished = job.finishedAt && formatTimestamp(Number(job.finishedAt.seconds) * 1000);
  return (
    <>
      {id && <b>{id}</b>}
      <div role="status">
        <JobProgress job={job} />
      </div>
      {note && <p className="soft">{w(note)}</p>}
      {outcomeUnavailable(job) && (
        <Link className="line" to="/computer">
          {w("This computer")}
        </Link>
      )}
      {active(job) && <TaskActions job={job} detailed />}
      {active(job) && job.canPause && (!heldUntil(job) || heldUntil(job) === "paused") && (
        <small className="soft">{w("11 PM uses the clock on the computer running the job.")}</small>
      )}
      {submitted && submitted !== finished && (
        <small className="soft">
          {w("Submitted")} · {submitted}
        </small>
      )}
      {expert && (
        <details>
          <summary>{w("Job details")}</summary>
          <pre className="ht-code">
            {JSON.stringify(
              {
                id: job.id,
                operation: job.operation,
                model: job.resultMeta.model_id || id,
                tier: job.resultMeta.execution_tier || job.resultMeta.tier || job.request?.tier,
                capacity_wait: job.resultMeta.capacity_wait === "true" ? job.message : undefined,
                capacity_retries: job.resultMeta.capacity_retries,
                gpu_claim_bytes: job.resultMeta.gpu_claim_bytes || job.resultMeta.gpu_capacity_claim_bytes,
                gpu_residency: job.resultMeta.gpu_residency,
                gpu_driver_reserved_bytes: job.resultMeta.gpu_driver_reserved_bytes,
                gpu_observed_free_bytes: job.resultMeta.gpu_observed_free_bytes,
                gpu_unobserved_grants_bytes: job.resultMeta.gpu_unobserved_grants_bytes,
                gpu_available_before_claim_bytes: job.resultMeta.gpu_available_before_claim_bytes,
                inference_placement: job.resultMeta.inference_placement,
                inference_cuda_allocator_limit_bytes: job.resultMeta.inference_cuda_allocator_limit_bytes,
                inference_cuda_peak_reserved_bytes: job.resultMeta.inference_cuda_peak_reserved_bytes,
                backend: job.resultMeta.backend || job.request?.backend,
                priority: job.priority,
                failure: job.resultMeta.failure_kind,
                cost_usd: job.resultMeta.cost_usd,
              },
              null,
              2,
            )}
          </pre>
        </details>
      )}
      {held && <Feedback jobId={job.id} outputRef={withheld[0]?.originalRef} />}
      {policy &&
        (job.resultMeta.refusal_reason === "backend_unavailable" ? (
          <Link
            className="line"
            to={"/toolkit?tab=models&operation=" + encodeURIComponent(job.request?.operation || job.operation)}
          >
            {w("See the models")}
          </Link>
        ) : spending ? (
          <Link className="line" to="/computer#spending">
            {w("Spending")}
          </Link>
        ) : (
          <Link className="line" to="/rules">
            {w("Rules")}
          </Link>
        ))}
      {!held && !setup(job) && !hasReport(job) && <SavedEdits job={job} />}
      {!policy && !held && !outcomeUnavailable(job) && (failed || setup(job) || job.state === JobState.CANCELED) && (
        <Recovery job={job} close={close} />
      )}
      {!policy && !held && !setup(job) && job.state === JobState.SUCCEEDED && (
        <>
          {hasReport(job) ? <JobReport job={job} /> : <Result job={job} withheld={withheld} />}
          <Rating job={job} close={close} />
        </>
      )}
    </>
  );
}

function SavedEdits({ job }: { job: Job }) {
  const w = useWords();
  const edits = useQuery({
    queryKey: ["job-edits", job.id, job.state],
    queryFn: () => stepsApi.list({ job_id: job.id }),
    staleTime: 10_000,
    retry: false,
  });
  return (
    <>
      {edits.isLoading && (
        <p role="status" className="soft">
          {w("Looking for your saved edit…")}
        </p>
      )}
      <InlineError error={edits.error} retry={() => void edits.refetch()} />
      {edits.data?.map((p) => (
        <Link
          key={p.id}
          className="line"
          to={"/studio/" + encodeURIComponent(p.photo_id || "new") + "?picture=" + encodeURIComponent(p.id)}
        >
          {w("Continue in Studio")}
          {p.title && !p.cover && !p.input_cover ? " · " + p.title : ""}
        </Link>
      ))}
    </>
  );
}

function Recovery({ job, close }: { job: Job; close: () => void }) {
  const w = useWords();
  const client = useQueryClient();
  const { notify } = useWorkspace();
  const navigate = useGo();
  const id = assetName(job);
  const retry = useMutation({
    mutationFn: async () => {
      if (!id || !download(job)) throw new Error("Choose a model to download.");
      const response =
        job.operation === "adapter_install"
          ? await adaptersClient.installAdapter({ id })
          : await import("../api/models").then(({ modelsClient }) => modelsClient.installModel({ id }));
      if (!response.alreadyInstalled && !response.jobId)
        throw new Error("Check Activity before starting the same work again.");
      return response;
    },
    onSuccess: ({ alreadyInstalled, jobId }) => {
      notify(w(alreadyInstalled ? "Already installed" : "Download started"));
      refreshModels(client);
      if (jobId && !alreadyInstalled) navigate(jobPath(jobId), { replace: true });
      else close();
    },
    onSettled: () => client.invalidateQueries({ queryKey: ["jobs"] }),
  });
  const prior = useJobs().jobs.find((j) => active(j) && j.operation === job.operation && assetName(j) === id);
  const learned = job.operation === "adapter_install";
  const details = learned ? "/toolkit?tab=learned&adapter=" : "/toolkit?tab=models&model=";
  const stopped = job.state === JobState.FAILED || job.state === JobState.CANCELED;
  return (
    <>
      <div className="ht-actions">
        {stopped &&
          download(job) &&
          id &&
          (prior ? (
            <Link className="line" to={jobPath(prior.id)}>
              {w("View download")}
            </Link>
          ) : (
            <button className="line" type="button" disabled={retry.isPending} onClick={() => retry.mutate()}>
              {w(retry.isPending ? "Starting download…" : "Try again")}
            </button>
          ))}
        {id && job.operation !== "backend_ensure" && (
          <Link className="line" to={details + encodeURIComponent(id)}>
            {w(learned ? "View adapter" : "View model")}
          </Link>
        )}
        {stopped && (
          <Link className="line" to="/computer">
            {w("This computer")}
          </Link>
        )}
        {(!id || job.operation === "backend_ensure") && (
          <Link className="line" to="/toolkit?tab=models">
            {w("Models")}
          </Link>
        )}
      </div>
      <InlineError error={retry.error} />
    </>
  );
}

function Result({ job, withheld }: { job: Job; withheld: QuarantinedOutput[] }) {
  const w = useWords();
  const navigate = useGo();
  const { guest } = useWorkspace();
  const [index, select] = useState(0);
  const [visible, reveal] = useState<string | null>();
  const [unavailable, missing] = useState(false);
  const blocked = new Set([
    ...withheld.map((item) => item.originalRef),
    ...(job.resultMeta.safety_refused_refs?.split(",") ?? []),
  ]);
  // Treat the positive list as authoritative if only some variants passed.
  const allowed =
    job.resultMeta.safety_review === "partial_refused"
      ? new Set(job.resultMeta.safety_allowed_refs?.split(",") ?? [])
      : undefined;
  const refs = (job.resultRefs.length ? job.resultRefs : [job.resultRef]).filter(
    (ref) =>
      /^out\/[\w.-]+\.(png|jpe?g|webp|gif|avif)$/i.test(ref) && !blocked.has(ref) && (!allowed || allowed.has(ref)),
  );
  const ref = refs[index];
  if (!ref || guest) return null;
  const marked = job.resultMeta.cover_refs?.split(",").filter(Boolean);
  const needsCover = (image: string) =>
    job.resultMeta.private === "true" || (marked?.length ? marked.includes(image) : job.resultMeta.cover === "true");
  const covered = needsCover(ref);
  const move = (n: number) => {
    missing(false);
    select(n);
    const next = refs[n];
    reveal(next && !needsCover(next) ? next : null);
  };
  return (
    <>
      {visible !== ref ? (
        <button className="line" type="button" onClick={() => reveal(ref)}>
          <Eye size={18} /> {w(covered ? "Show this photo" : "Show result")}
          {visible === undefined && refs.length > 1 && " · " + String(refs.length)}
        </button>
      ) : unavailable ? (
        <>
          <p role="status">{w("The picture could not load. The job history remains available.")}</p>
          <button type="button" className="line" onClick={() => missing(false)}>
            {w("Try again")}
          </button>
        </>
      ) : (
        <>
          <img key={ref} className="ht-output" alt={w("Result")} src={blobUrl(ref)} onError={() => missing(true)} />
          {!covered && (
            <button
              className="line"
              type="button"
              onClick={() => navigate("/studio/new?input=" + encodeURIComponent(ref))}
            >
              {w("Open in Studio")}
            </button>
          )}
        </>
      )}
      {visible !== undefined && refs.length > 1 && (
        <div className="ht-actions">
          <IconButton label={w("Previous result")} disabled={index === 0} onClick={() => move(index - 1)}>
            <ChevronLeft size={18} />
          </IconButton>
          <span role="status" dir="ltr">
            {index + 1} / {refs.length}
          </span>
          <IconButton label={w("Next result")} disabled={index + 1 >= refs.length} onClick={() => move(index + 1)}>
            <ChevronRight size={18} />
          </IconButton>
        </div>
      )}
    </>
  );
}

function Rating({ job, close }: { job: Job; close: () => void }) {
  const w = useWords();
  const { notify } = useWorkspace();
  const client = useQueryClient();
  const [note, set] = useState(job.rating?.note ?? "");
  const [rating, rate] = useState(job.rating?.score ?? 0);
  const update = useMutation({
    mutationFn: async () => {
      if (rating) return rateJob(job.id, rating, note);
      await clearJobRating(job.id);
    },
    onSuccess: (saved) => {
      // Older completed pages are cached while active work changes.
      client.setQueryData<Activity>(
        activityKey,
        (data) =>
          data && {
            ...data,
            pages: data.pages.map((page) => ({
              ...page,
              jobs: page.jobs.map((item) => (item.id === job.id ? { ...item, rating: saved } : item)),
            })),
          },
      );
      refreshModels(client);
      void client.invalidateQueries({ queryKey: ["jobs"] });
      notify(w(rating ? "Rating saved" : "Rating cleared"));
      close();
    },
  });
  return (
    <>
      <div className="ht-actions" role="group" aria-label={w("Rating")}>
        <span className="soft">{w("Rating")}</span>
        {Array.from({ length: MAX_RATING }, (_, i) => i + 1).map((n) => (
          <button
            type="button"
            key={n}
            disabled={update.isPending}
            className="chip"
            onClick={() => rate(n)}
            aria-pressed={rating === n}
          >
            {n}
          </button>
        ))}
        {job.rating && rating > 0 && (
          <IconButton disabled={update.isPending} label={w("Clear rating")} onClick={() => rate(0)}>
            <Trash2 size={16} />
          </IconButton>
        )}
      </div>
      {(rating > 0 || !!job.rating || !!note) && (
        <label>
          {w("Note")}
          <textarea
            disabled={update.isPending || (!rating && !!job.rating)}
            maxLength={MAX_RATING_NOTE}
            value={note}
            onChange={(e) => set(e.target.value)}
          />
        </label>
      )}
      <button
        className="solid"
        type="button"
        onClick={() => update.mutate()}
        disabled={update.isPending || (!rating && !job.rating)}
      >
        {w(update.isPending ? "Saving…" : !rating && job.rating ? "Clear rating" : "Rate result")}
      </button>
      <InlineError error={update.error} />
    </>
  );
}

export function Feedback({ jobId, outputRef }: { jobId: string; outputRef?: string }) {
  const w = useWords();
  const feedback = useMutation({
    mutationFn: (choice: FeedbackChoice) => recordSafetyFeedback(jobId, choice, { outputRef }),
  });
  return (
    <div>
      <p className="soft">{w("Your feedback helps review the check. The picture stays withheld.")}</p>
      <div className="ht-actions">
        {(["legitimate", "confirmed", "uncertain"] as const).map((value, i) => (
          <button
            className="line"
            type="button"
            key={value}
            disabled={feedback.isPending}
            aria-pressed={feedback.isSuccess && feedback.variables === value}
            onClick={() => feedback.mutate(value)}
          >
            {w(["That is wrong", "Right to stop it", "Unsure"][i] || value)}
          </button>
        ))}
      </div>
      {feedback.isSuccess && <p role="status">{w("Feedback saved")}</p>}
      <InlineError error={feedback.error} />
    </div>
  );
}
