import { selectors } from "../consts/selectors";
import { formatTimestamp } from "../i18n/format";
import { useGo } from "../app/navigation";
import { useState } from "react";
import { useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  Check,
  Clock3,
  Download,
  Eye,
  Image,
  Moon,
  Pause,
  Play,
  Shield,
  Trash2,
  X,
} from "lucide-react";
import { Link } from "react-router-dom";
import { Header, IconButton, Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { clearJobRating, type Job, jobsClient, JobState, rateJob } from "../api/jobs";
import { listQuarantinedOutputs, type QuarantinedOutput } from "../api/quarantine";
import { recordSafetyFeedback, type FeedbackChoice } from "../api/safetyFeedback";
import { adaptersClient, schedule } from "../api/evidence";
import { blobUrl } from "../api/client";
import { LibraryWork } from "./LibraryWork";
import { active, assetName, download, taskName, useJobs } from "./jobs";
import { SpaceWarning } from "./ComputerPage";
import { refreshModels } from "./data";
import { InlineError } from "./fields";
import { useWords } from "../app/words";

export function ActivityPage() {
  const w = useWords();
  const { jobs, error, isLoading, refetch, hasNextPage, fetchNextPage, isFetchingNextPage } = useJobs();
  const [view, setView] = useState<Job>();
  const held = useInfiniteQuery({
    queryKey: ["held"],
    initialPageParam: 0,
    queryFn: ({ pageParam }) => listQuarantinedOutputs(25, pageParam),
    getNextPageParam: (last, _pages, n) =>
      n + last.outputs.length < last.total && last.outputs.length ? n + last.outputs.length : undefined,
    retry: false,
  });
  const current = view ? (jobs.find((item) => view.id === item.id) ?? view) : undefined;
  const refused = held.data?.pages.flatMap((page) => page.outputs) ?? [];
  const problems = jobs.filter((j) => j.state === JobState.FAILED && !refused.some((o) => o.jobId === j.id));
  const paused = (job: Job) => job.resultMeta.start_after === "paused";
  const now = jobs.filter((job) => active(job) && (job.state !== JobState.QUEUED || paused(job)));
  const next = jobs.filter((job) => job.state === JobState.QUEUED && !paused(job));
  const done = jobs.filter((job) => job.state === JobState.SUCCEEDED || job.state === JobState.CANCELED);
  const group = (title: string, rows: Job[]) =>
    rows.length > 0 && (
      <section>
        <h2>{w(title)}</h2>
        {rows.map((job) => (
          <JobRow key={job.id} job={job} open={() => setView(job)} />
        ))}
      </section>
    );
  return (
    <>
      <Header title={w("Activity")} />
      <div className="scroll" data-testid={selectors.surface.activity}>
        <div className="ht-activity">
          <SpaceWarning />
          <InlineError error={error} retry={() => void refetch()} />
          <InlineError error={held.error} retry={() => void held.refetch()} />
          {isLoading && <p role="status">{w("Loading…")}</p>}
          {!!(problems.length || refused.length) && (
            <section>
              <h2>{w("Needs you")}</h2>
              {refused.map((item) => (
                <HeldRow key={String(item.id)} item={item} />
              ))}
              {held.hasNextPage && (
                <button type="button" className="line" onClick={() => void held.fetchNextPage()}>
                  {w("Show more")}
                </button>
              )}
              {problems.map((job) => (
                <JobRow key={job.id} job={job} open={() => setView(job)} />
              ))}
            </section>
          )}
          {group("Now", now)}
          {group("Next", next)}
          <LibraryWork />
          {group("Done", done)}
          {!isLoading && !jobs.length && !refused.length && !error && (
            <section>
              <h2>{w("No jobs yet")}</h2>
              <p className="soft">{w("New pictures, downloads and edits will appear here.")}</p>
              <Link className="line" to="/make">
                <Image size={17} />
                {w("Make")}
              </Link>
            </section>
          )}
          {hasNextPage && (
            <button className="line" type="button" disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
              {w("Older jobs")}
            </button>
          )}
        </div>
      </div>
      {current && <JobSheet job={current} close={() => setView(undefined)} />}
    </>
  );
}

export function TaskActions({ job }: { job: Job }) {
  const w = useWords();
  const client = useQueryClient();
  const { notify } = useWorkspace();
  const [cancel, set] = useState(false);
  const control = useMutation({
    mutationFn: async (action: "resume" | "tonight" | "pause" | "cancel") => {
      if (action === "cancel") await jobsClient.cancelJob({ id: job.id });
      else await schedule(job.id, action);
    },
    onSuccess: () => {
      set(false);
      void client.invalidateQueries({ queryKey: ["jobs"] });
    },
    onError: (error) => notify(error.message),
  });
  if (!active(job) || job.state === JobState.CANCELING) return null;
  const time = job.resultMeta.start_after;
  const held = time === "paused" || Date.parse(time ?? "") > Date.now();
  const canPause = job.state === JobState.QUEUED || job.state === JobState.ADMITTING || download(job);
  return (
    <div className="ht-actions">
      {held ? (
        <button type="button" className="line" disabled={control.isPending} onClick={() => control.mutate("resume")}>
          <Play size={16} />
          {w("Carry on")}
        </button>
      ) : (
        canPause && (
          <IconButton label={w("Pause")} disabled={control.isPending} onClick={() => control.mutate("pause")}>
            <Pause size={17} />
          </IconButton>
        )
      )}
      {canPause && (!time || time === "paused") && (
        <IconButton
          label={w("Run tonight at 11")}
          disabled={control.isPending}
          onClick={() => control.mutate("tonight")}
        >
          <Moon size={17} />
        </IconButton>
      )}
      <IconButton label={w("Cancel job")} onClick={() => set(true)}>
        <X size={19} />
      </IconButton>
      {cancel && (
        <Sheet title={w("Cancel this job?")} onClose={() => set(false)}>
          <div className="tz-form">
            <p>{w("This stops the work. Your original picture stays as it was.")}</p>
            <InlineError error={control.error} />
            <button
              className="solid"
              type="button"
              disabled={control.isPending}
              onClick={() => control.mutate("cancel")}
            >
              {w("Cancel job")}
            </button>
          </div>
        </Sheet>
      )}
    </div>
  );
}

function JobRow({ job, open }: { job: Job; open: () => void }) {
  const w = useWords();
  const Icon = download(job)
    ? Download
    : job.state === JobState.SUCCEEDED
      ? Check
      : job.state === JobState.FAILED
        ? Eye
        : Clock3;
  const name = assetName(job);
  const wait =
    job.estimatedSeconds > 0 && job.state === JobState.RUNNING
      ? Math.ceil(job.estimatedSeconds * (1 - job.progress / 100))
      : 0;
  const time = job.finishedAt ? formatTimestamp(Number(job.finishedAt.seconds) * 1000) : "";
  return (
    <div className={"ht-task" + (job.state === JobState.RUNNING ? " ht-on" : "")}>
      <Icon size={20} />
      <button className="ht-open" type="button" onClick={open}>
        <b>
          {w(taskName(job))}
          {name ? " · " + name : ""}
        </b>
        <small>
          {[job.error || w(job.message || JobState[job.state] || ""), wait ? `≈ ${wait} s` : "", time]
            .filter(Boolean)
            .join(" · ")}
        </small>
        {active(job) && job.progress > 0 && <progress value={job.progress} max={100} />}
      </button>
      <TaskActions job={job} />
      {job.state === JobState.FAILED && (
        <button type="button" className="line" onClick={open}>
          {w("Look at it")}
        </button>
      )}
    </div>
  );
}

function JobSheet({ job, close }: { job: Job; close: () => void }) {
  const w = useWords();
  const { expert, notify } = useWorkspace();
  const navigate = useGo();
  const client = useQueryClient();
  const [note, set] = useState(job.rating?.note ?? "");
  const [rating, rate] = useState(job.rating?.score ?? 0);
  const update = useMutation({
    mutationFn: async () => {
      if (rating) await rateJob(job.id, rating, note);
      else await clearJobRating(job.id);
    },
    onSuccess: () => {
      refreshModels(client);
      void client.invalidateQueries({ queryKey: ["jobs"] });
      close();
    },
  });
  const id = assetName(job);
  const retry = useMutation({
    mutationFn: async () => {
      if (!id) return;
      const response =
        job.operation === "adapter_install"
          ? await adaptersClient.installAdapter({ id })
          : await import("../api/models").then(({ modelsClient }) => modelsClient.installModel({ id }));
      notify(w(response.alreadyInstalled ? "Already installed" : "Download started"));
    },
    onSuccess: () => {
      refreshModels(client);
      void client.invalidateQueries({ queryKey: ["jobs"] });
      close();
    },
  });
  const [visible, reveal] = useState(false);
  const [unavailable, missing] = useState(false);
  const ref = job.resultRef;
  const image = job.state === JobState.SUCCEEDED && /\.(png|jpe?g|webp|gif|avif)$/i.test(ref);
  const failed = job.state === JobState.FAILED;
  const held = job.resultMeta.failure_kind === "refused" || job.resultMeta.safety_review === "refused";
  return (
    <Sheet title={w(taskName(job))} onClose={close}>
      <div className="tz-form">
        <p>{job.error || job.message}</p>
        {failed && (
          <p className="soft">{w("Your original is safe. You can review this step or try another model.")}</p>
        )}
        {id && <p>{id}</p>}
        {expert && (
          <details>
            <summary>{w("Job details")}</summary>
            <pre className="ht-code">
              {JSON.stringify(
                {
                  id: job.id,
                  operation: job.operation,
                  model: job.resultMeta.model_id,
                  tier: job.resultMeta.tier,
                  backend: job.resultMeta.backend,
                  failure: job.resultMeta.failure_kind,
                },
                null,
                2,
              )}
            </pre>
          </details>
        )}
        {held && <Feedback jobId={job.id} />}
        {image &&
          !held &&
          (unavailable ? (
            <p>{w("Only the history remains. The picture is no longer on disk.")}</p>
          ) : visible ? (
            <>
              <img className="ht-output" alt={w("Result")} src={blobUrl(ref)} onError={() => missing(true)} />
              <button
                className="line"
                type="button"
                onClick={() => navigate("/studio/new?input=" + encodeURIComponent(ref))}
              >
                {w("Open in Studio")}
              </button>
            </>
          ) : (
            <button className="line" type="button" onClick={() => reveal(true)}>
              <Eye size={18} />
              {w("Show result")}
            </button>
          ))}
        {failed && (
          <div className="ht-actions">
            {download(job) && id && (
              <button className="line" type="button" onClick={() => retry.mutate()} disabled={retry.isPending}>
                {w("Try again")}
              </button>
            )}
            <Link className="line" to="/computer">
              {w("This computer")}
            </Link>
            <Link className="line" to="/toolkit?tab=models">
              {w("Models")}
            </Link>
          </div>
        )}
        {job.state === JobState.SUCCEEDED && !download(job) && !held && (
          <>
            <div className="ht-actions" role="group" aria-label={w("Rating")}>
              {[1, 2, 3, 4, 5].map((n) => (
                <button type="button" key={n} className="chip" onClick={() => rate(n)} aria-pressed={rating === n}>
                  {n}
                </button>
              ))}
              {job.rating && (
                <IconButton label={w("Clear rating")} onClick={() => rate(0)}>
                  <Trash2 size={16} />
                </IconButton>
              )}
            </div>
            <label>
              {w("Note")}
              <textarea maxLength={1000} value={note} onChange={(e) => set(e.target.value)} />
            </label>
            <button
              className="solid"
              type="button"
              onClick={() => update.mutate()}
              disabled={update.isPending || (!rating && !job.rating)}
            >
              {w(!rating && job.rating ? "Clear rating" : "Rate result")}
            </button>
          </>
        )}
        <InlineError error={retry.error || update.error} />
      </div>
    </Sheet>
  );
}

function HeldRow({ item }: { item: QuarantinedOutput }) {
  const w = useWords();
  const [open, set] = useState(false);
  return (
    <div className="ht-task">
      <Shield size={20} />
      <span>
        {w("Result held for review")}
        <small>{item.reasonCode}</small>
      </span>
      <button type="button" className="line" onClick={() => set(true)}>
        {w("Review")}
      </button>
      {open && (
        <Sheet title={w("Result held for review")} onClose={() => set(false)}>
          <p>{item.reasonCode}</p>
          <Feedback jobId={item.jobId} outputRef={item.originalRef} />
        </Sheet>
      )}
    </div>
  );
}

function Feedback({ jobId, outputRef }: { jobId: string; outputRef?: string }) {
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
      <InlineError error={feedback.error} />
    </div>
  );
}
