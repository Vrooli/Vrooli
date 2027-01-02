import type { ReleaseOperation } from "../lib/api";
import { Hold } from "./Hold";

function stoppedDuringReservation(op: ReleaseOperation) {
  const stage = op.active_stage || "";
  if (op.status === "failed")
    return ["cloud_admission", "enrollment-blocked", "deployment-unsent"].includes(stage);
  return (
    op.status === "ambiguous" &&
    [
      "awaiting_enrollment",
      "enrolling",
      "enrollment-reconcile",
      "reservation-confirmed",
    ].includes(stage)
  );
}

function canRetryRetirement(op: ReleaseOperation) {
  const receipt = op.cloud_teardown_receipt;
  if (
    !receipt ||
    receipt.owner_receipt ||
    !["pending", "ambiguous"].includes(receipt.state)
  )
    return false;
  const server = op.cloud_compute_manager_instance_id;
  return (
    !!server &&
    op.cloud_acquire_receipt?.instance_id === server &&
    receipt.compute_manager_instance_id === server &&
    receipt.teardown_idempotency_key === "dm-release:" + op.operation_id
  );
}

export function RetirementRetry({
  operation,
  disabled,
  retry,
}: {
  operation: ReleaseOperation;
  disabled: boolean;
  retry: () => void;
}) {
  const canceled =
    operation.status === "canceled" &&
    operation.active_stage === "reservation-canceled" &&
    !operation.cloud_step &&
    !operation.cloud_existing_deployment_id;
  if (
    (!canceled && operation.status !== "complete") ||
    !canRetryRetirement(operation)
  )
    return null;
  return (
    <div className="cc-stack">
      <p>
        The order was saved without a receipt from Compute Manager. Retry only
        if you still want to retire{" "}
        <b>{operation.cloud_compute_manager_instance_id}</b>. This can take the
        app offline and delete server data.
      </p>
      <p>
        Deployment Manager verifies the same server and sends the original
        request only if Compute Manager has no record of it.
      </p>
      <div className="cc-actions">
        <Hold label="retry retirement" disabled={disabled} confirm={retry} />
      </div>
    </div>
  );
}

export function RetirementDecision({
  operation,
  reserved,
  disabled,
  cancel,
  retire,
}: {
  operation: ReleaseOperation;
  reserved: boolean;
  disabled: boolean;
  cancel: () => void;
  retire: () => void;
}) {
  if (operation.status === "complete")
    return (
      <>
        <p>
          Retiring this server may take the app offline and delete server data.
          Check the owner’s receipt before assuming billing has stopped.
        </p>
        <Hold disabled={disabled} label="request retirement" confirm={retire} />
      </>
    );
  if (reserved && !operation.cloud_step && stoppedDuringReservation(operation))
    return (
      <>
        <p>
          We’ll verify server <b>{operation.cloud_compute_manager_instance_id}</b>{" "}
          again before canceling the order and requesting retirement. Server
          data may be deleted. You’ll need a new review to order again.
        </p>
        <Hold disabled={disabled} label="cancel and retire" confirm={cancel} />
      </>
    );
  if (
    reserved &&
    !operation.cloud_step &&
    ["acquire-reconcile", "acquire-blocked"].includes(operation.active_stage || "")
  )
    return <p>Use Check server order to verify this reservation before canceling it.</p>;
  return (
    <p>Retirement is unavailable while the deployment outcome is uncertain.</p>
  );
}

const labels: Record<string, string> = {
  pending: "Retirement pending",
  ambiguous: "Retirement unconfirmed",
  released: "Server retired",
  refused: "Retirement refused",
  failed: "Retirement failed",
};

export function CloudRetirement({
  receipt,
  disabled,
  checked,
  check,
}: {
  receipt: NonNullable<ReleaseOperation["cloud_teardown_receipt"]>;
  disabled: boolean;
  checked?: boolean;
  check: () => void;
}) {
  const { state, reason } = receipt;
  const uncertain = state === "pending" || state === "ambiguous";
  return (
    <div className="cc-stack">
      <p role="status">
        <strong>{labels[state] || "Check retirement status"}</strong> · {reason}
      </p>
      {uncertain && (
        <>
          <p aria-live="polite">
            {checked
              ? "Compute Manager hasn’t confirmed retirement yet. Billing may continue."
              : "Billing may continue. This check reads the saved request without sending another retirement request."}
          </p>
          <div className="cc-actions">
            <button className="b" disabled={disabled} onClick={check}>
              Check retirement
            </button>
          </div>
        </>
      )}
    </div>
  );
}
