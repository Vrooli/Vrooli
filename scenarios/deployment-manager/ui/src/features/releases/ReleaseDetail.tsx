import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Copy, Loader2, RefreshCw, ShieldCheck } from "lucide-react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { getRelease, getReleaseDossier, getReleaseOperation, prepareLeaseRenewalReview, reconcileCloudRecovery, resumeCloudVerification, type Release, type ReleaseHealth, type ReleaseOperation } from "../../lib/api";
import { getErrorMessage } from "../../lib/utils";
import { ExistingCloudUpdateReview } from "./ExistingCloudUpdateReview";
import { LPBSCandidatePreparation } from "./LPBSCandidatePreparation";

function CopyableValue({ label, value }: { label: string; value?: string }) {
  if (!value) return null;
  return (
    <div className="flex items-center gap-2 text-sm">
      <span className="text-slate-400">{label}:</span>
      <code className="break-all text-cyan-200">{value}</code>
      <Button
        aria-label={`Copy ${label}`}
        className="h-7 px-2"
        variant="ghost"
        onClick={() => void navigator.clipboard?.writeText(value)}
       size="lg" shape="pill">
        <Copy className="h-3.5 w-3.5" />
      </Button>
    </div>
  );
}

function IdentityCard({ release }: { release: Release }) {
  const candidate = release.candidate;
  const destination = release.destination_revision;
  const review = release.review_binding;
  return (
    <Card>
      <CardHeader>
        <CardTitle>Release identity</CardTitle>
        <CardDescription>Every execution and receipt below must resolve to these exact durable identities.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-2">
        <CopyableValue label="Release ID" value={release.id} />
        <CopyableValue label="Owner deployment" value={release.deployment_id} />
        <CopyableValue label="Candidate ID" value={release.candidate_id ?? candidate?.candidate_id} />
        <CopyableValue label="Destination revision" value={release.destination_revision_id ?? destination?.destination_revision_id} />
        <CopyableValue label="Review binding" value={review?.review_id ?? release.readiness_review_key} />
        <CopyableValue label="Artifact manifest" value={release.artifact_digest} />
        <div className="grid gap-2 pt-2 text-sm text-slate-300 md:grid-cols-3">
          <span>Source: <code>{candidate?.source_revision ?? release.git_commit_hash}</code></span>
          <span>Channel: <code>{destination?.channel ?? release.channel}</code></span>
          <span>Authorization epoch: <code>{review?.authorization_epoch ?? release.authorization_epoch ?? "unbound"}</code></span>
        </div>
      </CardContent>
    </Card>
  );
}

function CandidateCard({ release }: { release: Release }) {
  const candidate = release.candidate;
  if (!candidate) {
    return <Card><CardHeader><CardTitle>Candidate evidence</CardTitle></CardHeader><CardContent className="text-sm text-amber-200">Candidate identity is unavailable. The release cannot be treated as fully reviewable.</CardContent></Card>;
  }
  return (
    <Card>
      <CardHeader><CardTitle>Candidate evidence</CardTitle><CardDescription>Final signed artifacts and build inputs bound to this release.</CardDescription></CardHeader>
      <CardContent className="space-y-4">
        <div className="grid gap-2 text-sm text-slate-300 md:grid-cols-2">
          <span>Profile revision: <code>{candidate.profile_revision}</code></span>
          <span>Dependency lock: <code>{candidate.dependency_lock_digest}</code></span>
          <span>Policy digest: <code>{candidate.policy_digest}</code></span>
          <span>Artifacts: {candidate.artifacts.length}</span>
        </div>
        <div className="rounded border border-cyan-500/20 bg-cyan-500/5 p-3 text-sm">
          <p className="font-medium text-cyan-100">Operational ownership</p>
          <p className="mt-1 text-slate-400">These authorities are part of the reviewed candidate declaration.</p>
          <div className="mt-3 grid gap-2 text-slate-300 md:grid-cols-2">
            {[
              ["Support", candidate.capability_declaration?.support_owner],
              ["Incident", candidate.capability_declaration?.incident_owner],
              ["Customer contact", candidate.capability_declaration?.customer_contact],
              ["Release", candidate.capability_declaration?.release_authority],
              ["Rollback", candidate.capability_declaration?.rollback_authority],
              ["Degraded mode", candidate.capability_declaration?.degraded_mode_authority],
            ].map(([label, value]) => <span key={label}>{label}: <code>{value || "unavailable"}</code></span>)}
          </div>
        </div>
        <div className="space-y-2">
          {candidate.artifacts.map((artifact) => (
            <div className="rounded border border-white/10 bg-white/5 p-3 text-sm" key={artifact.target.id}>
              <div className="flex flex-wrap items-center justify-between gap-2"><span className="font-medium">{artifact.target.id}</span><Badge>{artifact.target.os} · {artifact.target.architecture} · {artifact.target.format}</Badge></div>
              <p className="mt-2 break-all text-slate-300">Bytes: <code>{artifact.digest}</code></p>
              <p className="break-all text-slate-400">Immutable ref: <code>{artifact.immutable_ref}</code></p>
              <p className="break-all text-slate-400">Signer: <code>{artifact.signer_ref}</code> · signature <code>{artifact.signature_digest}</code></p>
            </div>
          ))}
        </div>
      </CardContent>
    </Card>
  );
}

function JourneyVerificationCard({ operation, recovery = false }: { operation: ReleaseOperation; recovery?: boolean }) {
  const step = operation.cloud_step;
  const record = recovery ? step?.recovery_target_verification_receipt : step?.target_verification_receipt;
  const state = recovery ? step?.recovery_target_verification_state : step?.target_verification_state;
  const attemptedAt = recovery ? step?.recovery_target_verification_attempted_at : step?.target_verification_attempted_at;
  const reason = recovery ? step?.recovery_reason : step?.reason;
  if (!step || (!state && !record)) return null;
  const binding = record?.binding;
  const receipt = record?.receipt;
  const evidence = receipt?.produced_evidence_set;
  const displayedState = state || "not recorded";
  const artifacts = evidence?.artifacts ?? [];
  const label = recovery ? "Recovered target journey verification" : "Target journey verification";
  return (
    <section className={`mt-4 space-y-3 rounded border p-3 ${recovery ? "border-emerald-500/20 bg-emerald-500/5" : "border-cyan-500/20 bg-cyan-500/5"}`} aria-label={label}>
      <div className="flex flex-wrap items-center gap-2">
        <p className={`font-medium ${recovery ? "text-emerald-100" : "text-cyan-100"}`}>{recovery ? "Recovered release journey verification" : "Independent target journey verification"}</p>
        <Badge tone={displayedState === "passed" ? "success" : displayedState === "failed" ? "danger" : "warning"}>{displayedState}</Badge>
        {recovery && step.recovery_state && <span className="text-slate-300">Recovery: <code>{step.recovery_state}</code></span>}
        {receipt?.state && <span className="text-slate-300">Test Genie: <code>{receipt.state}</code></span>}
      </div>
      <p className="text-sm text-slate-400">{recovery ? "Fresh target evidence for the release S2C restored or repaired, stored separately from the failed candidate's journey receipt." : "Read-only HTTPS observation attached to this release operation, separate from the S2C health check."}</p>
      <div className="grid gap-2 break-all text-sm text-slate-300 md:grid-cols-2">
        <span>Deployment: <code>{binding?.deployment_id || step.deployment_id || "unavailable"}</code></span>
        <span>Target: <code>{binding?.target_key || "unavailable"}</code></span>
        <span>Origin: <code>{binding?.https_origin || "unavailable"}</code></span>
        <span>Observed at: <code>{attemptedAt ? new Date(attemptedAt).toLocaleString() : "unavailable"}</code></span>
        <span className="md:col-span-2">{recovery ? "Recovered S2C release" : "Expected S2C release"}: <code>{recovery ? step.recovery_release_digest || binding?.expected_s2c_release_digest || "unavailable" : binding?.expected_s2c_release_digest || "unavailable"}</code></span>
        <span className="md:col-span-2">Expected deployed bundle: <code>{binding?.expected_deployed_bundle_sha256 || "unavailable"}</code></span>
        {receipt?.receipt_id && <span>Test Genie receipt: <code>{receipt.receipt_id}</code></span>}
        {evidence?.run_id && <span>Evidence run: <code>{evidence.run_id}</code></span>}
        {evidence?.catalog_digest && <span className="md:col-span-2">Evidence catalog: <code>{evidence.catalog_digest}</code></span>}
      </div>
      {artifacts.length > 0 && <div className="space-y-2">
        <p className="text-sm font-medium text-slate-200">Retained {recovery ? "recovered " : ""}journey evidence</p>
        {artifacts.map((artifact) => <div className="rounded border border-white/10 bg-white/5 p-2 text-xs text-slate-300" key={artifact.artifact_id}>
          <p>{artifact.kind || "evidence"} · <code>{artifact.artifact_id || "unidentified"}</code> · {artifact.size_bytes ?? 0} bytes</p>
          {artifact.checksum && <p className="break-all text-slate-400">SHA-256: <code>{artifact.checksum}</code></p>}
        </div>)}
      </div>}
      {reason && <p className={`text-sm ${recovery ? "text-slate-300" : "text-amber-100"}`}>{reason}</p>}
    </section>
  );
}

function TargetVerificationCard({ operation }: { operation: ReleaseOperation }) {
  return <JourneyVerificationCard operation={operation} />;
}

function RecoveryTargetVerificationCard({ operation }: { operation: ReleaseOperation }) {
  return <JourneyVerificationCard operation={operation} recovery />;
}

function ReceiptCard({ release }: { release: Release }) {
  const publicationReceipts = release.publication_receipts ?? [];
  const updateReceipts = release.client_update_receipts ?? [];
  const recoveryReceipts = release.recovery_receipts ?? [];
  return (
    <Card>
      <CardHeader><CardTitle className="flex items-center gap-2"><ShieldCheck className="h-5 w-5" /> External effect receipts</CardTitle><CardDescription>Durable producer evidence is separate from the release status.</CardDescription></CardHeader>
      <CardContent className="space-y-3">
        {publicationReceipts.length === 0 && updateReceipts.length === 0 && recoveryReceipts.length === 0 && <p className="text-sm text-amber-200">No external effect receipt has been recorded.</p>}
        {publicationReceipts.map((receipt) => <div className="rounded border border-emerald-500/20 bg-emerald-500/5 p-3 text-sm" key={`${receipt.target_id}-${receipt.external_receipt}`}><div className="flex flex-wrap justify-between gap-2"><span>{receipt.target_id} · {receipt.producer}</span><Badge tone="success">{receipt.outcome}</Badge></div><p className="mt-1 break-all text-slate-300">Object: <code>{receipt.destination_object}</code></p><p className="break-all text-slate-400">Receipt: <code>{receipt.external_receipt}</code> · digest <code>{receipt.artifact_digest}</code></p></div>)}
        {updateReceipts.map((receipt) => <div className="rounded border border-cyan-500/20 bg-cyan-500/5 p-3 text-sm" key={`${receipt.target_id}-${receipt.external_receipt}`}><div className="flex flex-wrap justify-between gap-2"><span>{receipt.target_id} · installed client</span><Badge tone="success">{receipt.outcome}</Badge></div><p className="mt-1 break-all text-slate-300">Predecessor: <code>{receipt.predecessor_ref}</code> · successor <code>{receipt.successor_digest}</code></p><p className="break-all text-slate-400">Receipt: <code>{receipt.external_receipt}</code> · version {receipt.verified_version}</p></div>)}
        {recoveryReceipts.map((receipt) => <div className="rounded border border-amber-500/20 bg-amber-500/5 p-3 text-sm" key={receipt.external_receipt}><div className="flex flex-wrap justify-between gap-2"><span>{receipt.action} · owner recovery</span><Badge tone={receipt.health === "stopped" ? "success" : "warning"}>{receipt.outcome}</Badge></div><p className="mt-1 break-all text-slate-300">Deployment: <code>{receipt.deployment_id}</code> · health <code>{receipt.health}</code></p><p className="break-all text-slate-400">Receipt: <code>{receipt.external_receipt}</code> · observed {receipt.observed_at}</p></div>)}
      </CardContent>
    </Card>
  );
}

function HealthCard({ health, missingProof }: { health?: ReleaseHealth; missingProof: string[] }) {
  if (!health) {
    return <Card><CardHeader><CardTitle>Current release standing</CardTitle></CardHeader><CardContent className="text-sm text-amber-200">Canonical health is unavailable. Treat publication and client state as unverified until the dossier can be retrieved.</CardContent></Card>;
  }
  return (
    <Card aria-live="polite">
      <CardHeader><CardTitle>Current release standing</CardTitle><CardDescription>Health and blockers come from the canonical release dossier.</CardDescription></CardHeader>
      <CardContent className="space-y-3 text-sm">
        <div className="flex flex-wrap gap-2"><Badge tone={health.status === "healthy" ? "success" : health.status === "attention" ? "danger" : "warning"}>Health: {health.status}</Badge><Badge tone={health.publication_verified ? "success" : "warning"}>Public path: {health.publication_verified ? "verified" : "unverified"}</Badge><Badge tone={health.client_updates_healthy ? "success" : "warning"}>Clients: {health.client_updates_healthy ? "healthy" : "unverified"}</Badge></div>
        {health.recovery_standing && <p className="text-slate-300">Recovery standing: <code>{health.recovery_standing}</code></p>}
        <div className="grid gap-2 text-slate-300 md:grid-cols-2"><p>Supported recovery controls: <code>{health.supported_controls?.join(", ") || "none reported"}</code></p><p>Unavailable controls: <code>{health.unsupported_controls?.join(", ") || "none reported"}</code></p></div>
        {missingProof.length > 0 && <div><p className="font-medium text-amber-200">Missing proof</p><ul className="list-disc space-y-1 pl-5 text-amber-100">{missingProof.map((proof) => <li key={proof}>{proof}</li>)}</ul></div>}
        {health.alerts.length > 0 && <div className="space-y-2"><p className="font-medium text-red-200">Required attention</p>{health.alerts.map((alert) => <div className="rounded border border-red-500/20 bg-red-500/5 p-2" key={`${alert.code}-${alert.target ?? "release"}`}><p className="text-red-100">{alert.message}</p><p className="text-slate-300">Next action: {alert.next_action}</p></div>)}</div>}
        {missingProof.length === 0 && health.alerts.length === 0 && <p className="text-emerald-200">No current dossier blockers were reported.</p>}
      </CardContent>
    </Card>
  );
}

function OperationCard({ operation, onPrepareRenewal, preparing, renewalError }: { operation?: ReleaseOperation; onPrepareRenewal: () => void; preparing: boolean; renewalError?: string }) {
  if (!operation) return null;
  const terminal = ["completed", "failed", "ambiguous", "cancelled"].includes(operation.status.toLowerCase());
  return (
    <Card aria-live="polite">
      <CardHeader>
        <CardTitle>Release operation</CardTitle>
        <CardDescription>This durable operation can be revisited after a lost response or reconnect.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-2 text-sm text-slate-300">
        <div className="flex flex-wrap items-center gap-2">
          <Badge tone={operation.status === "completed" ? "success" : operation.status === "failed" || operation.status === "ambiguous" ? "danger" : "warning"}>{operation.status}</Badge>
          {operation.active_stage && <span>Current stage: <code>{operation.active_stage}</code></span>}
          {terminal && <span className="text-slate-400">Terminal standing recorded.</span>}
        </div>
        <div className="grid gap-2 md:grid-cols-2">
          <span>Operation: <code className="break-all">{operation.operation_id}</code></span>
          <span>Idempotency key: <code className="break-all">{operation.idempotency_key || "unavailable"}</code></span>
        </div>
        {operation.error && <p className="text-red-200">Required attention: {operation.error}</p>}
        <TargetVerificationCard operation={operation} />
        <RecoveryTargetVerificationCard operation={operation} />
        {operation.cloud_recovery_handoff && <section className="mt-4 space-y-3 rounded border border-amber-500/30 bg-amber-500/5 p-3" aria-label="Failed verification recovery handoff">
          <div><p className="font-medium text-amber-100">Failed verification recovery handoff</p><p className="mt-1 text-slate-300">Durable review for this exact operation. Preparing this handoff does not start recovery or change pipeline status.</p></div>
          <div className="grid gap-2 break-all md:grid-cols-2">
            <span>Handoff state: <Badge tone="warning">{operation.cloud_recovery_handoff.state}</Badge></span>
            <span>Failure type: <code>{operation.cloud_recovery_handoff.failure_kind || "unavailable"}</code></span>
            <span>Failed candidate: <code>{operation.cloud_recovery_handoff.candidate_id || "unavailable"}</code></span>
            {operation.cloud_recovery_handoff.evidence_run_id && <span>Failed journey run: <code>{operation.cloud_recovery_handoff.evidence_run_id}</code></span>}
            <span>Deployment target: <code>{operation.cloud_recovery_handoff.deployment_id || "unavailable"}</code></span>
            <span>Failed release: <code>{operation.cloud_recovery_handoff.current_release_digest || "unavailable"}</code></span>
            <span>Last-good release: <code>{operation.cloud_recovery_handoff.last_good_release_digest || "unavailable"}</code></span>
            <span>Verification: <code>{operation.cloud_recovery_handoff.verification_state}</code> · {operation.cloud_recovery_handoff.verification_reason || "no reason recorded"}</span>
            <span>Evidence freshness: <code>{operation.cloud_recovery_handoff.evidence_freshness}</code>{operation.cloud_recovery_handoff.evidence_observed_at ? ` · ${new Date(operation.cloud_recovery_handoff.evidence_observed_at).toLocaleString()}` : ""}</span>
            <span className="md:col-span-2">Evidence digest: <code>{operation.cloud_recovery_handoff.evidence_sha256 || "unavailable"}</code></span>
            <span className="md:col-span-2">Stable recovery key: <code>{operation.cloud_recovery_handoff.recovery_idempotency_key || "unavailable"}</code></span>
          </div>
          <p className="text-amber-100">{operation.cloud_recovery_handoff.next_action}</p>
          {operation.cloud_recovery_handoff.blocked_reason && <p className="text-slate-300">Blocked: {operation.cloud_recovery_handoff.blocked_reason}</p>}
        </section>}
        {operation.cloud_compute_manager_instance_id && <section className="mt-4 space-y-3 rounded border border-cyan-500/20 bg-cyan-500/5 p-3" aria-label="Lease renewal review">
          <div><p className="font-medium text-cyan-100">Lease renewal review</p><p className="mt-1 text-slate-300">Review is bound to this deployment operation and its Compute Manager instance. A review records a proposed 30-day term; it does not change the expiry.</p></div>
          {operation.cloud_lease_renewal_receipt ? <>
            <div className="grid gap-2 md:grid-cols-2"><span>Review status: <Badge tone="warning">{operation.cloud_lease_renewal_receipt.state}</Badge></span><span>Provider target: <code>{operation.cloud_lease_renewal_receipt.compute_manager_provider} · {operation.cloud_lease_renewal_receipt.compute_manager_provider_instance_id}</code></span><span>Current expiry: <code>{operation.cloud_lease_renewal_receipt.old_expires_at ? new Date(operation.cloud_lease_renewal_receipt.old_expires_at).toLocaleString() : "unavailable"}</code></span><span>Proposed expiry: <code>{operation.cloud_lease_renewal_receipt.requested_until ? new Date(operation.cloud_lease_renewal_receipt.requested_until).toLocaleString() : "unavailable"}</code></span></div>
            <p className="text-amber-100">{operation.cloud_lease_renewal_receipt.reason}</p>
            <p className="text-xs text-slate-400">No fresh incremental quote/cap or verified-human approval receipt is available. The original acquisition quote does not authorize this term.</p>
          </> : <><p className="text-sm text-amber-100">No renewal review is stored yet. Preparing it records the exact operation, target, current expiry and proposed term. Renewal cost is unavailable until Compute Manager supplies a fresh incremental quote and cap.</p><Button variant="outline" disabled={preparing} onClick={onPrepareRenewal} size="lg" shape="pill">{preparing ? "Preparing review…" : "Prepare renewal review"}</Button></>}
          {renewalError && <p role="alert" className="text-red-200">{renewalError}</p>}
        </section>}
        <p className="text-xs text-slate-400">The page is bound to this operation identity; refresh or reconnect does not create a second execution.</p>
      </CardContent>
    </Card>
  );
}

export function ReleaseDetail() {
  const { id } = useParams<{ id: string }>();
  const [searchParams] = useSearchParams();
  const queryClient = useQueryClient();
  const query = useQuery({ queryKey: ["release", id], queryFn: () => getRelease(id ?? ""), enabled: Boolean(id) });
  const dossierQuery = useQuery({ queryKey: ["release-dossier", id], queryFn: () => getReleaseDossier(id ?? ""), enabled: Boolean(id) });
  const operationId = searchParams.get("operation_id") ?? query.data?.operation_id ?? "";
  const operationQuery = useQuery({ queryKey: ["release-operation", operationId], queryFn: () => getReleaseOperation(operationId), enabled: Boolean(operationId) });
  const renewalReview = useMutation({ mutationFn: () => prepareLeaseRenewalReview(operationId), onSuccess: (operation) => queryClient.setQueryData(["release-operation", operationId], operation) });
  const refreshStanding = () => Promise.all([
    queryClient.invalidateQueries({ queryKey: ["release-operation", operationId] }),
    queryClient.invalidateQueries({ queryKey: ["release-dossier", id] }),
    queryClient.invalidateQueries({ queryKey: ["release", id] }),
  ]);
  const verifyCloud = useMutation({ mutationFn: () => resumeCloudVerification(operationId), onSuccess: async (operation) => { queryClient.setQueryData(["release-operation", operationId], operation); await refreshStanding(); } });
  const reconcileRecovery = useMutation({ mutationFn: () => reconcileCloudRecovery(operationId), onSuccess: async (operation) => { queryClient.setQueryData(["release-operation", operationId], operation); await refreshStanding(); } });
  if (query.isLoading) return <Loader2 className="h-8 w-8 animate-spin text-cyan-400" />;
  if (query.error) return <p className="rounded border border-red-500/30 bg-red-500/10 p-3 text-red-200">{getErrorMessage(query.error)}</p>;
  const release = query.data;
  if (!release) return <p className="text-slate-400">Release record was not returned.</p>;
  const operationMatchesRelease = Boolean(operationQuery.data && operationQuery.data.release_id === release.id);
  const operationIdentityMismatch = Boolean(operationId && operationQuery.data && !operationMatchesRelease);
  return (
    <div className="space-y-6" data-testid="release-detail">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div><Link className="inline-flex items-center gap-1 text-sm text-cyan-300 hover:text-cyan-200" to="/releases"><ArrowLeft className="h-4 w-4" /> All releases</Link><h1 className="mt-3 text-3xl font-bold">{release.release_version} · {release.channel}</h1><p className="mt-1 text-slate-400">Candidate workspace for the exact release execution.</p></div>
        <Badge tone={release.status === "published" ? "success" : release.status === "failed" || release.status === "verify_failed" ? "danger" : "warning"}>{release.status}</Badge>
      </div>
      <IdentityCard release={release} />
      <CandidateCard release={release} />
      <ExistingCloudUpdateReview release={release} />
      <LPBSCandidatePreparation release={release} />
      <OperationCard operation={operationMatchesRelease ? operationQuery.data : undefined} onPrepareRenewal={() => renewalReview.mutate()} preparing={renewalReview.isPending} renewalError={renewalReview.error ? getErrorMessage(renewalReview.error) : undefined} />
      {operationIdentityMismatch && <p role="alert" className="rounded border border-red-500/30 bg-red-500/10 p-3 text-red-200">The requested operation belongs to a different release. Reconnect actions are disabled until the release and operation identities match.</p>}
      {operationMatchesRelease && <Card aria-live="polite"><CardHeader><CardTitle>Reconnect and verify</CardTitle><CardDescription>These actions use the durable operation ID shown above. They read owner standing and never start a deployment or recovery.</CardDescription></CardHeader><CardContent className="space-y-3"><div className="flex flex-wrap gap-2"><Button variant="outline" disabled={operationQuery.isFetching || verifyCloud.isPending} onClick={() => void refreshStanding()} size="lg" shape="pill"><RefreshCw className="mr-2 h-4 w-4" />{operationQuery.isFetching ? "Refreshing…" : "Refresh standing"}</Button><Button variant="outline" disabled={verifyCloud.isPending} onClick={() => verifyCloud.mutate()} size="lg" shape="pill">{verifyCloud.isPending ? "Verifying…" : "Resume read-only cloud verification"}</Button>{operationQuery.data?.cloud_recovery_handoff && <Button variant="outline" disabled={reconcileRecovery.isPending} onClick={() => reconcileRecovery.mutate()} size="lg" shape="pill">{reconcileRecovery.isPending ? "Reconciling…" : "Reconcile owner recovery"}</Button>}</div><p className="text-xs text-slate-400">Recovery execution remains a separate human decision in Scenario-to-Cloud.</p>{verifyCloud.error && <p role="alert" className="text-red-200">Verification: {getErrorMessage(verifyCloud.error)}</p>}{reconcileRecovery.error && <p role="alert" className="text-red-200">Recovery readback: {getErrorMessage(reconcileRecovery.error)}</p>}</CardContent></Card>}
      {operationQuery.error && <p role="alert" className="rounded border border-red-500/30 bg-red-500/10 p-3 text-red-200">Operation standing unavailable: {getErrorMessage(operationQuery.error)}</p>}
      <HealthCard health={dossierQuery.data?.health} missingProof={dossierQuery.data?.missing_proof ?? []} />
      <Card><CardHeader><CardTitle>Destination and review</CardTitle></CardHeader><CardContent className="grid gap-2 text-sm text-slate-300 md:grid-cols-2"><span>Destination kind: <code>{release.destination_revision?.kind ?? "unavailable"}</code></span><span>Destination: <code>{release.destination_revision?.destination_id ?? "unavailable"}</code></span><span>Review channel: <code>{release.review_binding?.channel ?? release.channel}</code></span><span>Targets: <code>{release.review_binding?.targets?.join(", ") ?? release.platforms?.map((platform) => platform.platform).join(", ") ?? "unavailable"}</code></span><span className="break-all">Evidence digest: <code>{release.review_binding?.evidence_set_digest ?? "unavailable"}</code></span><span className="break-all">Configuration digest: <code>{release.destination_revision?.configuration_digest ?? "unavailable"}</code></span></CardContent></Card>
      <ReceiptCard release={release} />
      <Card><CardHeader><CardTitle>Platform execution</CardTitle><CardDescription>Connection, publication, and verification are shown per target.</CardDescription></CardHeader><CardContent className="space-y-2">{release.platforms?.map((platform) => <div className="flex flex-wrap items-center justify-between gap-2 rounded border border-white/10 bg-white/5 px-3 py-2 text-sm" key={platform.platform}><span>{platform.platform}</span><Badge tone={platform.status === "published" ? "success" : platform.status === "failed" || platform.status === "verify_failed" ? "danger" : "warning"}>{platform.status}</Badge>{platform.error && <span className="text-red-200">{platform.error}</span>}</div>) ?? <p className="text-sm text-slate-400">No platform execution rows.</p>}</CardContent></Card>
    </div>
  );
}
