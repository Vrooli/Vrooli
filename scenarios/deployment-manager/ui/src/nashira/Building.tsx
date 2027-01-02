import { Link } from "react-router-dom";
import { DeviceTests } from "./DeviceTests";
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import {
  Check,
  ChevronRight,
  FlaskConical,
  Monitor,
  Pause,
  Play,
  Smartphone,
} from "lucide-react";
import { buildApiUrl } from "@vrooli/api-base";
import { scenarioApiBase } from "../api/transport";
import { Press } from "./Press";
import { request } from "./shops";
import { getBuild, type Build, type BuildTrack } from "./builds";
import "./building.css";

const title = (s: string) =>
  s.replace(/-/g, " ").replace(/\b\w/g, (x) => x.toUpperCase());
const labels: Record<string, string> = {
  "resolve-deployment": "Plan",
  preflight: "Check",
  generate: "Wrap",
  validation: "Verify",
  dependencies: "Deps",
};
const messages: Record<string, string> = {
  plan: "Resolving dependencies",
  "resolve-deployment": "Resolving dependencies",
  bundle: "Packing services",
  preflight: "Inspecting bundle",
  generate: "Creating desktop shell",
  build: "Building installer",
};
const inProgress = (state: string) => ["queued", "running"].includes(state);

function longSuite(row: BuildTrack) {
  return (
    row.id === "test-genie" &&
    Math.max(row.phase_total ?? 0, row.steps.length) > 5
  );
}

// Keep a full suite on one track. Each phase retains its own result.
function SuiteProgress({ row }: { row: BuildTrack }) {
  const failed = row.steps.filter((step) => step.state === "failed").length;
  const finished = row.steps.filter((step) => !inProgress(step.state)).length;
  const total = Math.max(row.phase_total ?? 0, row.steps.length);
  const count = row.phase_total
    ? String(finished) + " of " + String(total)
    : String(finished);
  return (
    <span className="suite-progress">
      <span className="suite-cells" aria-hidden="true">
        {Array.from({ length: Math.min(total, 128) }, (_, i) => {
          const step = row.steps[i];
          return (
            <i
              key={i}
              data-stage={step?.state}
              title={step ? title(step.id) + " · " + step.state : "Waiting"}
            />
          );
        })}
      </span>
      <span>
        {count} finished{failed > 0 && <strong> · {failed} failed</strong>}
      </span>
    </span>
  );
}

function SuiteDetails({ row }: { row: BuildTrack }) {
  return (
    <details className="suite-details">
      <summary>View test phases</summary>
      <ul>
        {row.steps.map((step) => (
          <li key={step.id} data-stage={step.state}>
            <span>{title(step.id)}</span>
            <b>{title(step.state)}</b>
          </li>
        ))}
      </ul>
    </details>
  );
}

function Progress({
  row,
  selected,
  select,
}: {
  row: BuildTrack;
  selected: boolean;
  select: () => void;
}) {
  const Icon =
    row.id === "test-genie"
      ? FlaskConical
      : ["android", "ios"].includes(row.id)
        ? Smartphone
        : Monitor;
  const running = row.steps.find((s) => s.state === "running");
  const issue = row.state !== "completed" && !inProgress(row.state);
  const text =
    row.id === "ios" && row.job_id
      ? "Project ready"
      : issue
        ? {
            failed: "Needs attention",
            unknown: "Result unconfirmed",
            cancelled: "Cancelled",
          }[row.state] || row.state
        : row.artifacts?.length && row.state === "completed"
          ? "Package ready"
          : row.message ||
            messages[running?.id || ""] ||
            title(running?.id || row.state);
  const steps = row.steps.length
    ? row.steps
    : [{ id: "start", state: row.state }];
  return (
    <button className="track" aria-pressed={selected} onClick={select}>
      <span className="trackname">
        <Icon size={22} />
        <span>
          <b>{row.name}</b>
          <small
            className={
              issue ? "issue" : row.state === "completed" ? "clean" : ""
            }
          >
            {text}
          </small>
        </span>
      </span>
      {longSuite(row) ? (
        <SuiteProgress row={row} />
      ) : (
        <span className="rail">
          {steps.map(({ id, state }, j) => {
            const problem =
              state === "failed" ||
              state === "unknown" ||
              state === "unavailable" ||
              state === "cancelled";
            return (
              <span
                key={id}
                aria-current={state === "running" ? "step" : undefined}
                aria-label={title(id) + " · " + state}
                title={title(id) + " · " + state}
                className={
                  problem
                    ? "fail"
                    : state === "completed"
                      ? "passed"
                      : state === "running"
                        ? "now"
                        : ""
                }
              >
                <i>
                  {problem ? (
                    "!"
                  ) : state === "completed" ? (
                    <Check size={14} strokeWidth={3} />
                  ) : state === "skipped" ? (
                    "–"
                  ) : (
                    j + 1
                  )}
                </i>
                {labels[id] || title(id)}
              </span>
            );
          })}
        </span>
      )}
      <ChevronRight size={18} />
    </button>
  );
}
function Files({ run }: { run: Build }) {
  return (
    <section className="build-files">
      <h2>Build files</h2>
      {run.tracks.flatMap(
        (t) =>
          t.artifacts?.map((file) => (
            <div className="drow" key={file.path}>
              <div>
                <b>
                  {t.name} · {t.owner}
                </b>
                <p>{file.path}</p>
                {file.bytes > 0 && (
                  <small>{(file.bytes / 1048576).toFixed(1)} MB </small>
                )}
                {file.sha256 && <small>SHA-256 · {file.sha256}</small>}
                {run.finished_at ? (
                  <DeviceTests run={run} track={t} hash={file.sha256} />
                ) : (
                  <p>
                    You can download this file now. Record device results when
                    the build finishes.
                  </p>
                )}
              </div>
              <a
                className="b"
                href={buildApiUrl(
                  "/api/v1/builds/" + run.id + "/files/" + t.id,
                  { baseUrl: scenarioApiBase },
                )}
                download
              >
                {t.id === "android" ? "Download APK" : "Download"}
              </a>
            </div>
          )) || [],
      )}
    </section>
  );
}

export function BuildActivity({ open }: { open: (id: string) => void }) {
  const { data } = useQuery({
    queryKey: ["builds"],
    queryFn: async () => {
      const runs = await request<Build[]>("builds");
      if (!Array.isArray(runs))
        throw new Error("Build history is unavailable.");
      return runs;
    },
    retry: false,
    refetchInterval: (q) =>
      q.state.data?.some((b) => !b.finished_at) ? 4000 : false,
  });
  if (!data?.length) return null;
  return (
    <div>
      {data
        .filter((b, i) => !b.finished_at || i === 0)
        .map((b) => (
          <button className="live" key={b.id} onClick={() => open(b.id)}>
            {b.finished_at ? "Last build" : "Building"} · {title(b.scenario)} ·
            v{b.version} →
          </button>
        ))}
    </div>
  );
}

export function Building({
  id,
  home,
  back,
  review,
}: {
  id: string;
  home: () => void;
  back: (app: string) => void;
  review: (id: string) => void;
}) {
  const [focus, choose] = useState(0),
    [paused, pause] = useState(false),
    [inspect, show] = useState(false);
  const status = useQuery({
    queryKey: ["build", id],
    queryFn: () => getBuild(id),
    retry: 1,
    refetchInterval: (q) => (q.state.data?.finished_at ? false : 1800),
  });
  const cancel = useMutation({
    mutationFn: () =>
      request("builds/" + encodeURIComponent(id) + "/cancel", {}),
    onSuccess: () => status.refetch(),
  });
  const run = status.data;
  const fault = status.error || cancel.error;
  const warning = fault && (
    <p role="alert">
      {fault.message}{" "}
      <button
        className="b"
        onClick={() => {
          cancel.reset();
          void status.refetch();
        }}
      >
        Check again
      </button>
    </p>
  );
  if (!run)
    return (
      <section className="pg dm factory">
        <button className="back" onClick={home}>
          ← The street
        </button>
        {warning || <p role="status">Checking build progress…</p>}
      </section>
    );
  const row = run.tracks[focus] || run.tracks[0];
  if (!row) return <p role="alert">No build tracks available.</p>;
  const at = row.steps.findIndex(
    (s) => s.state !== "completed" && s.state !== "skipped",
  );
  const finished = !!run.finished_at;
  const complete = run.tracks.filter((t) => !inProgress(t.state)).length;
  const elapsed = Math.max(
    0,
    Math.floor(
      ((run.finished_at ? Date.parse(run.finished_at) : status.dataUpdatedAt) -
        Date.parse(run.started_at)) /
        1000,
    ),
  );
  const name = title(run.scenario);
  const failed = run.tracks.some(
    (t) =>
      !inProgress(t.state) &&
      (t.state !== "completed" || (t.id === "ios" && !t.artifacts?.length)),
  );
  return (
    <section className={"pg dm factory " + (paused || finished ? "still" : "")}>
      <div className="runhead">
        <button className="back" onClick={home}>
          ← The street
        </button>
        {!finished && (
          <button
            className="b"
            onClick={() => pause(!paused)}
            title="Animation only. The build continues."
          >
            {paused ? <Play size={17} /> : <Pause size={17} />}
            {paused ? "Resume" : "Pause"} animation
          </button>
        )}
      </div>
      <div className="banner">
        <div>
          <b className="kicker2">
            {name} · v{run.version}
          </b>
          <h1>
            {finished
              ? failed
                ? "Build needs attention"
                : "Build complete"
              : "Building " + name}
          </h1>
          <p>
            {complete} of {run.tracks.length} finished ·{" "}
            {elapsed >= 60 ? String(Math.floor(elapsed / 60)) + "m " : ""}
            {elapsed % 60}s elapsed
          </p>
        </div>
        <div className="artbox">
          <Press
            step={
              row.state === "completed"
                ? 4
                : at <= 0
                  ? 0
                  : at === 1
                    ? 1
                    : at === row.steps.length - 1
                      ? 3
                      : 2
            }
          />
        </div>
      </div>
      {warning}
      <div className="tracks">
        {run.tracks.map((t, i) => (
          <Progress
            key={t.id}
            row={t}
            selected={row === t}
            select={() => choose(i)}
          />
        ))}
      </div>
      <div className="logline" aria-live="polite">
        <b>
          {row.id === "test-genie"
            ? "Test Genie · Comprehensive suite"
            : row.name + " · " + row.owner}
        </b>
        <span>
          {row.message || title(row.state)}
          {row.artifacts?.length
            ? " · " + (row.artifacts[0]?.path.split("/").pop() ?? "")
            : row.job_id
              ? " · " + row.job_id
              : ""}
        </span>
      </div>
      {row.id === "ios" && row.job_id && (
        <Link
          className="b"
          to={
            "?page=stores&app=" +
            encodeURIComponent(run.scenario) +
            "&shop=ios&step=Export+IPA"
          }
        >
          Review iOS export
        </Link>
      )}
      {longSuite(row) && <SuiteDetails row={row} />}
      <div className="dbtn">
        {run.tracks.some((t) => t.artifacts?.length) && (
          <button
            className="b"
            aria-expanded={inspect}
            onClick={() => show(!inspect)}
          >
            {inspect ? "Hide files" : "Inspect files"}
          </button>
        )}
        {finished ? (
          <>
            {failed && (
              <button className="b" onClick={() => back(run.scenario)}>
                Edit plan
              </button>
            )}
            <button className="b pri" onClick={() => review(run.id)}>
              Review release <ChevronRight size={18} />
            </button>
          </>
        ) : (
          <>
            <button
              className="b"
              disabled={cancel.isPending || cancel.isSuccess}
              onClick={() => cancel.mutate()}
            >
              {cancel.isPending || cancel.isSuccess
                ? "Cancelling…"
                : "Cancel build"}
            </button>
            <button className="b pri" onClick={home}>
              Back to Street
            </button>
          </>
        )}
      </div>
      {inspect && <Files run={run} />}
    </section>
  );
}
