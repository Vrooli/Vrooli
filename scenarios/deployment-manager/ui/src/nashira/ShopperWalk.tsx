import { RepairDecision } from "./repairDecision";
import { useLayoutEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  CircleCheck,
  CircleHelp,
  CircleX,
  Clock,
  Footprints,
  UserCheck,
} from "lucide-react";
import { useSales } from "./sales";
import { CheckoutReport } from "./CheckoutReport";
import type { useShopperWalk, Step } from "./useShopperWalk";

const labels = [
  ["finds", "Finds it"],
  ["gets", "Gets it"],
  ["opens", "Opens it"],
  ["pays", "Pays"],
  ["updates", "Gets the update"],
  ["leaves", "Leaves"],
] as const;

function status(step?: Step) {
  const d = step?.decision;
  switch (d?.verdict) {
    case "got_through":
      return {
        Icon: CircleCheck,
        text: d.money === "test" ? "Passed with test money" : "Got through",
      };
    case "turned_back":
      return { Icon: CircleX, text: d.reason || "Turned back" };
    case "by_hand":
      if (d.person) return { Icon: UserCheck, text: "Checked by " + d.person };
      break;
    case "not_yet":
      return { Icon: Clock, text: d.reason || "Not tried yet" };
    case "could_not_check":
      return { Icon: CircleHelp, text: d.reason || "Couldn’t check" };
  }
  return { Icon: Footprints, text: "Not checked" };
}

function WalkGallery({
  frames,
}: {
  frames: ReturnType<typeof useShopperWalk>["pictures"];
}) {
  const [chosen, pick] = useState<string>();
  const [full, enlarge] = useState(false);
  const current =
    frames.find((frame) => frame.capture_id === chosen) ??
    frames[frames.length - 1];
  if (!current) return null;
  const index = frames.indexOf(current);
  function move(offset: number) {
    const frame = frames[index + offset];
    if (frame) pick(frame.capture_id);
  }
  return (
    <section aria-label="App captures">
      <div
        className="walk-pages"
        role="group"
        aria-label="Picture controls"
        onKeyDown={(event) => {
          if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey)
            return;
          if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
          event.preventDefault();
          move(event.key === "ArrowLeft" ? -1 : 1);
        }}
      >
        {frames.length > 1 && (
          <>
            <button
              type="button"
              aria-label="Previous picture"
              aria-disabled={index === 0}
              onClick={() => move(-1)}
            >
              <ArrowLeft size={19} />
            </button>
            <span aria-live="polite">
              {index + 1} of {frames.length}
            </span>
            <button
              type="button"
              aria-label="Next picture"
              aria-disabled={index === frames.length - 1}
              onClick={() => move(1)}
            >
              <ArrowRight size={19} />
            </button>
          </>
        )}
        <button
          type="button"
          aria-pressed={full}
          onClick={() => enlarge(!full)}
        >
          {full ? "Fit picture" : "Actual size"}
        </button>
      </div>
      <div
        className={"walk-frame" + (full ? " full" : "")}
        tabIndex={full ? 0 : undefined}
        key={current.capture_id}
      >
        <img src={current.png} alt="Redacted app capture" />
      </div>
    </section>
  );
}

export function ShopperWalk({
  visit,
}: {
  visit: ReturnType<typeof useShopperWalk>;
}) {
  const { app, shop, enabled, query, result, reason, stopped } = visit;
  const published = shop.state === "open" || shop.state === "partly_open";
  const month = new Date().toISOString().slice(0, 7);
  const sales = useSales(published && shop.id === "website" ? month : "");
  const report =
    published &&
    shop.id === "website" &&
    !sales.isError &&
    sales.data?.month === month
      ? sales.data
      : undefined;
  const checkout = report?.checkouts?.find(
    (c) => c.app === app && c.shop === shop.id,
  );
  const activity = report?.activity?.find((a) => a.app === app);
  const missing = checkout ? checkout.started - checkout.paid : 0;
  const hasGap = missing > 0;
  const dialog = useRef<HTMLDialogElement>(null);
  const strip = useRef<HTMLElement>(null);
  const { selected, inspect, dismiss } = visit;
  useLayoutEffect(() => {
    if (selected && !dialog.current?.open) dialog.current?.showModal();
  }, [selected]);
  const detail = result?.steps?.find((step) => step.id === selected);
  const walk = result?.walk;
  const { prepare } = visit;
  const repair =
    detail?.decision?.verdict === "turned_back" &&
    !result?.repair_error &&
    result?.repair?.step === detail.id
      ? result.repair
      : undefined;
  const retry = prepare.isError && prepare.variables === walk?.id;
  const lastPicture = visit.pictures[visit.pictures.length - 1];
  const offer = detail?.decision?.offer;
  useLayoutEffect(() => {
    const row = strip.current;
    const card =
      row?.querySelector<HTMLElement>("figure.bad") ??
      row?.querySelector<HTMLElement>("figure.payment-gap");
    if (!row) return;
    // Move only the horizontal strip. The shop heading stays in view.
    row.scrollLeft = card
      ? card.getBoundingClientRect().left -
        row.getBoundingClientRect().left +
        row.scrollLeft -
        16
      : 0;
  }, [app, shop.id, shop.digest, stopped?.id, hasGap]);
  if (shop.state === "none" && !enabled) return null;
  return (
    <>
      <section ref={strip} className="strip" aria-label="Shopper’s six steps">
        {labels.map(([id, name]) => {
          const step = result?.steps?.find((item) => item.id === id);
          const { Icon, text } = status(step);
          const failed = step?.decision?.verdict === "turned_back";
          const gap = id === "pays" && hasGap;
          const chart = id === "pays" && !step ? checkout : undefined;
          const count =
            id === "pays"
              ? checkout?.paid
              : id === "gets"
                ? activity?.downloads
                : id === "updates"
                  ? activity?.updates
                  : undefined;
          const unit =
            id === "pays"
              ? "paid within 24h"
              : id === "gets"
                ? "authorized downloads"
                : "update requests";
          return (
            <figure
              key={id}
              className={failed ? "bad" : gap ? "payment-gap" : undefined}
            >
              <figcaption>
                <b>{name}</b>
                {published && count !== undefined && (
                  <strong>{count.toLocaleString("en-US")}</strong>
                )}
              </figcaption>
              {chart ? (
                <div
                  className="fr wide"
                  role="img"
                  aria-label={`${chart.started} checkout starts, ${chart.paid} paid within 24 hours`}
                >
                  <div className="scr checkout-bars">
                    <span>
                      Started <b>{chart.started}</b>
                    </span>
                    <i />
                    <span>
                      Paid in 24h <b>{chart.paid}</b>
                    </span>
                    <i
                      style={{
                        width: String((chart.paid / chart.started) * 100) + "%",
                      }}
                    />
                  </div>
                </div>
              ) : (
                <button
                  className={failed ? "fr wide bad" : "fr wide blank"}
                  disabled={!step}
                  aria-haspopup="dialog"
                  onClick={() => inspect(id)}
                  aria-label={name + ". " + text}
                >
                  <span className="scr">
                    {id === "opens" && lastPicture ? (
                      <img
                        className="walk-thumbnail"
                        src={lastPicture.png}
                        alt=""
                      />
                    ) : step?.observed_state ? (
                      <span className="walk-words">
                        <Icon size={21} aria-hidden="true" />
                        <span>{step.observed_state}</span>
                      </span>
                    ) : (
                      <span className="blk">
                        <Icon size={26} />
                      </span>
                    )}
                  </span>
                </button>
              )}
              {published && (
                <p className="step-count">
                  {count === undefined
                    ? "Not counted"
                    : gap && checkout
                      ? `${missing} of ${checkout.started} without payment evidence at 24h`
                      : unit}
                </p>
              )}
              <p>{chart ? "No shopper result for this step" : text}</p>
            </figure>
          );
        })}
      </section>
      {checkout && <CheckoutReport checkout={checkout} month={month} />}
      <dialog
        className="sheet walk-detail"
        ref={dialog}
        aria-labelledby="step-name"
        onClose={dismiss}
      >
        <h2 id="step-name">{labels.find(([id]) => id === selected)?.[1]}</h2>
        {detail ? (
          <>
            <p>
              <b>{status(detail).text}</b>
            </p>
            {detail.id === "opens" && visit.pictures.length > 0 && (
              <WalkGallery frames={visit.pictures} />
            )}
            {detail.id === "opens" && result?.picture_error && (
              <p role="status">The saved pictures could not be verified.</p>
            )}
            {detail.expected_state && (
              <>
                <small>Expected</small>
                <p>{detail.expected_state}</p>
              </>
            )}
            {detail.observed_state && (
              <>
                <small>On screen</small>
                <p>{detail.observed_state}</p>
              </>
            )}
            {offer && (
              <>
                <small>Observed offer</small>
                <p>
                  {offer.currency} {(offer.amount_minor / 100).toFixed(2)} per{" "}
                  {offer.interval} ·{" "}
                  {offer.trial_days
                    ? String(offer.trial_days) + "-day trial"
                    : "No trial"}{" "}
                  ·{" "}
                  {offer.audience === "new"
                    ? "New customers"
                    : offer.audience === "all"
                      ? "Everyone"
                      : "Audience unknown"}
                </p>
              </>
            )}
            {walk?.device && (
              <>
                <small>Device</small>
                <p>
                  {walk.device} · {walk.system_version} ·{" "}
                  {walk.destroyed ? "Guest removed" : "Removal unverified"}
                </p>
              </>
            )}
            {detail.started_at && !detail.started_at.startsWith("0001-") && (
              <>
                <small>Checked</small>
                <p>
                  {new Date(detail.started_at).toLocaleString()}{" "}
                  {detail.completed_at &&
                    "– " +
                      new Date(detail.completed_at).toLocaleTimeString()}{" "}
                  ·{" "}
                  {detail.decision?.judge === "rule"
                    ? "Automatic check"
                    : detail.decision?.judge}
                </p>
              </>
            )}
            {detail.decision?.verdict === "turned_back" &&
              result?.repair_error && (
                <section aria-label="Repair" aria-live="polite">
                  <p>Couldn’t check whether a repair task already exists.</p>
                  <button
                    className="b"
                    disabled={query.isFetching}
                    onClick={() => void query.refetch()}
                  >
                    Check repair status
                  </button>
                </section>
              )}
            {repair && walk?.id && (
              <section aria-label="Repair" aria-live="polite">
                {repair.task_id ? (
                  <p>
                    Agent Manager task <code>{repair.task_id}</code> prepared.
                    No run started.
                  </p>
                ) : repair.exhausted ? (
                  <p>
                    All three repair attempts have been used. Review this step
                    by hand.
                  </p>
                ) : (
                  <>
                    <p>
                      Prepare task {repair.attempt} of 3 in Agent Manager with
                      private links to the evidence. You decide when to run it.
                    </p>
                    {retry && (
                      <p role="alert">
                        {prepare.error instanceof RepairDecision
                          ? prepare.error.message
                          : "Couldn’t confirm the task. Retry to check this walk again."}
                      </p>
                    )}
                    <button
                      className="b pri"
                      type="button"
                      disabled={prepare.isPending}
                      onClick={() => walk.id && prepare.mutate(walk.id)}
                    >
                      {prepare.isPending
                        ? "Preparing task…"
                        : retry
                          ? "Try again"
                          : "Fix this"}
                    </button>
                  </>
                )}
              </section>
            )}
            <details key={detail.id}>
              <summary>File and captures</summary>
              <p>
                {app} · {shop.platform ?? "linux"} · {shop.version}
              </p>
              <small>Build fingerprint</small>
              <p>
                <code>{shop.digest}</code>
              </p>
              {walk?.download_sha256 && (
                <>
                  <small>Downloaded fingerprint</small>
                  <p>
                    <code>{walk.download_sha256}</code>
                  </p>
                </>
              )}
              {detail.evidence?.some((ref) => ref.redacted && ref.checksum) ? (
                <>
                  <h3>Device Control captures</h3>
                  {detail.evidence
                    .filter((ref) => ref.redacted && ref.checksum)
                    .map((ref) => (
                      <p key={ref.id}>
                        {ref.uri || ref.id}
                        <br />
                        <code>{ref.checksum}</code>
                      </p>
                    ))}
                </>
              ) : (
                <p>No redacted captures with checksums are available.</p>
              )}
            </details>
          </>
        ) : (
          <p>This step is no longer available.</p>
        )}
        <button className="b" onClick={() => dialog.current?.close()}>
          Close
        </button>
      </dialog>
      {reason && reason !== stopped?.decision?.reason && (
        <div className="under note1" role="status">
          <CircleHelp size={22} />
          <p>{reason}</p>
          {query.isError && (
            <button className="b" onClick={() => void query.refetch()}>
              Try again
            </button>
          )}
        </div>
      )}
      {walk?.destinations_incomplete && (
        <div className="under note1" role="status">
          <CircleHelp size={22} />
          <p>
            Some addresses couldn’t be verified. A fresh walk with a complete
            log is needed before this check can support a repair or release.
          </p>
        </div>
      )}
      {result?.walk?.destinations?.length ? (
        <details className="under">
          <summary>
            {walk?.destinations_incomplete
              ? "Verified addresses only"
              : "Addresses contacted"}
          </summary>
          <ul>
            {result.walk.destinations.map((host, i) => (
              <li key={i}>{host}</li>
            ))}
          </ul>
        </details>
      ) : null}
    </>
  );
}
