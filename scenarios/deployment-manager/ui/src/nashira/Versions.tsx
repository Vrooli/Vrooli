import { TrialControls } from "./TrialControls";
import { flushSync } from "react-dom";
import { useRef, useState } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ArrowRight, CircleCheck, OctagonPause } from "lucide-react";
import type { DeploymentProfile } from "../api/profiles";
import { listProfileReleases } from "../lib/api";
import { status } from "./shops";
import type { Row } from "./storefront";
import { appIcon } from "./icons";

import { trialOptions, stopDetail } from "./trial";
interface Props {
  profile: DeploymentProfile;
  row: Row;
  rows: Row[];
  choose: (app: string) => void;
  visit: (id: string) => void;
}

export function Versions({ profile, row, rows, choose, visit }: Props) {
  const history = useQuery({
    queryKey: ["releases", profile.id],
    queryFn: () => listProfileReleases(profile.id, 50),
  });
  const shops = row.shops.filter((s) => s.state !== "none");
  const target =
    shops.find(
      (s) => s.state === "ready" && ["linux", "website"].includes(s.id),
    ) ??
    row.shops.find((s) => s.id === "linux") ??
    row.shops.find((s) => s.id === "website");
  const trialSource =
    row.shops.find((s) => s.trial_profile === profile.id) ?? target;
  const trial = useQuery({
    ...trialOptions(
      profile.scenario,
      profile.id,
      trialSource?.id ?? "linux",
      target?.state === "ready" ? target.version : undefined,
    ),
    enabled: Boolean(
      trialSource &&
      (trialSource.trial_profile ||
        trialSource.actions.includes("pack") ||
        trialSource.state !== "none"),
    ),
  });
  const stopped =
    !trial.isError && trial.data?.state === "stopped" ? trial.data : undefined;
  const active =
    !trial.isError &&
    (trial.data?.state === "testing" || trial.data?.state === "ready")
      ? trial.data
      : undefined;
  const stable = !trial.isError ? trial.data?.stable_version : undefined;
  const releases = history.data?.releases ?? [];
  const ready = target?.state === "ready" && target.version;
  const identity = JSON.stringify([
    profile.scenario,
    profile.id,
    target?.id,
    target?.state,
    target?.version,
    target?.digest,
    target?.approval_id,
    trial.data?.revision,
    trial.data?.artifact_id,
    trial.data?.state,
  ]);
  const [previewKey, setPreview] = useState("");
  const preview = identity === previewKey && !trial.isError;
  const title = useRef<HTMLHeadingElement>(null);
  function review(active: boolean) {
    flushSync(() => setPreview(active ? identity : ""));
    if (active) {
      title.current?.focus({ preventScroll: true });
      title.current?.closest(".pg")?.scrollIntoView?.({ block: "start" });
    }
  }
  return (
    <section className="pg">
      <div className="tray" role="group" aria-label="Apps">
        {rows.map((r) => (
          <button
            key={r.app}
            aria-pressed={profile.scenario === r.app}
            onClick={() => choose(r.app)}
          >
            <img
              src={appIcon(r.app)}
              alt=""
              width={24}
              height={24}
              onError={(e) => {
                e.currentTarget.hidden = true;
              }}
            />
            {r.name}
          </button>
        ))}
      </div>
      <div className="ph0">
        <h1 tabIndex={-1} ref={title}>
          {preview && ready
            ? `${row.name} ${ready}${trial.data?.candidate?.eligible ? " is ready" : ""}`
            : stopped
              ? `${stopped.version} is stopped`
              : active
                ? active.state === "ready"
                  ? `${active.version} finished its trial`
                  : `${active.version} is with the first group`
                : ready
                  ? `${row.name} ${ready} is ready`
                  : `${row.name} versions`}
        </h1>
        <p>
          {preview
            ? stopped
              ? `Repair for ${stopped.version}. The stable version is ${stable ?? "unchanged"}.`
              : "Review the update before sending it."
            : stopped
              ? stopDetail(stopped)
              : active
                ? active.state === "ready"
                  ? "All admitted installations opened the update. You decide whether to send it to everyone."
                  : "A failed launch or missing startup confirmation stops new offers automatically."
                : ready
                  ? "Review the release before choosing who gets it."
                  : "Choose a shop to inspect its builds and customer checks."}
        </p>
        <Link className="b txt" to={"?"+new URLSearchParams({page:"checks",app:profile.scenario,profile:profile.id}).toString()}>Readiness checks <ArrowRight size={17}/></Link>
      </div>
      <div className="two w">
        <div>
          {trial.isError ? (
            <p role="alert">{trial.error.message}</p>
          ) : trial.data?.state === "unconnected" ? (
            <p>Connect your website to check limited updates.</p>
          ) : trial.data && target ? (
            <TrialControls
              key={identity}
              preview={preview}
              review={review}
              shop={target}
              profile={profile}
              trial={trial.data}
            />
          ) : null}
          <section className="sec">
            <h2>So far</h2>
            {(stopped || stable) && (
              <div className="rows">
                {stopped && (
                  <div className="arow">
                    <b className="vn">{stopped.version}</b>
                    <span>
                      <b>Trial stopped</b>
                      <small>
                        {stopped.admitted} admitted · {stopped.opened} opened ·{" "}
                        {stopped.failed} failed
                      </small>
                      {stopped.reason &&
                        stopped.reason !== stopDetail(stopped) && (
                          <small>{stopped.reason}</small>
                        )}
                    </span>
                    <OctagonPause />
                  </div>
                )}
                {stable &&
                  !releases.some(
                    (r) =>
                      r.release_version === stable && r.channel === "stable",
                  ) && (
                    <div className="arow">
                      <b className="vn">{stable}</b>
                      <span>Current stable version</span>
                      <CircleCheck />
                    </div>
                  )}
              </div>
            )}
            {history.isPending ? (
              <p>Reading versions…</p>
            ) : history.error ? (
              <p role="alert">{history.error.message}</p>
            ) : !releases.length ? (
              !stopped && !stable && <p>No recorded releases.</p>
            ) : (
              <div className="rows">
                {releases.map((r) => (
                  <Link
                    key={r.id}
                    className="arow"
                    to={"/releases/" + encodeURIComponent(r.id)}
                  >
                    <b className="vn">{r.release_version}</b>
                    <span>
                      <b>{new Date(r.created_at).toLocaleDateString()}</b>
                      <small>
                        {r.channel} · {r.status}
                      </small>
                    </span>
                    {r.status === "published" ? (
                      <CircleCheck />
                    ) : r.status === "failed" ? (
                      <OctagonPause />
                    ) : (
                      <ArrowRight />
                    )}
                  </Link>
                ))}
              </div>
            )}
          </section>
        </div>
        <div className="tw">
          <h2>When, and can you take it back?</h2>
          <table className="plain">
            <thead>
              <tr>
                <th>Shop</th>
                <th>Arrives</th>
                <th>Undo</th>
              </tr>
            </thead>
            <tbody>
              {(shops.length ? shops : row.shops).map((s) => (
                <tr key={s.id}>
                  <th scope="row">
                    <button className="lnk" onClick={() => visit(s.id)}>
                      {s.name}
                    </button>
                  </th>
                  <td>
                    {s.state === "open"
                      ? s.version
                        ? `${s.version} available now`
                        : "Available now"
                      : s.state === "ready"
                        ? [s.version, s.review_time].filter(Boolean).join(" · ")
                        : status(s.state).label}
                  </td>
                  <td>{s.back}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </section>
  );
}
