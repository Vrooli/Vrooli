import type { CloudServiceObservation, ReleaseOperation } from "../../lib/api";
import { OwnerLink, RentalLink } from "../../nashira/CloudOwner";
import { retiredOrder } from "../../nashira/retirement";
import { CloudRetirement } from "../../nashira/CloudRetirement";
import { Waiting } from "../../nashira/feedback";
import { failureAdvice } from "../../nashira/failureAdvice";
import { at, words } from "./releaseFormat";
import { Facts, Line, Status } from "./ReleaseFacts";
import { CloudRecovery } from "./CloudRecovery";
import { CloudClosure } from "./CloudClosure";
import { canResumeVerification, cloudOwnerStatus, hasSavedJourney, journeyStatus, running, verificationLabel, type Check } from "./releaseRecord";

interface Props {
  operation: ReleaseOperation;
  disabled: boolean;
  run: (kind: Check) => void;
}

function Journey({
  operation,
  recovered = false,
}: {
  operation: ReleaseOperation;
  recovered?: boolean;
}) {
  const step = operation.cloud_step;
  if (!step) return null;
  const record = recovered
    ? step.recovery_target_verification_receipt
    : step.target_verification_receipt;
  const state = recovered
    ? step.recovery_target_verification_state
    : step.target_verification_state;
  const observed = recovered
    ? step.recovery_target_verification_attempted_at
    : step.target_verification_attempted_at;
  const binding = record?.binding;
  const receipt = record?.receipt;
  const evidence = receipt?.produced_evidence_set;
  const targetMismatch = binding?.deployment_id && binding.deployment_id !== step.deployment_id;
  if (recovered && !state && !record && !step.recovery_state && !step.recovery_reason) return null;
  return (
    <section
      aria-label={
        recovered ? "Recovered target journey verification" : "Target journey verification"
      }
    >
      <Line
        label={recovered ? "Customer journey after recovery" : "Customer journey"}
        state={targetMismatch ? "unverified" : state}
      >
        {targetMismatch && <p role="alert">The journey receipt names a different deployment.</p>}
        {recovered && (
          <p>
            {words(step.recovery_state)}{" "}
            {step.recovery_reason && <span>{step.recovery_reason}</span>}
          </p>
        )}
        {binding?.https_origin && <p>{binding.https_origin}</p>}
        {state !== "not_started" && (
          <small>{observed ? "Checked " + at(observed) : "No check time recorded"}</small>
        )}
      </Line>
      {(record || (step.recovery_release_digest && recovered)) && (
        <details>
          <summary>{recovered ? "Recovered build evidence" : "Journey evidence"}</summary>
          <Facts
            copy
            values={{
              Deployment: binding?.deployment_id ?? step.deployment_id,
              Target: binding?.target_key,
              [recovered ? "Recovered release" : "Expected release"]: recovered
                ? (step.recovery_release_digest ?? binding?.expected_s2c_release_digest)
                : binding?.expected_s2c_release_digest,
              "Expected bundle": binding?.expected_deployed_bundle_sha256,
              "Test Genie receipt": receipt?.receipt_id,
              "Evidence run": evidence?.run_id,
              "Evidence catalog": evidence?.catalog_digest,
            }}
          />
          {receipt?.state && <p>Test Genie · {words(receipt.state)}</p>}
          {evidence?.artifacts?.map((artifact, index) => (
            <div className="rd-line" key={artifact.artifact_id ?? index}>
              <strong>{artifact.kind ?? "Evidence"}</strong> · {artifact.size_bytes ?? 0} bytes
              <Facts values={{ File: artifact.artifact_id, "SHA-256": artifact.checksum }} copy />
            </div>
          ))}
        </details>
      )}
    </section>
  );
}

export function Lease({ operation, disabled, run }: Props) {
  const instance = operation.cloud_compute_manager_instance_id;
  const item = operation.cloud_lease_renewal_receipt;
  if (!instance) return null;
  if (operation.cloud_teardown_receipt)
    return (
      <section className="rd-stack" aria-label="Server retirement">
        <h2>Server retirement</h2>
        <CloudRetirement
          receipt={operation.cloud_teardown_receipt}
          disabled={disabled}
          check={() => run("retirement")}
        />
        <RentalLink instance={instance} />
      </section>
    );
  if (operation.active_stage === "reservation-ended")
    return (
      <section className="rd-stack" aria-label="Server retirement">
        <h2>Lease ended</h2>
        <p>Open the staging order to import the retirement receipt. Check final billing in Compute Manager.</p>
        <RentalLink instance={instance} />
      </section>
    );
  const acquired = operation.cloud_acquire_receipt?.instance_id === instance;
  return (
    <section className="rd-stack" aria-label="Lease renewal review">
      <div className="rd-row">
        <h2>Server lease</h2>
        {item && <Status state={item.state} />}
      </div>
      {item ? (
        <>
          <Facts
            values={{
              Provider: [
                item.compute_manager_provider,
                item.compute_manager_provider_instance_id,
              ].join(" · "),
              "Original expiry": at(item.old_expires_at),
              "Proposed expiry": at(item.requested_until),
              ...(item.new_expires_at && { "Confirmed expiry": at(item.new_expires_at) }),
            }}
          />
          <p>{item.reason}</p>
          {item.authorization_fact && <small>{item.authorization_fact}</small>}
        </>
      ) : (
        <p>
          {acquired
            ? "Review a proposed 30-day extension. The expiry stays the same until Compute Manager supplies a new quote and a person approves it."
            : "No purchase receipt connects this release to the server. Check the lease in Compute Manager."}
        </p>
      )}
      <div className="rd-actions">
        {acquired && (!item || item.state === "due") && (
          <button className="b" disabled={disabled} onClick={() => run("lease")}>
            Prepare renewal review
          </button>
        )}
        <RentalLink instance={instance} />
      </div>
    </section>
  );
}

function Observation({ sample }: { sample: CloudServiceObservation }) {
  const different = sample.reasonCode === "release_mismatch";
  const time = new Date(sample.observedAt).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "medium",
  });
  return (
    <div className="rd-observation" role="status">
      <div className="rd-row">
        <strong>Latest service check</strong>
        <Status state={sample.healthy ? "healthy" : "attention"} />
      </div>
      <p>
        {sample.healthy
          ? "The service is running this release’s bundle."
          : different
            ? "The running bundle differs from this release. Check for a newer deployment or rollback."
            : sample.details || words(sample.reasonCode)}
      </p>
      <small>
        Observed <time dateTime={sample.observedAt}>{time}</time>
        {sample.tlsStatus && " · TLS " + words(sample.tlsStatus)}
      </small>
      <details>
        <summary>Compare bundles</summary>
        <Facts
          copy
          values={{
            "Release bundle": sample.expectedReleaseDigest,
            "Serving bundle": sample.observedReleaseDigest,
          }}
        />
      </details>
    </div>
  );
}

export function ReleaseOperationPanel({
  operation: op,
  disabled,
  run,
  observing,
  observation,
  observationError,
}: Props & {
  observing: boolean;
  observation?: CloudServiceObservation;
  observationError: Error | null;
}) {
  const step = op.cloud_step;
  const health = step?.verification_receipt;
  const active = running(op.status);
  const retired = retiredOrder(op);
  const interrupted = !retired && canResumeVerification(op);
  const journey = journeyStatus(op);
  const stopped = cloudOwnerStatus(op);
  const direct = op.cloud_recovery_handoff?.state === "direct_activation";
  const observable =
    !retired &&
    ["failed", "ambiguous", "complete"].includes(op.status) &&
    step?.deployment_id &&
    ["downstream_started", "verification_passed", "recovery_decision_required", "closed_unverified", "closed_direct"].includes(
      step.state ?? "",
    );
  return (
    <section className="rd-stack" aria-label="Release operation">
      <div className="rd-row" aria-live="polite">
        <h2>Release operation</h2>
        {active ? (
          <Waiting since={Date.parse(op.created_at)}>
            {words(op.active_stage || op.status) + "…"}
          </Waiting>
        ) : (
          stopped || journey ? <strong>{stopped || journey}</strong> : <Status state={op.status} />
        )}
      </div>
      {active && <p>Checking every 3 seconds. You can leave this page and come back.</p>}
      <small>
        {!active && op.active_stage && words(op.active_stage) + " · "}Last report{" "}
        {at(op.updated_at)}
      </small>
      {op.status === "ambiguous" && !direct && !stopped && !journey && !hasSavedJourney(op) && (
        <p className="rd-bad">
          The server may have accepted this request. Check the saved result before trying again.
        </p>
      )}
      {op.error && !direct && !stopped && <p className={journey ? undefined : "rd-bad"}>{op.error}</p>}
      {stopped && step && (
        <>
          <p>{step.reason || op.error}</p>
          {step.state === "waiting_input" && <Facts copy values={{ "Original request key": step.request_key }} />}
          {step.deployment_id && (
            <OwnerLink owner="scenario-to-cloud" path={"/#deployments/" + encodeURIComponent(step.deployment_id)} label="Open deployment" />
          )}
        </>
      )}
      {retired ? (
        <p>The staging server was retired. These checks describe the original release.</p>
      ) : (
        <CloudRecovery operation={op} disabled={disabled} check={() => run("recovery")} close={() => run("close")} />
      )}
      {step && (
        <>
          {step.managed_dns_state && (
            <Line label="Domain" state={step.managed_dns_state}>
              <p>{step.managed_dns_reason}</p>
            </Line>
          )}
          <Line label="Service health at release" state={step.verification_state}>
            {!direct && !stopped && step.reason && step.reason !== op.error && <p>{step.reason}</p>}
            {health?.tls_status && <p>TLS · {words(health.tls_status)}</p>}
            <small>
              {health?.observed_at || step.verification_attempted_at
                ? "Checked " + at(health?.observed_at ?? step.verification_attempted_at)
                : "No check time recorded"}
            </small>
          </Line>
          {observable && (
            <>
              <div className="rd-actions">
                <button className="b" disabled={disabled} onClick={() => run("observe")}>
                  Check service health
                </button>
                <small>Leaves the release and recovery record unchanged.</small>
              </div>
              {observing && <Waiting>Checking the deployed service…</Waiting>}
              {observationError && (
                <p className="rd-warning" role="alert">
                  <strong>Couldn’t confirm current service health.</strong>
                  {failureAdvice(observationError, "No new result. Check the connection and try again.")}
                </p>
              )}
              {observation?.operationId === op.operation_id &&
                observation.deploymentId === step.deployment_id && (
                  <Observation sample={observation} />
                )}
            </>
          )}
          {interrupted && (
            <div className="rd-actions">
              <button className="b" disabled={disabled} onClick={() => run("verify")}>
                {verificationLabel(op)}
              </button>
              <small>
                {hasSavedJourney(op)
                  ? "Reads the existing Test Genie receipt. A pass can finish publication only while the original approval is current."
                  : "Continues the saved checks without redeploying."}
              </small>
            </div>
          )}
          {(!retired || step.publication_closure) && <CloudClosure operation={op} disabled={disabled} close={() => run("close")} />}
          <Journey operation={op} />
          {!direct && <Journey operation={op} recovered />}
        </>
      )}
      <details>
        <summary>Operation details</summary>
        <Facts
          values={{
            Started: at(op.created_at),
            ...(op.completed_at && { Completed: at(op.completed_at) }),
            ...(step && { "Cloud stage": words(step.state) }),
            ...(health?.certificate_not_after && {
              "Certificate expires": at(health.certificate_not_after),
            }),
          }}
        />
        <Facts
          copy
          values={{
            Operation: op.operation_id,
            "Idempotency key": op.idempotency_key,
            ...(step && {
              Deployment: step.deployment_id,
              "Cloud operation": step.owner_operation_id,
              "Bundle at release": health?.observed_release_digest,
            }),
          }}
        />
      </details>
    </section>
  );
}
