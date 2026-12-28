import { Link, useSearchParams } from "react-router-dom";
import { useEffect, type ReactNode } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  checkStagingOrder,
  closeUnapprovedCloudRelease,
  getReleaseOperation,
  resumeCloudVerification,
  resumeCloudOperation,
  requestCloudTeardown,
  reconcileCloudRecovery,
  prepareLeaseRenewalReview,
  type CloudDeploymentOption,
  type ReleaseOperation,
} from "../lib/api";
import {
  canResumeVerification,
  cloudOwnerStatus,
  hasSavedJourney,
  journeyStatus,
  verificationLabel,
  requireOperation,
  running as active,
} from "../features/releases/releaseRecord";
import { CloudRecovery } from "../features/releases/CloudRecovery";
import { CloudClosure } from "../features/releases/CloudClosure";
import { CloudRetirement, RetirementDecision, RetirementRetry } from "./CloudRetirement";
import { CloudRetirementImport } from "./CloudRetirementImport";
import { canImportRetirement, retiredOrder, retiredTarget } from "./retirement";
import { OwnerLink, RentalLink } from "./CloudOwner";
import { Hold } from "./Hold";
import { Retry, Waiting } from "./feedback";

const human = (state: string) => state.replace(/[_-]/g, " ");
const actions = {
  close: { call: closeUnapprovedCloudRelease, label: "Confirming the serving bundle…" },
  verify: {
    call: resumeCloudVerification,
    label: "Resuming verification…",
  },
  checkOrder: { call: checkStagingOrder, label: "Checking the original order with Compute Manager…" },
  resume: { call: resumeCloudOperation, label: "Resuming this operation…" },
  reconcile: {
    call: reconcileCloudRecovery,
    label: "Looking up recovery evidence…",
  },
  lease: {
    call: prepareLeaseRenewalReview,
    label: "Checking the lease renewal…",
  },
  teardown: {
    call: requestCloudTeardown,
    label: "Requesting server retirement…",
  },
  cancelReservation: {
    call: (id: string) => requestCloudTeardown(id, "cancel-reservation"),
    label: "Canceling the reservation and requesting retirement…",
  },
  checkRetirement: {
    call: (id: string) => requestCloudTeardown(id, "check"),
    label: "Checking the saved retirement receipt…",
  },
  importRetirement: {
    call: (id: string) => requestCloudTeardown(id, "import-retirement"),
    label: "Verifying retirement and the original purchase with Compute Manager…",
  },
  retryRetirement: {
    call: (id: string) => requestCloudTeardown(id, "retry"),
    label: "Checking the original server and retrying only if the request is missing…",
  },
};

function resumable(op: ReleaseOperation) {
  if (!["failed", "ambiguous"].includes(op.status)) return false;
  const step = op.cloud_step;
  if (step?.state === "waiting_input")
    return (
      step.operation_id === op.operation_id &&
      step.request_key === "dm-cloud:" + op.operation_id &&
      !!step.deployment_id && !!step.owner_operation_id
    );
  if (!step && op.cloud_acquire_compute) {
    if (
      op.status === "ambiguous" &&
      [
        "acquire-reconcile",
        "reservation-confirmed",
        "awaiting_enrollment",
        "enrolling",
        "enrollment-reconcile",
      ].includes(op.active_stage || "")
    )
      return true;
    if (
      op.status === "failed" &&
      op.cloud_compute_manager_instance_id &&
      op.active_stage === "cloud_admission"
    )
      return true;
  }
  return (
    !!step &&
    [
      "intent",
      "deployment_ready",
      "operation_admitted",
      "reconciliation_required",
      "receipt_verified",
    ].includes(step.state || "")
  );
}

export function CloudActivity({
  id,
  replacement,
  latestOrderRetired,
  profileId,
  scenario,
  environment,
  selected,
  inventory,
  ready,
  checking,
  select,
}: {
  id: string;
  replacement?: ReactNode;
  latestOrderRetired?: boolean;
  profileId: string;
  scenario: string;
  environment: string;
  selected?: CloudDeploymentOption;
  inventory: CloudDeploymentOption[];
  ready: boolean;
  checking: boolean;
  select: (deployment: CloudDeploymentOption) => void;
}) {
  const cache = useQueryClient();
  const [params] = useSearchParams();
  const record = useQuery({
    queryKey: ["cloud-operation", profileId, id],
    queryFn: async () =>
      requireOperation(
        await getReleaseOperation(id),
        { profile_id: profileId },
        id,
      ),
    retry: false,
    refetchOnWindowFocus: "always",
    refetchInterval: (q) =>
      !q.state.error && active(q.state.data?.status || "") ? 3000 : false,
  });
  const op = record.data;
  const update = useMutation({
    mutationFn: (action: keyof typeof actions) => actions[action].call(id),
    retry: false,
    onSettled: async () => {
      await record.refetch();
    },
  });
  useEffect(() => {
    if (op?.status === "complete" || op?.cloud_step?.deployment_id || op?.cloud_teardown_receipt?.state === "released")
      void cache.invalidateQueries({
        queryKey: ["cloud-deployments", scenario],
      });
  }, [cache, scenario, op?.status, op?.cloud_step?.deployment_id, op?.cloud_teardown_receipt?.state]);
  if (record.error)
    return (
      <Retry
        title="Couldn’t confirm operation status"
        error={record.error}
        retry={() => void record.refetch()}
      />
    );
  if (!op) return <Waiting>Reading progress…</Waiting>;
  const step = op.cloud_step,
    handoff = op.cloud_recovery_handoff,
    receipt = step?.verification_receipt;
  const running = active(op.status);
  const instance = op.cloud_compute_manager_instance_id;
  const deployment = step?.deployment_id || op.cloud_existing_deployment_id;
  const saved = inventory.find((d) => d.deployment_id === deployment);
  const historical = !!saved?.retired_by_operation_id || retiredOrder(op);
  const matches =
    !historical && ready &&
    !!saved &&
    saved.deployment_id === selected?.deployment_id &&
    saved.environment.toLowerCase() === environment;
  // A reservation belongs to the order, even if the inventory later gains
  // an unrelated deployment. Only a fresh purchase needs a vacant profile.
  const staging = profileId === "web-console/staging" && environment === "staging" && op.cloud_acquire_compute;
  const vacant = (staging || latestOrderRetired) && ready &&
    inventory.every((row) =>
      !!row.retired_by_operation_id || (latestOrderRetired === undefined && retiredTarget(op, row)),
    );
  const provisioning = staging && !deployment;
  const noReceipt = !instance && !op.cloud_acquire_receipt;
  const exactReceipt = !!instance && op.cloud_acquire_receipt?.instance_id === instance;
  const unallocated = provisioning && !step && noReceipt && op.status === "failed";
  const needsOrderCheck = provisioning && !step && !op.cloud_teardown_receipt &&
    ((op.status === "ambiguous" && op.active_stage === "acquire-reconcile") ||
      (op.status === "failed" && op.active_stage === "acquire-blocked"));
  const lostOrder = needsOrderCheck && (noReceipt || exactReceipt);
  const reserved = provisioning && !step && exactReceipt && op.active_stage === "reservation-confirmed";
  const unsent = unallocated && op.active_stage === "acquire-unsent";
  const refused = unallocated && op.active_stage === "acquire-refused";
  const retired = staging && retiredOrder(op);
  const expired = provisioning && op.active_stage === "reservation-ended";
  const importable = staging && canImportRetirement(op);
  const blocked = update.isPending || record.isFetching || checking;
  const check = canResumeVerification(op);
  const journey = journeyStatus(op);
  const stopped = cloudOwnerStatus(op);
  const direct = handoff?.state === "direct_activation";
  return (
    <div className="cc-stack">
      {!retired && (historical || (latestOrderRetired && !inventory.length && !provisioning)) ? (
        <p>The staging server was retired. This release is part of the deployment history.</p>
      ) : !matches && !provisioning && !retired && !importable && !checking && (
        <div className="cc-stack rd-warning">
          <p role="alert">
            {deployment ? (
              <>
                This operation belongs to <b>{saved?.domain || deployment}</b>
                {saved && " in " + saved.environment}.{" "}
                {selected && (
                  <>
                    The current selection is{" "}
                    <b>{selected.domain || selected.deployment_id}</b> in{" "}
                    {environment}.{" "}
                  </>
                )}
                {saved
                  ? "Select its deployment to use these actions."
                  : "Refresh the deployment list to confirm this target before acting."}
              </>
            ) : (
              "This operation has no assigned deployment. Check its original profile and server before continuing."
            )}
          </p>
          {saved && (
            <button className="b" onClick={() => select(saved)}>
              Select {saved.domain || saved.deployment_id} · {saved.environment}
            </button>
          )}
        </div>
      )}
      {needsOrderCheck && !lostOrder ? (
        <p role="alert">The server and order receipt don’t match. Check the original order in Compute Manager.</p>
      ) : lostOrder && exactReceipt ? (
        <p>Check that Compute Manager still confirms this reservation. Checking won’t order a server or start deployment.</p>
      ) : lostOrder ? (
        <p>Compute Manager may have reserved a server. Check the original order without ordering again or starting deployment.</p>
      ) : expired ? (
        <p>The lease ended before deployment. Check the final charges in Compute Manager and import the retirement receipt.</p>
      ) : reserved ? (
        <p>Deployment hasn’t started. Resume with the original approval, or open Server and lease to cancel and retire this server. Billing may continue until retirement.</p>
      ) : retired ? (
        <p>Compute Manager confirmed retirement. A new staging server needs a fresh review and price check.</p>
      ) : refused ? (
        <p>Compute Manager declined the order without reserving a server. Review the reason before preparing another build.</p>
      ) : unsent ? (
        <p>Compute Manager received no order. {vacant ? "Retry with the same approval, or prepare a different build. A new order replaces this one only after approval." : "Check the existing deployments before ordering another server."}</p>
      ) : provisioning && running ? (
        <p>Waiting for the first staging deployment. This server order is saved.</p>
      ) : null}
      {running ? (
        <Waiting since={Date.parse(op.created_at)}>
          {human(op.active_stage || op.status) + "…"}
        </Waiting>
      ) : (
        <strong
          className={op.status === "complete" ? "cc-success" : "cc-warning"}
        >
          {expired
            ? "Lease ended"
            : reserved
            ? "Server reserved"
            : op.active_stage === "retired-unapproved"
            ? "Retired without promotion"
            : op.active_stage === "closed-unapproved"
            ? "Closed without promotion"
            : stopped || journey || (op.status === "ambiguous" ? "Outcome unconfirmed" : human(op.status))}
        </strong>
      )}
      {running && (
        <p>
          Checking every 3 seconds. You can leave and return to this profile.
        </p>
      )}
      <p>Updated {new Date(op.updated_at).toLocaleString()}</p>
      {op.error && !direct && !stopped && (
        <p role={journey ? "status" : running || op.status === "complete" ? undefined : "alert"}>
          {op.error}
        </p>
      )}
      {op.status === "ambiguous" && !direct && !stopped && !reserved && !expired && !lostOrder && !journey && !hasSavedJourney(op) && (
        <p>
          Check this saved operation before starting another. The server may
          have received the request.
        </p>
      )}
      <dl className="cc-facts">
        {Object.entries({
          Region: op.cloud_acquire_region,
          Server: instance,
          Deployment: deployment,
          "Cloud step": step?.state,
          DNS: step?.managed_dns_state,
          "Service health": step?.verification_state,
          TLS: receipt?.tls_status,
          "Customer journeys": step?.target_verification_state,
          Recovery: direct ? undefined : step?.recovery_state,
          "Recovery journeys": step?.recovery_target_verification_state,
        }).map(
          ([label, value]) =>
            value && (
              <div key={label}>
                <dt>{label}</dt>
                <dd>
                  {["Server", "Deployment"].includes(label)
                    ? value
                    : human(value)}
                </dd>
              </div>
            ),
        )}
      </dl>
      {[!direct && step?.reason, step?.managed_dns_reason, !direct && step?.recovery_reason].map(
        (reason, index) => reason && (stopped || reason !== op.error) && <p key={index}>{reason}</p>,
      )}
      {step?.state === "waiting_input" && step.request_key && (
        <p>Original request key <code>{step.request_key}</code></p>
      )}
      {matches && check && hasSavedJourney(op) && (
        <p>Checking the saved Test Genie receipt can finish publication only while the original approval is current.</p>
      )}
      {(matches || (retired && step?.publication_closure)) && (
        <CloudClosure operation={op} disabled={blocked} close={() => update.mutate("close")} />
      )}
      {matches && handoff && (
        <CloudRecovery
          operation={op}
          disabled={blocked || running}
          check={() => update.mutate("reconcile")}
          close={() => update.mutate("close")}
        />
      )}
      <div className="cc-actions">
        {matches && !handoff && deployment && (
          <OwnerLink
            owner="scenario-to-cloud"
            path={"/#deployments/" + encodeURIComponent(deployment)}
            label="Open deployment"
          />
        )}
        {matches && !running && check && (
          <button
            className="b"
            disabled={blocked}
            onClick={() => update.mutate("verify")}
          >
            {verificationLabel(op)}
          </button>
        )}
        {lostOrder && (
          <button className="b" disabled={blocked} onClick={() => update.mutate("checkOrder")}>
            Check server order
          </button>
        )}
        {vacant && unsent && (
          <Hold disabled={blocked} label="retry this server order" confirm={() => update.mutate("resume")} />
        )}
        {(matches || provisioning) && !retired && !needsOrderCheck && resumable(op) && (
          <Hold
            disabled={blocked}
            label="resume this operation"
            confirm={() => update.mutate("resume")}
          />
        )}
        <button
          className="b txt"
          disabled={blocked}
          onClick={() => {
            update.reset();
            void record.refetch();
          }}
        >
          Refresh status
        </button>
      </div>
      {importable && instance && (
        <CloudRetirementImport
          showServerLink={!!step}
          publicationDecision={!!step && op.status === "ambiguous"}
          server={instance}
          disabled={blocked}
          record={() => update.mutate("importRetirement")}
        />
      )}
      {vacant && (unsent || refused || retired || latestOrderRetired) && !blocked && replacement && (
        <details open={params.has("cloud_revision") && params.has("region")}>
          <summary>{unsent ? "Prepare a different build" : "Prepare another staging order"}</summary>
          {replacement}
        </details>
      )}
      {op.cloud_teardown_receipt && (
        <CloudRetirement
          receipt={op.cloud_teardown_receipt}
          disabled={blocked || running}
          checked={update.isSuccess && update.variables === "checkRetirement"}
          check={() => update.mutate("checkRetirement")}
        />
      )}
      {(matches || provisioning) && (
        <RetirementRetry
          operation={op}
          disabled={blocked || running}
          retry={() => update.mutate("retryRetirement")}
        />
      )}
      {(!importable || !step) && (matches || provisioning || op.cloud_teardown_receipt) && instance && (
        <details>
          <summary>Server and lease</summary>
          <div className="cc-stack">
            <RentalLink instance={instance} />
            {!op.cloud_teardown_receipt && op.cloud_lease_renewal_receipt && (
              <p>
                {op.cloud_lease_renewal_receipt.state} ·{" "}
                {op.cloud_lease_renewal_receipt.reason}
              </p>
            )}
            {!op.cloud_teardown_receipt && exactReceipt && !needsOrderCheck && op.active_stage !== "reservation-ended" && !running && (
              <>
                <button
                  className="b"
                  disabled={blocked}
                  onClick={() => update.mutate("lease")}
                >
                  Review renewal
                </button>
                <RetirementDecision
                  operation={op}
                  reserved={!!provisioning}
                  disabled={blocked}
                  cancel={() => update.mutate("cancelReservation")}
                  retire={() => update.mutate("teardown")}
                />
              </>
            )}
          </div>
        </details>
      )}
      {update.isPending && <Waiting>{actions[update.variables].label}</Waiting>}
      {update.error && !(update.variables === "checkOrder" && (reserved || refused)) && (
        <p role="alert">
          {update.error.message}{" "}
          {update.variables !== "checkOrder" && update.variables !== "importRetirement" && (update.variables === "checkRetirement"
            ? "Check retirement again or view the server in Compute Manager."
            : "Refresh before sending another request.")}
        </p>
      )}
      <Link
        className="b"
        to={
          "/releases/" +
          encodeURIComponent(op.release_id) +
          "?operation_id=" +
          encodeURIComponent(id)
        }
      >
        View release details
      </Link>
      <details>
        <summary>Operation and evidence</summary>
        {op.cloud_qualification_receipt_id && (
          <p>
            Qualification <code>{op.cloud_qualification_receipt_id}</code>
          </p>
        )}
        <p>
          Operation <code>{id}</code>
        </p>
        <p>
          Release <code>{op.release_id}</code>
        </p>
        {step?.owner_operation_id && (
          <p>
            Cloud operation <code>{step.owner_operation_id}</code>
          </p>
        )}
        {receipt?.observed_at && (
          <p>
            Health observed {new Date(receipt.observed_at).toLocaleString()}
          </p>
        )}
        {receipt?.observed_release_digest && (
          <p>
            Serving <code>{receipt.observed_release_digest}</code>
          </p>
        )}
        {step?.target_verification_receipt?.receipt?.receipt_id && (
          <p>
            Test Genie{" "}
            <code>{step.target_verification_receipt.receipt.receipt_id}</code>
          </p>
        )}
      </details>
    </div>
  );
}
