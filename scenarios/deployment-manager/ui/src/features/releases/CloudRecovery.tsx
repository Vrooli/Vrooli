import { useState } from "react";
import type { ReleaseOperation } from "../../lib/api";
import { OwnerLink } from "../../nashira/CloudOwner";
import { Hold } from "../../nashira/Hold";
import { CopyValue, Facts } from "./ReleaseFacts";
import { at, words } from "./releaseFormat";
import "./releaseDetail.css";

type Handoff = NonNullable<ReleaseOperation["cloud_recovery_handoff"]>;

// Only publication identities belong in the command, never owner messages,
// target labels or browser parameters. The CLI validates current state again.
const token = /^[a-zA-Z0-9][a-zA-Z0-9_./:-]*$/;
const digest = /^(?:sha256:)?[a-fA-F0-9]{64}$/;
function previewCommand(item: Handoff) {
  const {
    deployment_id: deployment,
    review_ref: review,
    recovery_idempotency_key: key,
    last_good_release_digest: previous,
    current_bundle_sha256: bundle,
  } = item;
  if (
    item.state !== "awaiting_human_decision" ||
    !review ||
    !previous ||
    !bundle ||
    !token.test(deployment) ||
    !token.test(review) ||
    !token.test(key) ||
    !digest.test(previous) ||
    !digest.test(bundle) ||
    !digest.test(item.current_release_digest ?? "")
  )
    return "";
  return [
    "scenario-to-cloud deployment rollback --dry-run",
    "--deployment '" + deployment + "'",
    "--request-key '" + key + "'",
    "--review-ref '" + review + "'",
    "--release-digest '" + previous + "'",
    "--expected-bundle-sha256 '" + bundle + "'",
    "--data-compatibility compatible --json",
  ].join(" ");
}

function Preview({ command, stale }: { command: string; stale: boolean }) {
  const [compatible, setCompatible] = useState(false);
  const [verified, setVerified] = useState(false);
  return (
    <div className="rd-rollback">
      <strong>Preview rollback with the Scenario to Cloud CLI</strong>
      <p>Review schema changes and migrations. If compatibility is uncertain, stop here.</p>
      {stale && (
        <label>
          <input
            type="checkbox"
            checked={verified}
            onChange={(e) => setVerified(e.target.checked)}
          />
          I checked the deployment again and confirmed the current bundle.
        </label>
      )}
      <label>
        <input
          type="checkbox"
          checked={compatible}
          onChange={(e) => setCompatible(e.target.checked)}
        />
        I independently verified that the previous release can read the current data.
      </label>
      <div aria-live="polite">
        {compatible && (!stale || verified) ? (
          <>
            <p>Run this preview in an authorized terminal. It leaves the deployment unchanged.</p>
            <div className="rd-command">
              <CopyValue label="rollback preview" showLabel value={command} />
            </div>
            <p>
              Check the deployment, current bundle and previous release in the reply. Save{" "}
              <code>receipt.preview_ref</code>. A separate human approval in Scenario to Cloud must
              keep that reference, the same request key and all preview arguments.
            </p>
          </>
        ) : (
          <small>Confirm these checks to reveal the preview command. Nothing runs here.</small>
        )}
      </div>
    </div>
  );
}

function DirectActivation({ item, disabled, close }: {
  item: Handoff;
  disabled: boolean;
  close: () => void;
}) {
  return (
    <section className="rd-recovery" aria-label="Review the serving build">
      <h3>
        {item.failure_kind === "target_journey"
          ? "Customer journey failed"
          : item.failure_kind === "cloud_health"
            ? "Service health check failed"
            : "Release closed without promotion"}
      </h3>
      <p>
        This build went live without a rollback target in Scenario to Cloud.
        Inspect the deployment before preparing a fix.
      </p>
      <div className="rd-actions">
        <OwnerLink owner="scenario-to-cloud" path={"/#deployments/" + encodeURIComponent(item.deployment_id)} label="Inspect deployment" />
      </div>
      <details>
        <summary>Deployment and verification evidence</summary>
        {item.verification_reason && <p>{item.verification_reason}</p>}
        <Facts copy values={{
          Deployment: item.deployment_id,
          Release: item.current_release_digest,
          Bundle: item.current_bundle_sha256,
          Candidate: item.candidate_id,
          "Journey run": item.evidence_run_id,
          "Evidence digest": item.evidence_sha256,
        }} />
      </details>
      <p>
        A release decision maker can confirm the serving bundle and close this attempt.
        The server stays unchanged. The next build needs a new review.
      </p>
      <Hold label="close without promotion" disabled={disabled} confirm={close} />
    </section>
  );
}

export function CloudRecovery({
  operation,
  disabled,
  check,
  close,
}: {
  operation: ReleaseOperation;
  disabled: boolean;
  check: () => void;
  close: () => void;
}) {
  const item = operation.cloud_recovery_handoff;
  if (!item) return null;
  const step = operation.cloud_step;
  if (
    item.operation_id !== operation.operation_id || item.release_id !== operation.release_id ||
    !step?.deployment_id || item.deployment_id !== step.deployment_id ||
    (step.operation_id && step.operation_id !== operation.operation_id)
  )
    return <p role="alert">The recovery record doesn’t match this deployment. Refresh the operation.</p>;
  if (
    item.state === "direct_activation" &&
    (operation.status === "failed" || operation.status === "ambiguous") &&
    step.state === "recovery_decision_required" &&
    (step.recovery_state === "awaiting_human_recovery" || step.recovery_state === "identity_unavailable") &&
    step.recovery_idempotency_key === "dm-recovery:" + operation.operation_id &&
    !step.recovery_owner_operation_id && !step.recovery_release_digest && !step.recovery_target_verification_key
  )
    return <DirectActivation item={item} disabled={disabled} close={close} />;
  if (item.state !== "awaiting_human_decision")
    return (
      <section className="rd-recovery" aria-label="Incomplete recovery record">
        <h3>Check the deployment record</h3>
        <p>{item.blocked_reason || "The original publication and recovery details are incomplete."}</p>
        <OwnerLink owner="scenario-to-cloud" path={"/#deployments/" + encodeURIComponent(item.deployment_id)} label="Inspect deployment" />
      </section>
    );
  const bound =
    item.recovery_idempotency_key === "dm-recovery:" + operation.operation_id &&
    (!step?.recovery_idempotency_key ||
      step.recovery_idempotency_key === item.recovery_idempotency_key);
  const attached = !!step?.recovery_owner_operation_id;
  const waiting = !step?.recovery_state || step.recovery_state === "awaiting_human_recovery";
  const stale = item.evidence_freshness !== "fresh";
  const command =
    bound && !attached && waiting && step?.state === "recovery_decision_required"
      ? previewCommand(item)
      : "";
  return (
    <section className="rd-recovery" aria-label="Failed verification recovery handoff">
      <h3>Review recovery</h3>
      <strong>
        {item.failure_kind === "publication_approval"
          ? "The original release approval no longer applies"
          : item.failure_kind === "target_journey"
          ? "Customer journey failed"
          : item.failure_kind === "cloud_health"
            ? "Service health check failed"
            : words(item.failure_kind || item.state)}
      </strong>
      {item.verification_reason && <p>{item.verification_reason}</p>}
      <p>
        {words(item.evidence_freshness)} evidence · {at(item.evidence_observed_at)}
      </p>
      <div className="rd-actions">
        <OwnerLink
          owner="scenario-to-cloud"
          path={"/#deployments/" + encodeURIComponent(item.deployment_id)}
          label={item.failure_kind === "publication_approval" ? "Inspect deployment" : "Inspect failed deployment"}
        />
        {bound && (
          <button className="b" disabled={disabled} onClick={check}>
            Check recovery
          </button>
        )}
      </div>
      {bound ? (
        <Facts copy values={{ "Recovery key": item.recovery_idempotency_key }} />
      ) : (
        <p role="alert">
          The saved recovery key doesn’t match this operation. Refresh status before continuing.
        </p>
      )}
      <details>
        <summary>Publication and failure evidence</summary>
        <p>
          {words(item.state)} · Service verification {words(item.verification_state).toLowerCase()}
        </p>
        <Facts
          copy
          values={{
            "Deployment target": item.deployment_id,
            "Publication review": item.review_ref,
            "Current bundle": item.current_bundle_sha256,
            [item.failure_kind === "publication_approval" ? "Serving release at closure" : "Failed release"]: item.current_release_digest,
            "Last good release": item.last_good_release_digest,
            ...(item.failure_kind === "target_journey" && {
              "Failed candidate": item.candidate_id,
              "Failed journey run": item.evidence_run_id,
            }),
            "Evidence digest": item.evidence_sha256,
            ...(step?.recovery_owner_operation_id && {
              "Recovery operation": step.recovery_owner_operation_id,
            }),
          }}
        />
      </details>
      {attached ? (
        <p>Check the existing recovery in Scenario to Cloud before taking further action.</p>
      ) : !waiting ? (
        <p>Confirm the existing recovery status before requesting another preview.</p>
      ) : command ? (
        <Preview
          key={[
            command,
            item.current_release_digest,
            item.evidence_sha256,
            item.evidence_freshness,
          ].join("|")}
          command={command}
          stale={stale}
        />
      ) : (
        <p>
          Rollback preview unavailable. Verify the publication review, current bundle and previous
          release in Scenario to Cloud.
        </p>
      )}
      {item.blocked_reason && <p>{item.blocked_reason}</p>}
    </section>
  );
}
