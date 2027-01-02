import React, { useState } from "react";
import { B, Tabs } from "./shared";

const periods = {
  "7 days": "week",
  "30 days": "month",
  "First week": "cohort",
};
const when = (s) =>
  new Date(s).toISOString().slice(0, 16).replace("T", " ") + " UTC";
const ratio = (n, d) =>
  d
    ? new Intl.NumberFormat("en-US", {
        style: "percent",
        maximumFractionDigits: 1,
      }).format(n / d)
    : "unknown";

function money(value, currency) {
  if (value == null) return "unknown";
  const formatter = new Intl.NumberFormat("en-US", {
    style: "currency",
    currency,
    currencyDisplay: "code",
  });
  const exponent = formatter.resolvedOptions().maximumFractionDigits;
  return formatter.format(value / 10 ** exponent);
}

function Amounts({ amounts, sessions }) {
  return amounts.map((m) => {
    const show = (n) => money(n, m.currency);
    const s = m.settlement;
    return (
      <div key={m.currency}>
        <b>{show(m.gross)} gross</b>
        <small>
          Initial fees {show(m.fees)} · Refunded {show(s?.initial.refunded)}
        </small>
        <small>
          Net sales {show(s?.netSales)} · After fees {show(s?.initialNet)}
        </small>
        {s?.initialNet != null && sessions > 0 && (
          <small>
            After fees per eligible visit {show(s?.initialNet / sessions)}
          </small>
        )}
        <small>
          Renewals {show(s?.renewalGross)} · Processor net including renewals{" "}
          {show(s?.processorNet)}
        </small>
        {s && (
          <details>
            <summary>Balance through {when(s.through)}</summary>
            <small>
              Initial fees with adjustments {show(s.initial.fees)} · Retained
              taxes {show(s.tax)}
            </small>
            <small>
              Pending refunds {show(s.initial.pending)} · Open disputes{" "}
              {show(s.initial.disputes)} · Losses {show(s.initial.losses)}
            </small>
            <small>
              Renewal fees {show(s.renewals.fees)} · Refunded{" "}
              {show(s.renewals.refunded)} · Pending {show(s.renewals.pending)}
            </small>
            <small>
              Open renewal disputes {show(s.renewals.disputes)} · Losses{" "}
              {show(s.renewals.losses)}
            </small>
          </details>
        )}
      </div>
    );
  });
}

// Compare like-for-like bundle components, keeping absent evidence unknown.
// A growing publication window can add purchases without correcting a receipt.
function BundleChanges({ prior, report }) {
  if (!prior) return null;
  const changes = [];
  for (const row of report.bundle) {
    const old = prior.bundle.find((item) => item.currency === row.currency);
    if (!old) {
      changes.push(`${row.currency.toUpperCase()} is new to this report.`);
      continue;
    }
    function compare(label, now, then) {
      if (now === then) return;
      if (now == null || then == null || !Number.isSafeInteger(now - then)) {
        changes.push(`${label} change is unknown for ${row.currency.toUpperCase()}.`);
        return;
      }
      const amount = money(Math.abs(now - then), row.currency);
      changes.push(`${label} ${now > then ? "up" : "down"} ${amount}`);
    }
    compare("Initial gross", row.gross, old.gross);
    const settled = row.settlement;
    const past = old.settlement;
    if (!settled || !past) {
      compare("Initial fees", row.fees, old.fees);
      if (Boolean(settled) !== Boolean(past)) {
        changes.push(`${row.currency.toUpperCase()} settlement is now ${settled ? "available" : "unknown"}.`);
      }
      continue;
    }
    compare("Renewal gross", settled.renewalGross, past.renewalGross);
    for (const [stage, title] of [["initial", "Initial"], ["renewals", "Renewal"]]) {
      for (const [field, label] of [
        ["refunded", "refunds"],
        ["pending", "pending refunds"],
        ["disputes", "disputes"],
        ["losses", "losses"],
        ["fees", "fees"],
      ]) {
        compare(`${title} ${label}`, settled[stage][field], past[stage][field]);
      }
    }
    compare("Processor net", settled.processorNet, past.processorNet);
  }
  for (const old of prior.bundle) {
    if (!report.bundle.some((row) => row.currency === old.currency)) {
      changes.push(`${old.currency.toUpperCase()} is absent from this report.`);
    }
  }
  if (!changes.length) return null;
  return (
    <div className="oc-receipt">
      <b>Bundle changes since {when(prior.observed)}</b>
      {prior.through !== report.through && (
        <small>The purchase window has changed.</small>
      )}
      {changes.map((line) => <small key={line}>{line}</small>)}
    </div>
  );
}

function NextCheck({ step, historical }) {
  if (!step) return null;
  return (
    <div className="oc-next-check">
      <b>{historical ? "At the time of this snapshot" : "Next check"}</b>
      <span>{step.check}</span>
      {step.recheckAt && <small>Window closes {when(step.recheckAt)}</small>}
      <details>
        <summary>Why this check?</summary>
        <small>{step.because}</small>
        <small>{step.alternative}</small>
      </details>
    </div>
  );
}

// Receipt title and publication time are frozen. The current post is editable
// and can represent a different creative by the time a refund arrives.
export function PlacementSales({ comparison, historical, load, nextChecks }) {
  const [period, select] = useState("First week");
  const { query, report, bindings, previous } = comparison;
  const checks = report.releases.map(
    (row) => nextChecks?.[row.key]?.[periods[period]],
  );
  // Report-wide ambiguity is one problem, even on a screen with many cuts.
  const common =
    checks.length > 1 &&
    checks[0]?.code === "reconcile" &&
    checks.every((step) => step?.code === checks[0].code)
      ? checks[0]
      : null;
  const complete = ["visits", "checkout", "payments"].every((stage) =>
    report.coverage.some((c) => c.stage === stage && c.state === "complete"),
  );
  return (
    <>
      <h3>{historical ? "Saved comparison" : "Published links"}</h3>
      <small>
        {historical ? "Historical evidence" : "Checked"} ·{" "}
        {when(report.observed)}
      </small>
      <Tabs items={Object.keys(periods)} v={period} set={select} />
      <small>
        {period === "First week"
          ? "Visits in the first seven days. Follow each for seven more days to see who buys."
          : "Activity since each link was published."}
        {!complete &&
          " Source coverage is incomplete. Treat these counts as provisional."}
      </small>
      <NextCheck step={common} historical={historical} />
      {report.releases.map((release, i) => {
        const link = query.links[i];
        const w = release[periods[period]];
        return (
          <section key={release.key} className="oc-site-summary oc-placement">
            <b>{bindings[i].title || link.campaign}</b>
            <small>
              {link.source} · {when(link.published)} ·{" "}
              {w.elapsed ? "Window elapsed" : "In progress"}
            </small>
            <strong>
              {w.sessions
                ? `${w.buyers} of ${w.sessions} visits led to a sale`
                : "No eligible visits recorded"}
            </strong>
            <span>
              {w.samples} tried the sample · {w.starters} started checkout
            </span>
            <small>
              Start rate {ratio(w.starters, w.sessions)} · Purchase rate{" "}
              {ratio(w.buyers, w.sessions)}
            </small>
            <span>
              {w.orders} paid {w.orders === 1 ? "order" : "orders"} · Offer
              match {w.matchedOffer ?? "unknown"}
            </span>
            {period === "First week" && (
              <small>
                {release.lateBuyers} additional buying visits by day 30
              </small>
            )}
            <Amounts amounts={w.amounts} sessions={w.sessions} />
            <NextCheck
              step={common ? null : checks[i]}
              historical={historical}
            />
            <details>
              <summary>Inspect evidence</summary>
              <small>
                {link.campaign} · {link.medium} · {link.path}
                {link.block && "#" + link.block}
              </small>
              <small>Placement {release.key}</small>
              <small>Release {bindings[i].releaseId}</small>
              <small>Destination digest {bindings[i].destinationDigest}</small>
              <small>
                Observed page revisions{" "}
                {release.revisions.join(", ") || "unknown"}
              </small>
            </details>
          </section>
        );
      })}
      <details className="oc-placement">
        <summary>Check the bundle and source coverage</summary>
        <small>
          {when(report.from)} to {when(report.through)} exclusive
        </small>
        <p>
          Initial purchases across the bundle, including those outside these
          links’ 30 day windows.
        </p>
        <BundleChanges prior={comparison.prior} report={report} />
        {report.bundle.map((m) => {
          const rest = report.unlinked.find((u) => u.currency === m.currency);
          return (
            <div key={m.currency} className="oc-receipt">
              <b>
                {m.orders - (rest?.orders || 0)} of {m.orders} orders linked ·{" "}
                {ratio(m.gross - (rest?.gross || 0), m.gross)} of gross
              </b>
              <Amounts amounts={[m]} />
              <small>
                {money(rest?.gross ?? 0, m.currency)} gross outside these links
              </small>
            </div>
          );
        })}
        {!report.bundle.length && <p>No verified orders in this period.</p>}
        <p>
          {report.touchConflicts} conflicting {report.touchConflicts === 1 ? "visit" : "visits"} ·{" "}
          {report.paymentConflicts} conflicting {report.paymentConflicts === 1 ? "payment" : "payments"}
        </p>
        {report.coverage.map((c) => (
          <small key={c.stage}>
            {c.stage} · {c.state}
            {c.through && " through " + when(c.through)}
          </small>
        ))}
        <p>
          Sample use does not confirm that someone used the product. Verified
          payments can still be refunded.
        </p>
        <small>Report digest {report.digest}</small>
      </details>
      {previous && (
        <B cls="line" onClick={() => load(previous)}>
          Previous comparison
        </B>
      )}
    </>
  );
}
