import { ReviewHandoff } from "./ReviewHandoff";
import { useState } from "react";
import type { ReviewResponse } from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";
import { CheckCircle2, CircleAlert, CircleMinus } from "lucide-react";
import { clear, field, outcome } from "./checkResults";
function displayTime(value: string) {
  return Number.isFinite(Date.parse(value))
    ? new Date(value).toLocaleString()
    : value;
}

export type CheckResult = {
  criterionId: string;
  verdict: "passed" | "failed";
  reference: string;
};
export function CheckEvidence({
  review,
  now,
  busy,
  save,
}: {
  review: ReviewResponse;
  now: number;
  busy: boolean;
  save: (result: CheckResult) => void;
}) {
  const evidence = review.evidence.map((item) => ({
    item,
    status: outcome(item, now),
  }));
  const attention = evidence.filter((e) => !clear.has(e.status));
  const [all, showAll] = useState(false);
  const visible = all || !attention.length ? evidence : attention;
  const passed = evidence.filter((e) => e.status === "passed").length;
  const waived = evidence.filter((e) => e.status === "waived").length;
  const skipped = evidence.filter((e) => e.status === "not_applicable").length;
  const extra = review.findings.filter(
    (f) => !evidence.some((e) => e.item.criterion_id === f.criterion_id),
  );
  return (
    <section className="evidence-list">
      <h2>
        {attention.length
          ? String(attention.length) + " to resolve"
          : evidence.length
            ? "Recorded checks"
            : "No results recorded"}
      </h2>
      {evidence.length > 0 && (
        <>
          <div className="check-segments" aria-hidden>
            {evidence.map(({ item, status }, i) => (
              <i
                key={field(item, "criterion_id") + String(i)}
                data-result={status}
              />
            ))}
          </div>
          <p className="mut">
            {passed} passed · {waived} waived · {skipped} don’t apply
          </p>
          {!!attention.length && attention.length < evidence.length && (
            <button
              className="b txt"
              aria-pressed={all}
              onClick={() => showAll(!all)}
            >
              {all
                ? "Only unresolved checks"
                : "Show all " + String(evidence.length) + " checks"}
            </button>
          )}
        </>
      )}
      {!!attention.length && <ReviewHandoff review={review} now={now} />}
      {extra.map((item, i) => (
        <p key={i}>{field(item, "message") || field(item, "criterion_id")}</p>
      ))}
      {visible.map(({ item, status }, index) => {
        const id = field(item, "criterion_id");
        const finding = review.findings.find((f) => f.criterion_id === id);
        const human =
          !!field(item, "independent_review") &&
          field(item, "applicability") === "applicable" &&
          field(item, "status") === "unknown";
        const mutable =
          review.status === "blocked" || review.status === "agent_review";
        const title =
          id === "platform-delivery-proven"
            ? "Install, update and remove this build"
            : field(item, "title") || id.replace(/-/g, " ");
        const Icon =
          status === "passed"
            ? CheckCircle2
            : clear.has(status)
              ? CircleMinus
              : CircleAlert;
        const reason = human
          ? ""
          : field(item, "detail") ||
            (finding && field(finding, "message")) ||
            field(item, "applicability_reason");
        const values = [
          [
            "Requirement",
            id === "platform-delivery-proven"
              ? "Check the signature, installation, app window and main tasks. Update the app, then uninstall it."
              : field(item, "expectation"),
          ],
          [
            "Follow-up",
            !clear.has(status) && !human
              ? [field(item, "repair_topic"), field(item, "repair_skill")]
                  .filter(Boolean)
                  .join(" · ")
              : "",
          ],
          ["Owner", field(item, "owner") || field(item, "producer")],
          [
            "Applies because",
            field(item, "applicability") === "applicable"
              ? field(item, "applicability_reason")
              : "",
          ],
          [human ? "Prepared" : "Observed", displayTime(field(item, "observed_at"))],
          ["Evidence", field(item, "reference")],
          ["Expires", displayTime(field(item, "expires_at"))],
          ["Waiver", field(item, "waiver_reason")],
          ["Waived until", displayTime(field(item, "waiver_until"))],
          ["Reviewed by", field(item, "reviewer")],
          ["Review record", field(item, "human_reference")],
          ["Reviewed", displayTime(field(item, "reviewed_at"))],
          ["Check", id],
        ];
        return (
          <details key={id || index}>
            <summary>
              <Icon size={20} aria-hidden data-result={status} />
              <span>{title}</span>
              <small>{status.replace(/_/g, " ")}</small>
            </summary>
            {reason && <p>{reason}</p>}
            <dl>
              {values.map(([label, value]) =>
                value ? (
                  <div key={label}>
                    <dt>{label}</dt>
                    <dd>{value}</dd>
                  </div>
                ) : null,
              )}
            </dl>
            {human && mutable && (
              <IndependentCheck
                criterionId={id}
                key={field(item, "reviewed_at")}
                busy={busy}
                save={save}
                recorded={!!field(item, "human_verdict")}
              />
            )}
          </details>
        );
      })}
    </section>
  );
}

function IndependentCheck({
  criterionId,
  busy,
  save,
  recorded,
}: {
  criterionId: string;
  busy: boolean;
  recorded: boolean;
  save: (result: CheckResult) => void;
}) {
  const [reference, setReference] = useState("");
  const [verdict, setVerdict] = useState<CheckResult["verdict"]>();
  const [editing, edit] = useState(!recorded);
  if (!editing)
    return (
      <button
        type="button"
        className="b"
        disabled={busy}
        onClick={() => edit(true)}
      >
        Update my observation
      </button>
    );
  return (
    <form
      className="human-check"
      onSubmit={(event) => {
        event.preventDefault();
        if (verdict && reference.trim() && !busy)
          save({ criterionId, verdict, reference: reference.trim() });
      }}
    >
      <fieldset disabled={busy}>
        <legend>What did you observe on this build?</legend>
        <label>
          <input
            type="radio"
            name="verdict"
            required
            checked={verdict === "passed"}
            onChange={() => setVerdict("passed")}
          />{" "}
          Passed
        </label>
        <label>
          <input
            type="radio"
            name="verdict"
            required
            checked={verdict === "failed"}
            onChange={() => setVerdict("failed")}
          />{" "}
          Failed
        </label>
        <label className="proof-ref">
          Evidence reference
          <input
            type="text"
            required
            maxLength={512}
            value={reference}
            onChange={(e) => setReference(e.target.value)}
            placeholder="Report ID or link without credentials"
          />
        </label>
        <p>
          Your signed-in name and the time will be recorded with this result.
          This leaves release approval separate.
        </p>
        <button
          className="b"
          type="submit"
          disabled={!verdict || !reference.trim()}
        >
          Save observation
        </button>
        {recorded && (
          <button type="button" className="b txt" onClick={() => edit(false)}>
            Cancel
          </button>
        )}
      </fieldset>
    </form>
  );
}
