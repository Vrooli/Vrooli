import {
  canResumeVerification,
  unverifiedJourney,
} from "../features/releases/releaseRecord";
import type { CloudDeploymentOption, ReleaseOperation } from "../lib/api";

function hasStagingServer(op: ReleaseOperation) {
  return (
    op.profile_id === "web-console/staging" &&
    !!op.cloud_acquire_compute &&
    !op.cloud_existing_deployment_id &&
    !!op.cloud_compute_manager_instance_id &&
    op.cloud_acquire_receipt?.instance_id ===
      op.cloud_compute_manager_instance_id
  );
}

function stoppedDuringReservation(op: ReleaseOperation) {
  const stage = op.active_stage || "";
  if (op.status === "failed")
    return [
      "cloud_admission",
      "enrollment-blocked",
      "deployment-unsent",
      "acquire-blocked",
    ].includes(stage);
  return (
    op.status === "ambiguous" &&
    [
      "acquire-reconcile",
      "awaiting_enrollment",
      "enrolling",
      "enrollment-reconcile",
      "reservation-confirmed",
      "reservation-ended",
    ].includes(stage)
  );
}

type Step = NonNullable<ReleaseOperation["cloud_step"]>;

function expectedDispatch(step: Step) {
  switch (step.state) {
    case "intent":
      return !step.deployment_id && !step.owner_operation_id;
    case "deployment_ready":
      return !!step.deployment_id && !step.owner_operation_id;
    default:
      return !!step.deployment_id && !!step.owner_operation_id;
  }
}

function failedActivation(op: ReleaseOperation, step: Step) {
  const decision = op.cloud_recovery_handoff;
  return (
    decision?.state === "direct_activation" &&
    decision.operation_id === op.operation_id &&
    decision.release_id === op.release_id &&
    decision.deployment_id === step.deployment_id &&
    step.recovery_idempotency_key === "dm-recovery:" + op.operation_id &&
    !step.recovery_release_digest &&
    !step.recovery_target_verification_key &&
    ["awaiting_human_recovery", "identity_unavailable"].includes(
      step.recovery_state || "",
    ) &&
    !step.publication_closure
  );
}

function pendingReleaseDecision(op: ReleaseOperation, step: Step) {
  if (step.publication_closure || step.recovery_state) return false;
  if (unverifiedJourney(op)) return true;
  const record = step.target_verification_receipt;
  return (
    canResumeVerification(op) &&
    step.verification_state === "passed" &&
    step.target_verification_state === "passed" &&
    record?.binding?.deployment_id === step.deployment_id &&
    !!record?.receipt?.receipt_id &&
    record.receipt.state === "RECEIPT_STATE_SUCCEEDED"
  );
}

export function canImportRetirement(op: ReleaseOperation) {
  if (!hasStagingServer(op) || op.cloud_teardown_receipt) return false;
  const step = op.cloud_step;
  if (!step) return stoppedDuringReservation(op);
  if (
    step.operation_id !== op.operation_id ||
    step.request_key !== "dm-cloud:" + op.operation_id ||
    !expectedDispatch(step) ||
    step.recovery_owner_operation_id
  )
    return false;
  if (op.status === "ambiguous")
    return step.state === "recovery_decision_required"
      ? failedActivation(op, step)
      : pendingReleaseDecision(op, step);
  if (op.status !== "failed") return false;
  if (
    op.active_stage === "orchestrate" &&
    step.state === "recovery_decision_required"
  )
    return failedActivation(op, step);
  if (step.recovery_state) return false;
  if (op.active_stage === "closed-unapproved")
    return (
      ["closed_direct", "closed_unverified"].includes(step.state || "") &&
      step.publication_closure?.deployment_id === step.deployment_id
    );
  return (
    op.active_stage === "orchestrate" &&
    [
      "intent",
      "deployment_ready",
      "operation_admitted",
      "cancelled",
      "failed",
      "failed_recovery",
    ].includes(step.state || "") &&
    !step.verification_state &&
    !step.verification_receipt &&
    !step.publication_closure &&
    !step.target_verification_state
  );
}

export function importedRetirement(op: ReleaseOperation) {
  const receipt = op.cloud_teardown_receipt;
  return (
    hasStagingServer(op) &&
    receipt?.state === "released" &&
    receipt.teardown_idempotency_key ===
      "dm-observed-retirement:" + op.operation_id &&
    receipt.compute_manager_instance_id ===
      op.cloud_compute_manager_instance_id &&
    !!receipt.owner_receipt &&
    ((op.status === "failed" &&
      ["orchestrate", "closed-unapproved", "retired-unapproved"].includes(
        op.active_stage || "",
      )) ||
      (op.status === "canceled" && op.active_stage === "reservation-retired"))
  );
}

export function retiredOrder(op?: ReleaseOperation) {
  if (!op || !hasStagingServer(op)) return false;
  const receipt = op.cloud_teardown_receipt;
  return (
    importedRetirement(op) ||
    (receipt?.state === "released" &&
      (op.status === "complete" || op.status === "canceled") &&
      (!receipt.compute_manager_instance_id ||
        receipt.compute_manager_instance_id ===
          op.cloud_compute_manager_instance_id) &&
      (!receipt.teardown_idempotency_key ||
        receipt.teardown_idempotency_key === "dm-release:" + op.operation_id))
  );
}

export function retiredTarget(
  op?: ReleaseOperation,
  row?: CloudDeploymentOption,
) {
  const instance = op?.cloud_compute_manager_instance_id;
  return (
    !!op &&
    !!row &&
    !!instance &&
    retiredOrder(op) &&
    row.scenario_id === "web-console" &&
    row.environment.toLowerCase() === "staging" &&
    row.deployment_id === op.cloud_step?.deployment_id &&
    ((!!op.cloud_target_id && row.target_id === op.cloud_target_id) ||
      row.target_id === "compute-manager:" + instance)
  );
}
