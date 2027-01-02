import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { buildApiUrl } from "@vrooli/api-base";
import { Check, Download, RefreshCw } from "lucide-react";
import { scenarioApiBase } from "../api/transport";
import { request, type Receipt, type Shop } from "./shops";
import { DesktopDestination } from "./DesktopDestination";
import "./desktop-installer.css";

interface Installer {
  id?: string;
  state: keyof typeof titles;
  target?: string;
  stages?: { id: string; state: string }[];
  started_at?: string;
  ended_at?: string;
  unavailable?: string[];
  starting?: string[];
  deferred?: string[];
  issue?: string;
  remedy?: string;
  file?: string;
  bytes?: number;
  sha256?: string;
}

function serviceLabel(id: string) {
  if (id === "resource:cloudflared") return "Phone Access";
  return (id.split("--")[0] || id)
    .replace(/^resource:/, "")
    .replace(/-/g, " ")
    .replace(/\b\w/g, (c) => c.toUpperCase());
}
function serviceNames(ids: string[]) {
  return Array.from(new Set(ids.map(serviceLabel))).join(", ");
}
const steps: Record<string, string> = {
  "resolve-deployment": "Plan",
  bundle: "Bundle",
  preflight: "Check",
  generate: "Wrap",
  build: "Build",
};
const activeSteps: Record<string, string> = {
  "resolve-deployment": "Planning dependencies",
  bundle: "Packing the app and services",
  preflight: "Checking the bundle",
  generate: "Creating the desktop app",
  build: "Building the installer",
};
const titles = {
  none: "Try it on your computer",
  starting: "Contacting the builder",
  queued: "Waiting for the builder",
  running: "Making your installer",
  completed: "Your installer is ready",
  cancelled: "Build cancelled",
  failed: "Build stopped",
  expired: "Installer no longer available",
  changed: "Installer changed",
  restricted: "Download needs access",
  unconfirmed: "Build not confirmed",
};
const working = (job?: Installer) =>
  !!job && ["starting", "queued", "running"].includes(job.state);

function Clock({ start, end }: { start: string; end?: string }) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (end) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [end]);
  const elapsed = Math.max(
    0,
    Math.floor(((end ? Date.parse(end) : now) - Date.parse(start)) / 1000),
  );
  if (!Number.isFinite(elapsed)) return null;
  return (
    <span role="timer">
      {Math.floor(elapsed / 60)}m {elapsed % 60}s
    </span>
  );
}

// The parcel drops into place only while the builder has work in progress.
function Parcel({ active }: { active: boolean }) {
  return (
    <svg
      className={"installer-art" + (active ? " working" : "")}
      viewBox="0 0 170 136"
      aria-hidden="true"
    >
      <ellipse cx="88" cy="124" rx="75" ry="6" fill="var(--line)" />
      <path fill="#555ba1" d="M65 84h28v27l14 6H51l14-6z" />
      <rect x="8" y="21" width="140" height="88" rx="10" fill="#131a54" />
      <rect x="15" y="28" width="126" height="72" rx="5" fill="#cbe4ff" />
      <path
        fill="#fff"
        d="M23 53a6 6 0 0 1 7-7 9 9 0 0 1 18 0 7 7 0 0 1 7 7zM109 48a8 8 0 0 1 16-3 6 6 0 0 1 7 5h-23z"
      />
      <path fill="#fff4d7" d="M42 59h65v41H42z" />
      <path fill="#2436c9" d="M51 74h24v26H51zM81 74h19v16H81z" />
      <path
        fill="#f2543d"
        d="m46 42-9 16v4a8 8 0 0 0 15 0 8 8 0 0 0 15 0 8 8 0 0 0 15 0 8 8 0 0 0 15 0 8 8 0 0 0 15 0v-4l-9-16z"
      />
      <path
        fill="#fff"
        d="m57 42-5 16v4a8 8 0 0 0 15 0v-4l2-16zm23 0 2 16v4a8 8 0 0 0 15 0v-4l-5-16z"
      />
      <g className="parcel">
        <path fill="#ffc930" d="m97 83 32-13 32 13-32 14z" />
        <path fill="#f09b18" d="m97 83 32 14v32l-32-14z" />
        <path fill="#c05e1b" d="m161 83-32 14v32l32-14z" />
        <path fill="#fff1bf" d="m109 78 9-4 32 14v12l-9 4V92z" />
        <path fill="#131a54" d="m104 100 12 5v3l-12-5zm0 6 8 3v3l-8-3z" />
      </g>
    </svg>
  );
}

export function DesktopInstaller({
  app,
  profile,
  shop,
  candidate,
  platform = candidate?.platform ?? "linux",
  canBuild,
  icon,
}: {
  app: string;
  profile: string;
  shop: string;
  candidate?: Shop["desktop_candidate"];
  platform?: string;
  canBuild: boolean;
  icon: () => void;
}) {
  const cache = useQueryClient();
  const windows = platform === "windows";
  const queryKey = ["private-installer", app, profile, platform];
  const path = "shops/" + encodeURIComponent(shop);
  const route =
    path +
    "/installer?" +
    new URLSearchParams({ app, profile, platform }).toString();
  const start = useMutation<Receipt, Error, Installer["id"]>({
    mutationFn: () =>
      request<Receipt>(path + "/pack", {
        key: crypto.randomUUID(),
        app,
        profile,
        platform,
      }),
    retry: false,
    onSettled: () => cache.invalidateQueries({ queryKey }),
  });
  // Compare history with the job shown at the click. A lost reply can still create a job.
  const previousId = start.variables;
  const missingNewBuild = (latest?: Installer) =>
    (start.isError || start.isSuccess) &&
    (latest?.state === "none" || (!!latest?.id && latest.id === previousId));
  const waitingForJob = (latest?: Installer) =>
    start.data?.state === "working" && missingNewBuild(latest);
  const status = useQuery({
    queryKey,
    queryFn: async () => {
      const job = await request<Installer>(route);
      if (
        !Object.prototype.hasOwnProperty.call(titles, job?.state) ||
        (job.target &&
          !(windows ? /^(?:win|windows)-amd64$/ : /^linux-amd64$/).test(
            job.target,
          )) ||
        (job.state === "completed" &&
          (!job.id ||
            !job.target ||
            !job.file?.endsWith(windows ? ".exe" : ".AppImage") ||
            !job.bytes ||
            !Number.isSafeInteger(job.bytes) ||
            job.bytes < 0 ||
            !/^[a-f0-9]{64}$/.test(job.sha256 ?? "")))
      ) {
        throw new Error(
          "The builder returned an incomplete result. Check again.",
        );
      }
      return job;
    },
    refetchInterval: (q) =>
      (working(q.state.data) || waitingForJob(q.state.data)) &&
      q.state.status !== "error"
        ? 3000
        : false,
    retry: false,
  });
  const latest = status.isError || start.isPending ? undefined : status.data;
  const unchanged = missingNewBuild(latest);
  const job = unchanged ? undefined : latest;
  const queued = waitingForJob(latest);
  const active = working(job) || queued;
  const stage = job?.stages?.find(
    (s) => s.state === "failed" || s.state === "running",
  );
  let title = "Checking the last build";
  if (start.isPending) title = titles.starting;
  else if (status.isError) title = "Couldn’t check the build";
  else if (job) title = titles[job.state];
  else if (queued) title = titles.queued;
  else if (unchanged)
    title =
      start.data?.state === "refused"
        ? "Couldn’t start the build"
        : titles.unconfirmed;
  const download =
    latest?.state === "completed" && latest.sha256 && latest.id
      ? buildApiUrl(
          "/api/v1/" +
            route +
            "&" +
            new URLSearchParams({
              download: latest.id,
              sha256: latest.sha256,
            }).toString(),
          { baseUrl: scenarioApiBase },
        )
      : "";
  const downloadLink = download && (
    <a
      className={unchanged ? undefined : "b pri"}
      download={latest?.file}
      href={download}
      target="_blank"
      rel="noopener noreferrer"
    >
      {unchanged ? (
        "Download previous installer"
      ) : (
        <>
          <Download size={18} /> Download
        </>
      )}
    </a>
  );
  return (
    <section
      className="installer"
      id="private-installer"
      aria-labelledby="installer-title"
      tabIndex={-1}
    >
      <div className="installer-head">
        <Parcel active={active || start.isPending} />
        <div className="installer-copy">
          <p className="installer-caption">
            Private · {windows ? "Windows" : "Linux"}
            {job?.target && " x64"}
            {job?.started_at && (active || job.ended_at) && (
              <>
                {" "}
                · <Clock start={job.started_at} end={job.ended_at} />
              </>
            )}
          </p>
          <h2 id="installer-title" aria-live="polite">
            {stage?.state === "running"
              ? (activeSteps[stage.id] ?? title)
              : title}
            {stage?.state === "failed" &&
              " during " + (steps[stage.id] ?? stage.id).toLowerCase()}
          </h2>
          {job?.state === "none" && (
            <p>
              Build an unsigned{" "}
              {windows ? "Windows installer" : "Linux AppImage"} for private
              testing. This build stays private.
            </p>
          )}
          {queued && (
            <p role="status">Request accepted. Checking for the new build…</p>
          )}
          {working(job) && (
            <p>You can leave this page. Come back here to pick up the file.</p>
          )}
          {job?.state === "cancelled" && <p>No installer was created.</p>}
          {job?.state === "completed" && (
            <p>
              {job.file} · {((job.bytes ?? 0) / 1048576).toFixed(1)} MiB ·
              Unsigned · For private testing only
            </p>
          )}
          {job?.remedy && <p role="alert">{job.remedy}</p>}
          {job?.unavailable?.length ? (
            <p role="status">
              Optional services unavailable at startup. Check{" "}
              {serviceNames(job.unavailable)} before sharing the app.
            </p>
          ) : null}
          {job?.starting?.length ? (
            <p>
              Still starting when the check ended — {serviceNames(job.starting)}
              . Test these features in the app.
            </p>
          ) : null}
          {job?.deferred?.length ? (
            <p>Skipped at startup — {serviceNames(job.deferred)}.</p>
          ) : null}
          {status.isError && <p role="alert">{status.error.message}</p>}
          {unchanged && !queued && (
            <>
              <p role="alert">
                {start.error?.message ||
                  start.data?.message ||
                  "No new build appeared."}
              </p>
              {start.isError && (
                <p>Check again before starting another build.</p>
              )}
            </>
          )}
          {job?.stages?.length && job.state !== "completed" ? (
            <ol className="installer-steps" aria-label="Build steps">
              {job.stages.map((s) => (
                <li
                  key={s.id}
                  data-state={s.state}
                  aria-current={s.state === "running" ? "step" : undefined}
                >
                  {s.state === "completed" && (
                    <Check size={15} aria-hidden="true" />
                  )}
                  {steps[s.id] ?? s.id}
                  <span className="sr">
                    {" "}
                    ·{" "}
                    {!active && s.state === "queued" ? "not started" : s.state}
                  </span>
                </li>
              ))}
            </ol>
          ) : null}
        </div>
        <div className="installer-actions">
          {!unchanged && downloadLink}
          {job?.issue === "icon" && (
            <button className="b" onClick={icon}>
              Edit icon
            </button>
          )}
          {canBuild && latest && !active && latest.state !== "restricted" && (
            <button
              className={download || unchanged ? "b txt" : "b pri"}
              disabled={status.isFetching}
              onClick={() => start.mutate(latest.id)}
            >
              {download
                ? "Build again"
                : latest.state === "none"
                  ? "Build installer"
                  : "Start a new build"}
            </button>
          )}
          {(status.isError ||
            active ||
            unchanged ||
            job?.state === "restricted" ||
            job?.state === "unconfirmed") && (
            <button
              className={unchanged ? "b pri" : "b"}
              onClick={() => void status.refetch()}
              disabled={status.isFetching || start.isPending}
            >
              <RefreshCw size={16} />
              {status.isFetching ? "Checking…" : "Check again"}
            </button>
          )}
        </div>
      </div>
      <div className="installer-links">
        <a
          href={
            "?" +
            new URLSearchParams({ page: "checks", app, profile }).toString()
          }
        >
          Release readiness
        </a>
        {unchanged && downloadLink}
        {latest?.id && (
          <details>
            <summary>
              {unchanged ? "Previous build details" : "Build details"}
            </summary>
            <p>
              Build <code>{latest.id}</code>
            </p>
            {latest.unavailable?.length ? (
              <p>
                Unavailable <code>{latest.unavailable.join(", ")}</code>
              </p>
            ) : null}
            {latest.starting?.length ? (
              <p>
                Still starting <code>{latest.starting.join(", ")}</code>
              </p>
            ) : null}
            {latest.deferred?.length ? (
              <p>
                Skipped <code>{latest.deferred.join(", ")}</code>
              </p>
            ) : null}
            {latest.started_at && (
              <p>Started {new Date(latest.started_at).toLocaleString()}</p>
            )}
            {latest.sha256 && (
              <p>
                SHA-256 <code>{latest.sha256}</code>
              </p>
            )}
            <p>
              Stage log{" "}
              <code>scenario-to-desktop pipeline logs {latest.id}</code>
            </p>
          </details>
        )}
        <DesktopDestination
          app={app}
          profile={profile}
          candidate={candidate}
          platform={platform}
        />
      </div>
    </section>
  );
}
