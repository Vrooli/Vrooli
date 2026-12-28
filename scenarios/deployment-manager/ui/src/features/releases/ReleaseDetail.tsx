import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { ArrowLeft, ArrowRight, RefreshCw } from "lucide-react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import type { Release } from "../../lib/api";
import { Waiting, Retry } from "../../nashira/feedback";
import { appIcon } from "../../nashira/icons";
import { destination } from "../../nashira/destinations";
import { hasCandidatePreparationSearchParams } from "./candidatePreparationLink";
import { Lease, ReleaseOperationPanel } from "./ReleaseOperationPanel";
import { Evidence, Receipts, Standing, Targets } from "./ReleaseEvidence";
import { at, isCloudPublication, words } from "./releaseFormat";
import { running, useReleaseRecord } from "./releaseRecord";
import "../../nashira/cloud.css";
import "./releaseDetail.css";

const ExistingCloudUpdateReview = lazy(async () => ({
  default: (await import("./ExistingCloudUpdateReview")).ExistingCloudUpdateReview,
}));
const LPBSCandidatePreparation = lazy(async () => ({
  default: (await import("./LPBSCandidatePreparation")).LPBSCandidatePreparation,
}));

function Prepare({ release }: { release: Release }) {
  const [params] = useSearchParams();
  const [opened, open] = useState(
    () =>
      hasCandidatePreparationSearchParams(params) ||
      params.has("readiness_review_key") ||
      params.get("prepare") === "1",
  );
  const [mounted, mount] = useState(opened);
  const section = useRef<HTMLDetailsElement>(null);
  const focus = useRef(params.get("prepare") === "1");
  useEffect(() => {
    if (!focus.current) return;
    section.current?.querySelector("summary")?.focus();
    section.current?.scrollIntoView?.({ block: "start" });
    focus.current = false;
  }, []);
  const kind = release.destination_revision?.kind?.toLowerCase();
  if (!kind || !["cloud", "lpbs", "lpbs-channel"].includes(kind)) return null;
  return (
    <details
      className="rd-prepare"
      ref={section}
      open={opened}
      onToggle={(e) => {
        open(e.currentTarget.open);
        if (e.currentTarget.open) mount(true);
      }}
    >
      <summary>Prepare another release</summary>
      {mounted && (
        <Suspense fallback={<Waiting>Opening build tools…</Waiting>}>
          <LPBSCandidatePreparation release={release} />
          {kind === "cloud" && (
            <div className="cc">
              <ExistingCloudUpdateReview release={release} />
            </div>
          )}
        </Suspense>
      )}
    </details>
  );
}

function ReceiptArt({ alert, passed }: { alert: boolean; passed: boolean }) {
  return (
    <svg
      className="rd-art"
      viewBox="0 0 220 144"
      fill="none"
      stroke="#131a54"
      strokeWidth="4"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden
    >
      <path d="M13 131h194" />
      <rect x="45" y="48" width="119" height="81" rx="12" fill="#2436c9" />
      <path d="M45 66h119" />
      <rect x="31" y="61" width="120" height="68" rx="11" fill="#ff805a" />
      <path d="M39 96h104" />
      <path d="M54 112h23" stroke="#fff1bd" />
      <circle cx="130" cy="110" r="6" fill="#ffcf33" />
      <path d="M44 83h95" strokeWidth="7" />
      <g className="rd-paper">
        <path d="M54 82V10l10 6 10-6 9 6 9-6 9 6 9-6 9 6 10-6v72Z" fill="#fff8dd" />
        <path d="M68 32h43M68 46h25m-25 14h33" strokeWidth="5" />
      </g>
      <g className="rd-stamp" transform="translate(154 61)">
        <circle r="34" cx="4" cy="5" fill="#131a54" />
        <circle r="34" fill={alert ? "#fc7052" : passed ? "#76e3b3" : "#cbe4ff"} />
        {alert ? (
          <path d="M0 -15v17m0 12v.5" strokeWidth="8" />
        ) : passed ? (
          <path d="m-14 0 9 10 20-23" strokeWidth="8" />
        ) : (
          <path d="M0 -17V0l12 6" strokeWidth="6" />
        )}
      </g>
      <path d="m21 35-9-6m17-6-4-10m164 95 11 5m-9-18 13-4" stroke="var(--skyt)" />
    </svg>
  );
}

const messages = {
  recovery: [
    "Looking up the recovery decision…",
    "Recovery check finished. See the saved decision and receipts.",
  ],
  verify: ["Resuming verification…", "Verification updated. Review the saved checks below."],
  close: ["Confirming the serving bundle…", "Release closed without promotion. The server is unchanged."],
  lease: [
    "Preparing the renewal review…",
    "Renewal review returned. Check the server lease for the terms.",
  ],
  retirement: [
    "Checking the saved retirement receipt…",
    "Retirement check finished. See the server receipt below.",
  ],
  download: [
    "Checking published downloads…",
    "Download checks finished. See the result for each target.",
  ],
} as const;

function Detail({ id, requested }: { id: string; requested: string }) {
  const {
    release: r,
    profile,
    dossier,
    fallback,
    operation,
    check,
    busy,
    mismatch,
    refresh,
  } = useReleaseRecord(id, requested);
  const [params, setParams] = useSearchParams();
  const owner = profile.isError ? undefined : profile.data;
  const link = (page: string, extra?: Record<string, string>) =>
    "/?" +
    new URLSearchParams({
      page,
      ...(owner && { app: owner.scenario, profile: owner.id }),
      ...extra,
    }).toString();
  const back = (
    <Link className="back" to={link("versions")}>
      <ArrowLeft size={19} aria-hidden />
      Versions
    </Link>
  );
  const refreshAll = () => {
    check.reset();
    void refresh();
  };
  if (!r)
    return (
      <div className="rd-page">
        {back}
        {fallback.isError ? (
          <Retry title="Couldn’t open this release" error={fallback.error} retry={refreshAll} />
        ) : (
          <Waiting>Reading the release and its checks…</Waiting>
        )}
      </div>
    );
  const current = dossier.isError ? undefined : dossier.data;
  const op = operation.isError || mismatch ? undefined : operation.data;
  const profileCloud = owner && destination(owner) === "cloud";
  const deployment = op?.cloud_step?.deployment_id || op?.cloud_existing_deployment_id;
  const channel =
    r.destination_revision?.kind === "cloud" ? r.destination_revision.channel : r.channel;
  const restored = current?.health.status === "recovered";
  const alert =
    !!current?.health.alerts?.length ||
    !!current?.missing_proof?.length ||
    current?.health.status === "attention" ||
    (!restored && ["failed", "verify_failed", "ambiguous"].includes(r.status)) ||
    !!op?.cloud_recovery_handoff ||
    ["failed", "ambiguous"].includes(op?.status ?? "");
  const passed =
    current?.health.status === "healthy" &&
    current.health.publication_verified &&
    (isCloudPublication(r) || current.health.client_updates_healthy) &&
    !operation.error &&
    !mismatch &&
    !op?.error;
  const props = { disabled: busy, run: check.mutate };
  const routeMismatch = !!requested && (mismatch || !!operation.error);
  const waiting = operation.isLoading || running(op?.status);
  return (
    <article className="rd-page" data-testid="release-detail">
      <div className="rd-row">
        {back}
        <div className="rd-actions">
          {profileCloud && op && (
            <Link
              className="b"
              to={link("cloud", {
                operation_id: op.operation_id,
                ...(deployment && { deployment }),
                ...(deployment &&
                  channel && { environment: channel === "stable" ? "production" : channel }),
              })}
            >
              Cloud activity <ArrowRight size={16} aria-hidden />
            </Link>
          )}
          <button className="b" onClick={refreshAll} disabled={busy}>
            <RefreshCw size={16} aria-hidden />
            {dossier.isFetching ? "Refreshing…" : "Refresh"}
          </button>
        </div>
      </div>
      <header className="rd-title">
        <div>
          <div className="rd-name">
            {owner && (
              <img
                src={appIcon(owner.scenario)}
                alt=""
                width={28}
                height={28}
                onError={(e) => {
                  e.currentTarget.hidden = true;
                }}
              />
            )}
            {owner?.name || r.profile_id}
          </div>
          <h1>
            {r.release_version} · {r.channel}
          </h1>
          <p>
            {restored ? "Recovered · " : null}
            {op?.active_stage === "retired-unapproved"
              ? "Retired without promotion"
              : op?.active_stage === "closed-unapproved"
              ? "Closed without promotion"
              : r.status === "verify_failed"
              ? restored
                ? "Original verification failed"
                : "Verification failed"
              : words(r.status)}{" "}
            · {at(r.updated_at)}
          </p>
        </div>
        <ReceiptArt alert={alert} passed={passed && !waiting} />
      </header>
      {profile.isError && (
        <Retry
          title="App profile unavailable"
          error={profile.error}
          retry={() => void profile.refetch()}
        />
      )}
      {dossier.isError && (
        <Retry
          title="Health unavailable. Publication and updates are unconfirmed."
          error={dossier.error}
          retry={refreshAll}
        />
      )}
      {operation.error && (
        <Retry
          title="Couldn’t confirm operation status"
          error={operation.error}
          retry={() => void operation.refetch()}
        />
      )}
      {mismatch && (
        <p role="alert" className="rd-warning">
          This link names a different operation. Open the one saved with this release.
        </p>
      )}
      {routeMismatch && (
        <button
          className="b"
          onClick={() => {
            const next = new URLSearchParams(params);
            next.delete("operation_id");
            setParams(next, { replace: true });
          }}
        >
          Open saved release
        </button>
      )}
      {check.variables && check.variables !== "observe" && (
        <div className="rd-feedback">
          {check.isPending && <Waiting>{messages[check.variables][0]}</Waiting>}
          {check.isError && (
            <Retry
              title="Couldn’t confirm the result. Refresh the saved record."
              error={check.error}
              retry={refreshAll}
            />
          )}
          {check.isSuccess && !operation.error && current && (
            <p role="status">{messages[check.variables][1]}</p>
          )}
        </div>
      )}
      <div className={"rd-columns" + (op || operation.isLoading ? "" : " rd-summary-first")}>
        <div className="rd-main">
          {operation.isLoading && <Waiting>Reading progress and recovery…</Waiting>}
          {op && (
            <ReleaseOperationPanel
              operation={op}
              {...props}
              observing={check.variables === "observe" && check.isPending}
              observation={check.data}
              observationError={check.variables === "observe" ? check.error : null}
            />
          )}
          <Targets
            release={r}
            disabled={busy || waiting || !!operation.error || mismatch || !current}
            verify={() => check.mutate("download")}
          />
          <Receipts release={r} />
        </div>
        <aside className="rd-side">
          {current && (
            <Standing
              dossier={current}
              checks={
                owner &&
                link(
                  "checks",
                  r.readiness_review_key ? { review: r.readiness_review_key } : undefined,
                )
              }
            />
          )}
          {op && <Lease operation={op} {...props} />}
          {r.release_notes && (
            <section className="rd-stack">
              <h2>Release notes</h2>
              <p className="rd-notes">{r.release_notes}</p>
            </section>
          )}
        </aside>
      </div>
      <Evidence release={r} />
      {current && !mismatch && !operation.isError && <Prepare release={r} />}
    </article>
  );
}

export function ReleaseDetail() {
  const { id = "" } = useParams();
  const [params] = useSearchParams();
  const requested = params.get("operation_id") || "";
  const dark = localStorage.getItem("nashira.theme") === "dark";
  return (
    <div id="app" className={"rd-shell" + (dark ? " dark" : "")}>
      <Detail key={JSON.stringify([id, requested])} id={id} requested={requested} />
    </div>
  );
}
