import type { ReleaseOperation } from "../../lib/api";
import { Hold } from "../../nashira/Hold";
import { Facts } from "./ReleaseFacts";
import { at, words } from "./releaseFormat";
import { canResumeVerification, unverifiedJourney } from "./releaseRecord";

export function CloudClosure({
  operation,
  disabled,
  close,
}: {
  operation: ReleaseOperation;
  disabled: boolean;
  close: () => void;
}) {
  const step = operation.cloud_step;
  const receipt = step?.publication_closure;
  const journey = step?.target_verification_receipt?.receipt;
  const gap = unverifiedJourney(operation);
  if (receipt)
    return (
      <details key="closed">
        <summary>Closure decision and serving bundle</summary>
        <Facts
          values={{
            "Closed by": receipt.closed_by,
            Closed: at(receipt.closed_at),
            "Server check": at(receipt.observed_at),
            "Service at closure": receipt.observed_healthy ? "Healthy" : "Needs attention",
          }}
        />
        <Facts
          copy
          values={{
            Deployment: receipt.deployment_id,
            Bundle: receipt.observed_bundle_sha256,
            Review: receipt.review_key,
            "Original evidence": receipt.original_evidence_digest,
            [receipt.original_evidence_digest === receipt.current_evidence_digest
              ? "Evidence at closure"
              : "Refreshed evidence"]: receipt.current_evidence_digest,
            "Customer journey": words(step?.target_verification_state),
            "Test Genie receipt": journey?.receipt_id,
          }}
        />
      </details>
    );
  if (gap)
    return (
      <details>
        <summary>End this release without promotion</summary>
        <p>
          {gap === "not_started"
            ? "Test Genie received no request. Starting this check still requires the original approval."
            : "Test Genie ended the run without confirming whether the customer journey works."}
        </p>
        {journey && (
          <Facts
            values={{
              "Test Genie receipt": journey.receipt_id,
              "Run outcome": words(journey.state),
              Reason: words(journey.reason_code?.replace(/^VALIDATION_REASON_CODE_/, "")),
            }}
          />
        )}
        <p>
          A release decision maker can verify the serving bundle and close this attempt.
          The server stays unchanged. No rollback starts. You can then prepare a new release.
        </p>
        <Hold label="close without promotion" disabled={disabled} confirm={close} />
      </details>
    );
  if (
    operation.status !== "ambiguous" ||
    !canResumeVerification(operation) ||
    step?.verification_state !== "passed" ||
    step.target_verification_state !== "passed"
  )
    return null;
  return (
    <details>
      <summary>If the review evidence changed</summary>
      <p>
        A refreshed review can’t replace the original approval. A release decision maker can
        check the serving bundle and close this attempt without promotion. The server stays
        unchanged. You can then review recovery or prepare another release.
      </p>
      <Hold label="close without promotion" disabled={disabled} confirm={close} />
    </details>
  );
}
