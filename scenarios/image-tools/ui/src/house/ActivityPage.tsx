import { useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import {
  Check,
  ChevronRight,
  CircleAlert,
  CircleSlash,
  Clock3,
  Download,
  Image,
  Moon,
  Pause,
  RefreshCw,
  Shield,
} from "lucide-react";
import { Link, useSearchParams } from "react-router-dom";
import { selectors } from "../consts/selectors";
import { Header, IconButton, Sheet } from "../app/controls";
import { useWords } from "../app/words";
import { useWorkspace } from "../app/workspace";
import { formatTimestamp } from "../i18n/format";
import { type Job, JobState } from "../api/jobs";
import { listQuarantinedOutputs, type QuarantinedOutput } from "../api/quarantine";
import { LibraryWork } from "./LibraryWork";
import { active, assetName, download, heldUntil, outcomeUnavailable, taskName, useJobs } from "./jobs";
import { SpaceWarning } from "./ComputerPage";
import { InlineError } from "./fields";
import { JobProgress, TaskActions } from "./ActivityPageControls";
import { ActivityDetail, Feedback } from "./ActivityPageDetail";

export { TaskActions };

const needsReview = (job: Job) => job.state === JobState.FAILED || outcomeUnavailable(job);

export function ActivityPage() {
  const w = useWords();
  const { jobs, error, isLoading, isFetching, refetch, hasNextPage, fetchNextPage, isFetchingNextPage } = useJobs();
  const [search, change] = useSearchParams();
  const view = search.get("job");
  const setView = (id?: string) => {
    const next = new URLSearchParams(search);
    if (id) next.set("job", id);
    else next.delete("job");
    change(next, { replace: true });
  };
  const held = useInfiniteQuery({
    queryKey: ["held"],
    initialPageParam: 0,
    queryFn: ({ pageParam }) => listQuarantinedOutputs(25, pageParam),
    getNextPageParam: (last, _pages, n) =>
      n + last.outputs.length < last.total && last.outputs.length ? n + last.outputs.length : undefined,
    retry: false,
    refetchInterval: 30_000,
  });
  const refused = held.data?.pages.flatMap((page) => page.outputs) ?? [];
  const blocked = new Set(refused.map((r) => r.jobId));
  const byId = refused.length ? new Map(jobs.map((j) => [j.id, j])) : undefined;
  const review = (item: QuarantinedOutput) => <HeldRow key={String(item.id)} item={item} job={byId?.get(item.jobId)} />;
  const moreReviews = held.hasNextPage && (
    <button type="button" className="line" disabled={held.isFetchingNextPage} onClick={() => void held.fetchNextPage()}>
      {w(held.isFetchingNextPage ? "Loading…" : "Show more")}
    </button>
  );
  const problems = jobs.filter((j) => needsReview(j) && !blocked.has(j.id));
  const now = jobs.filter((job) => active(job) && (job.state !== JobState.QUEUED || heldUntil(job) === "paused"));
  const next = jobs.filter((job) => job.state === JobState.QUEUED && heldUntil(job) !== "paused");
  const done = jobs.filter((job) => job.state === JobState.SUCCEEDED || job.state === JobState.CANCELED);
  const row = (job: Job) => <JobRow key={job.id} job={job} open={() => setView(job.id)} />;
  const group = (title: string, rows: Job[]) =>
    rows.length > 0 && (
      <section>
        <h2>{w(title)}</h2>
        {rows.map(row)}
      </section>
    );
  return (
    <>
      <Header title={w("Activity")}>
        <IconButton
          label={w("Refresh activity")}
          disabled={isFetching || held.isFetching}
          onClick={() => {
            void refetch();
            void held.refetch();
          }}
        >
          <RefreshCw size={18} />
        </IconButton>
      </Header>
      <div className="scroll" data-testid={selectors.surface.activity}>
        <div className="ht-activity">
          <SpaceWarning />
          {error && jobs.length > 0 && <p role="status">{w("Showing the last update. Work may still be running.")}</p>}
          <InlineError error={error} retry={() => void refetch()} />
          <InlineError error={held.error} retry={() => void held.refetch()} />
          {isLoading && <p role="status">{w("Loading…")}</p>}
          {!!(problems.length || refused.length) && (
            <section>
              <h2>{w("Needs you")}</h2>
              {refused.slice(0, 3).map(review)}
              {refused.length > 3 ? (
                <details className="work-older">
                  <summary>
                    {w("Result held for review")} · {refused.length - 3}
                  </summary>
                  {refused.slice(3).map(review)}
                  {moreReviews}
                </details>
              ) : (
                moreReviews
              )}
              {problems.slice(0, 3).map(row)}
              {problems.length > 3 && (
                <details className="work-older">
                  <summary>
                    {w("Earlier failures")} · {problems.length - 3}
                  </summary>
                  {problems.slice(3).map(row)}
                </details>
              )}
            </section>
          )}
          {group("Now", now)}
          {group("Next", next)}
          <LibraryWork />
          {group("Done", done)}
          {!isLoading && !held.isLoading && !jobs.length && !refused.length && !error && !held.error && (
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
              {w(isFetchingNextPage ? "Loading…" : "Older jobs")}
            </button>
          )}
        </div>
      </div>
      {view && (
        <ActivityDetail
          key={view}
          id={view}
          withheld={refused.filter((r) => r.jobId === view)}
          close={() => setView()}
        />
      )}
    </>
  );
}

function JobRow({ job, open }: { job: Job; open: () => void }) {
  const w = useWords();
  const hold = heldUntil(job);
  const Icon = hold
    ? hold === "paused"
      ? Pause
      : Moon
    : job.state === JobState.SUCCEEDED
      ? Check
      : needsReview(job)
        ? CircleAlert
        : job.state === JobState.CANCELED
          ? CircleSlash
          : download(job)
            ? Download
            : Clock3;
  const name = assetName(job);
  return (
    <div className={"ht-task work-row" + (job.state === JobState.RUNNING || needsReview(job) ? " ht-on" : "")}>
      <Icon size={20} aria-hidden="true" />
      <button aria-haspopup="dialog" className="ht-open" type="button" onClick={open}>
        <b>
          {w(taskName(job))}
          {name ? " · " + name : ""}
        </b>
        <JobProgress job={job} compact />
      </button>
      {active(job) && <TaskActions job={job} />}
      {needsReview(job) && (
        <button type="button" className="line" onClick={open}>
          {w("Details")} <ChevronRight size={16} aria-hidden="true" />
        </button>
      )}
      {job.state === JobState.SUCCEEDED && job.rating && <small dir="ltr">{job.rating.score} / 5</small>}
    </div>
  );
}

function HeldRow({ item, job }: { item: QuarantinedOutput; job?: Job }) {
  const w = useWords();
  const { expert } = useWorkspace();
  const label = [job && w(taskName(job)), item.createdAt && formatTimestamp(Number(item.createdAt.seconds) * 1000)]
    .filter(Boolean)
    .join(" · ");
  const [open, set] = useState(false);
  return (
    <div className="ht-task">
      <Shield size={20} />
      <span>
        {w("Result held for review")}
        {label && <small>{label}</small>}
      </span>
      <button type="button" className="line" onClick={() => set(true)}>
        {w("Review")}
      </button>
      {open && (
        <Sheet title={w("Result held for review")} onClose={() => set(false)}>
          {label && <p>{label}</p>}
          <p>{w("The required safety check refused this result. It cannot be released.")}</p>
          {expert && <code dir="ltr">{item.reasonCode}</code>}
          <Feedback jobId={item.jobId} outputRef={item.originalRef} />
        </Sheet>
      )}
    </div>
  );
}
