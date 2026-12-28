import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import {
  ArrowUpRight,
  CalendarClock,
  FilePenLine,
  History,
} from "lucide-react";
import { request } from "./shops";
import { Waiting } from "./feedback";
import {
  stages,
  submissionPath,
  type StoreScope,
  reasons,
  nextStep,
  needsFollowUp,
  taskTitle,
  type StoreReview,
  type StoreUpdate,
} from "./storeReview";
import type { Report } from "./usePackageReport";
import { StoreUpdateForm, type Edit } from "./StoreUpdateForm";
import "./store-review.css";

interface Props {
  scope: StoreScope;
  review: StoreReview;
  archive?: Report;
  onCheck: () => void;
  onPackage: () => void;
}

const milestones = [
  ["Prepare", "preparing"],
  ["Submit", "submitted"],
  ["Review", "in_review", "changes_requested"],
  ["Approval", "approved"],
  ["Release", "release_requested", "released", "withdrawn"],
];
function Milestones({ entry }: { entry?: StoreUpdate }) {
  const stage = entry?.stage ?? "preparing";
  return (
    <ol className="submission-steps" aria-label="Store process">
      {milestones.map(([name, ...steps]) => (
        <li
          key={name}
          aria-current={steps.includes(stage) ? "step" : undefined}
        >
          {name}
        </li>
      ))}
    </ol>
  );
}

function Letterbox({ alert }: { alert: boolean }) {
  return (
    <svg
      className="letterbox"
      viewBox="0 0 108 98"
      fill="none"
      stroke="#131a54"
      strokeWidth="3"
      strokeLinejoin="round"
      strokeLinecap="round"
      aria-hidden
    >
      <path fill="#131a54" opacity=".14" stroke="none" d="M19 87h72l11 6H32z" />
      <path d="M58 57h8v30h-8zM47 88h31" fill="#fff" />
      <path fill="#2436c9" d="M34 18h36c12 0 20 9 20 21v27H34z" />
      <path fill="#131a54" d="M13 66V39a21 21 0 1 1 42 0v27z" />
      <path d="M13 66h42l-7 9H6z" fill="#fff" />
      <g className="review-note">
        <path d="M7 37l35-8 6 28-35 8z" fill="#fff" />
        <path d="M8 39l22 12 12-20" />
      </g>
      <path d="M70 46V7h23v13H70" fill={alert ? "#ff705d" : "#ffc930"} />
      <circle cx="70" cy="46" r="5" fill="#fff" />
      <path
        stroke={alert ? "#ff705d" : "#ffc930"}
        d="m16 11 3 6M5 21l6 3M31 5v6"
      />
    </svg>
  );
}

function FollowUp({ value }: { value: string }) {
  const due = needsFollowUp(value);
  return (
    <span className={"follow-up" + (due ? " due" : "")}>
      <CalendarClock size={18} /> {due ? "Follow-up due" : "Check again"} ·{" "}
      <time dateTime={value}>
        {new Date(value + "T12:00:00").toLocaleDateString(undefined, {
          dateStyle: "medium",
        })}
      </time>
    </span>
  );
}

function ReviewHistory({
  scope,
  revision,
  resume,
}: {
  scope: StoreScope;
  revision: number;
  resume?: (entry: StoreUpdate) => void;
}) {
  const [expanded, expand] = useState(false);
  const history = useQuery({
    queryKey: [submissionPath, scope, revision],
    queryFn: () =>
      request<StoreUpdate[]>(
        submissionPath + "?" + new URLSearchParams(scope).toString(),
      ),
    enabled: expanded,
    retry: false,
  });
  return (
    <details
      className="submission-history"
      onToggle={(e) => expand(e.currentTarget.open)}
    >
      <summary>
        <History size={18} /> Store history · {revision}
      </summary>
      {expanded &&
        (history.isPending ? (
          <Waiting>Reading updates…</Waiting>
        ) : history.isError ? (
          <p role="alert">
            Couldn’t load earlier updates.{" "}
            <button className="b" onClick={() => void history.refetch()}>
              Retry history
            </button>
          </p>
        ) : (
          <ol>
            {history.data.map((entry) => (
              <li key={entry.revision}>
                <b>
                  {stages[entry.stage]} · {entry.version}
                </b>
                <time dateTime={entry.recorded_at}>
                  {new Date(entry.recorded_at).toLocaleString()}
                </time>
                {entry.reason && <span>{reasons[entry.reason]}</span>}
                {entry.reference && (
                  <span>Store reference · {entry.reference}</span>
                )}
                {entry.follow_up && <span>Follow-up · {entry.follow_up}</span>}
                <code>SHA-256 · {entry.digest}</code>
                {resume && entry.revision < revision && (
                  <button className="b" onClick={() => resume(entry)}>
                    Update this build
                  </button>
                )}
              </li>
            ))}
          </ol>
        ))}
    </details>
  );
}

export function StoreReviewPanel({
  scope,
  review,
  archive,
  onPackage,
  onCheck,
}: Props) {
  const client = useQueryClient();
  const [edit, setEdit] = useState<Edit>();
  const [saved, setSaved] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const { latest, checks, dashboard, url } = review;
  const revision = latest?.revision ?? 0;
  const needsPackage = scope.shop === "win" && !archive;
  const anotherBuild =
    scope.shop !== "win" ||
    (archive &&
      (latest?.digest !== archive.sha256 ||
        latest.version !== archive.version));
  const mismatch =
    scope.shop === "win" &&
    latest &&
    archive &&
    (latest.digest !== archive.sha256 || latest.version !== archive.version);
  function start(current?: StoreUpdate) {
    setSaved(false);
    setEdit({ revision, current, package: current ? undefined : archive });
  }
  function done(success: boolean) {
    setSaved(success);
    setEdit(undefined);
    heading.current?.focus({ preventScroll: true });
    heading.current?.scrollIntoView?.({ block: "center" });
  }
  function refresh() {
    void client.invalidateQueries({
      queryKey: ["shops", scope.app, scope.profile],
      exact: true,
    });
  }
  return (
    <section className="submission" aria-labelledby="store-task">
      <div className="submission-top" id="store-title" tabIndex={-1}>
        <Letterbox
          key={revision}
          alert={latest?.stage === "changes_requested"}
        />
        <div>
          <h2 ref={heading} id="store-task" tabIndex={-1}>
            {taskTitle(review)}
          </h2>
          <p>{nextStep(review)}</p>
        </div>
        <a
          className="dashboard-link"
          href={url}
          target="_blank"
          rel="noopener noreferrer"
        >
          {dashboard}
          <ArrowUpRight size={18} />
        </a>
      </div>
      {!review.unavailable && <Milestones entry={latest} />}
      {latest && (
        <div className="submission-source">
          <strong>
            {stages[latest.stage]} · {latest.version}
          </strong>
          {latest.reference && <span>Reference · {latest.reference}</span>}
          <span>
            Manual report ·{" "}
            <time dateTime={latest.recorded_at}>
              {new Date(latest.recorded_at).toLocaleString(undefined, {
                dateStyle: "medium",
                timeStyle: "short",
              })}
            </time>
          </span>
          {latest.follow_up && <FollowUp value={latest.follow_up} />}
        </div>
      )}
      {latest?.stage === "released" && (
        <>
          {checks && (
            <p className="submission-counts">
              <b>Public store checks</b>
              <span>
                {checks.reports} {checks.reports === 1 ? "report" : "reports"}
              </span>
              <span>{checks.installs} installed</span>
              <span>{checks.updates} updated</span>
              <span>{checks.pending} pending</span>
              <span>{checks.failures} with issues</span>
            </p>
          )}
          <p>Manual reports can’t verify public availability.</p>
          {mismatch && (
            <p role="status">
              A different package is on file. These results apply only to the
              reported release. Confirm the version and file in Partner Center
              before tracking another build.
            </p>
          )}
        </>
      )}
      {review.unavailable ? (
        <button className="b" onClick={refresh}>
          Reload status
        </button>
      ) : edit ? (
        <StoreUpdateForm
          edit={edit}
          stale={edit.revision !== revision}
          scope={scope}
          done={done}
        />
      ) : (
        <>
          <div className="row">
            {latest?.stage === "released" && (
              <button className="b pri" onClick={onCheck}>
                Review device checks ↓
              </button>
            )}
            {latest && (
              <button
                className={latest.stage === "released" ? "b" : "b pri"}
                onClick={() => start(latest)}
              >
                <FilePenLine size={18} />
                Update status
              </button>
            )}
            {needsPackage ? (
              <button className="b" onClick={onPackage}>
                Import Windows package ↓
              </button>
            ) : (
              (!latest || anotherBuild) && (
                <button
                  className={latest ? "b" : "b pri"}
                  onClick={() => start()}
                >
                  {latest ? "Track another build" : "Record store status"}
                </button>
              )
            )}
          </div>
          {saved ? (
            <p role="status" className="mut">
              Update saved. No changes sent to the store.
            </p>
          ) : (
            !latest && (
              <p className="mut">
                Record dashboard updates here. Nashira won’t contact the store.
              </p>
            )
          )}
        </>
      )}
      {latest && (
        <ReviewHistory
          scope={scope}
          revision={revision}
          resume={edit ? undefined : start}
        />
      )}
    </section>
  );
}
