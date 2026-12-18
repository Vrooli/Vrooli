import { useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { readinessApi } from "../../api/readiness";
import { buildCloudCandidateRelease, createCandidateIntent, getCandidatePreparationContext, getCandidateQualification, listCloudCandidateReleases, startCandidateQualification } from "../../lib/api";
import type { CandidateIntentCreateResponse, CandidateQualificationReceipt, Release } from "../../lib/api";
import { getErrorMessage } from "../../lib/utils";
import { clearCandidatePreparationLink, clearCandidatePreparationLinkFromSearchParams, writeCandidatePreparationLink, writeCandidatePreparationLinkToSearchParams } from "./candidatePreparationLink";

const rawReleaseDigest = /^[0-9a-f]{64}$/;
const terminalReceipt = (receipt?: CandidateQualificationReceipt) => Boolean(receipt && ["RECEIPT_STATE_SUCCEEDED", "RECEIPT_STATE_FAILED", "RECEIPT_STATE_DEGRADED", "RECEIPT_STATE_CANCELLED", "RECEIPT_STATE_SUPERSEDED"].includes(receipt.state));
const structText = (fields: Record<string, unknown>, key: string) => {
  const field = fields[key];
  return typeof field === "string" ? field : field == null ? "" : JSON.stringify(field);
};

export function LPBSCandidatePreparation({ release }: { release: Release }) {
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const [sourceCommit, setSourceCommit] = useState(release.candidate?.source_revision ?? release.git_commit_hash);
  const [sourceDigest, setSourceDigest] = useState("");
  const [confirmedDestination, setConfirmedDestination] = useState(false);
  const resultStorageKey = `lpbs-candidate-preparation:${release.id}`;
  const receiptStorageKey = `lpbs-candidate-qualification:${release.id}`;
  const [result, setResult] = useState<CandidateIntentCreateResponse | null>(() => {
    try { return JSON.parse(sessionStorage.getItem(resultStorageKey) ?? "null") as CandidateIntentCreateResponse | null; } catch { return null; }
  });
  const [receiptId, setReceiptId] = useState(() => sessionStorage.getItem(receiptStorageKey) ?? "");
  const [review, setReview] = useState<Awaited<ReturnType<typeof readinessApi.prepareReview>> | null>(null);
  const resetCandidate = () => {
    setResult(null);
    setReceiptId("");
    setReview(null);
    sessionStorage.removeItem(resultStorageKey);
    sessionStorage.removeItem(receiptStorageKey);
    clearCandidatePreparationLink(release.profile_id);
    setSearchParams((current) => clearCandidatePreparationLinkFromSearchParams(new URLSearchParams(current)), { replace: true });
  };
  useEffect(() => {
    if (result) sessionStorage.setItem(resultStorageKey, JSON.stringify(result));
  }, [result, resultStorageKey]);
  useEffect(() => {
    if (receiptId) sessionStorage.setItem(receiptStorageKey, receiptId);
  }, [receiptId, receiptStorageKey]);
  useEffect(() => {
    const candidateId = result?.candidate?.candidate_id;
    const intentId = result?.candidate_intent?.candidate_intent_id;
    const artifactManifest = result?.candidate?.artifact_manifest_digest;
    if (candidateId && intentId && artifactManifest && receiptId) {
      const link = { candidate_id: candidateId, candidate_intent_id: intentId, artifact_manifest_digest: artifactManifest, receipt_id: receiptId };
      writeCandidatePreparationLink(release.profile_id, link);
      const current = new URLSearchParams(searchParams);
      const hadReview = current.has("readiness_review_key");
      writeCandidatePreparationLinkToSearchParams(current, link);
      if (hadReview || current.toString() !== searchParams.toString()) setSearchParams(current, { replace: true });
    }
  }, [release.profile_id, result, receiptId, searchParams, setSearchParams]);
  const candidate = release.candidate;
  const destination = release.destination_revision;
  const context = useQuery({
    queryKey: ["candidate-preparation-context", release.profile_id],
    queryFn: () => getCandidatePreparationContext(release.profile_id),
    enabled: Boolean(release.profile_id),
  });
  const sources = useQuery({
    queryKey: ["cloud-candidate-releases", sourceCommit],
    queryFn: () => listCloudCandidateReleases(sourceCommit),
    enabled: Boolean(sourceCommit),
  });
  const exactSources = sources.data?.source_dirty === false && sources.data.source_commit === sourceCommit
    ? sources.data.candidates.filter((item) => item.complete && item.source_commit === sourceCommit && rawReleaseDigest.test(item.release_digest))
    : [];
  const destinationRevisionId = release.destination_revision_id ?? destination?.destination_revision_id ?? "";
  const authorizationEpoch = release.authorization_epoch ?? release.review_binding?.authorization_epoch ?? 0;
  const targets = candidate?.artifacts.map((artifact) => artifact.target) ?? [];
  const supportedTarget = targets.length === 1 && targets[0]?.id === "linux-x64" && targets[0]?.platform === "linux" && targets[0]?.os === "linux" && targets[0]?.architecture === "x64" && targets[0]?.format === "appimage";
  const capabilityDeclaration = candidate?.capability_declaration;
  const buildSource = useMutation({
    mutationFn: async () => {
      if (!context.data?.scenario || !sourceCommit || !supportedTarget || targets[0]?.platform !== "linux" || targets[0]?.architecture !== "x64") {
        throw new Error("An exact source commit, current DM scenario, and supported linux-x64 target are required to ask S2C to build a pinned source release");
      }
      const built = await buildCloudCandidateRelease(sourceCommit, context.data.scenario, "linux", "amd64");
      if (!built.complete || built.source_commit !== sourceCommit || built.goos !== "linux" || built.goarch !== "amd64" || !rawReleaseDigest.test(built.release_digest)) {
        throw new Error("S2C returned a source release that does not match the exact requested commit and linux-x64 build identity");
      }
      return built;
    },
    onSuccess: async (source) => {
      setSourceDigest(source.release_digest);
      await queryClient.invalidateQueries({ queryKey: ["cloud-candidate-releases", sourceCommit] });
    },
  });
  const prepare = useMutation({
    mutationFn: async () => {
      if (!candidate || !context.data || !destination || !destinationRevisionId || !authorizationEpoch || !supportedTarget || !capabilityDeclaration) {
        throw new Error("The current profile, finalized candidate, immutable destination revision, epoch, persisted capability declaration, and single supported linux-x64 AppImage target are required");
      }
      if (!confirmedDestination) throw new Error("Confirm the inherited destination revision and authorization epoch before building");
      if (!exactSources.some((item) => item.release_digest === sourceDigest)) throw new Error("Select a complete clean S2C release for this exact source commit");
      return createCandidateIntent({
        scenario: context.data.scenario,
        profileId: release.profile_id,
        candidateCommit: sourceCommit,
        profileRevision: context.data.profile_revision,
        expectedLinuxSignerRef: context.data.linux_signer_ref,
        policyDigest: context.data.policy_digest,
        capabilityDeclaration: candidate.capability_declaration,
        targets,
        channel: destination.channel,
        policyVersion: context.data.policy_version,
        destinationRevisionId,
        authorizationEpoch: BigInt(authorizationEpoch),
        sourceReleaseDigest: sourceDigest,
      });
    },
    onSuccess: setResult,
  });
  const qualification = useMutation({
    mutationFn: async () => {
      const candidateId = result?.candidate?.candidate_id;
      const intentId = result?.candidate_intent?.candidate_intent_id;
      if (!candidateId || !intentId) throw new Error("Finalized candidate and immutable intent are required before qualification");
      return startCandidateQualification(candidateId, intentId);
    },
    onSuccess: (response) => {
      const id = response.receipt?.receipt_id ?? "";
      if (id) setReceiptId(id);
    },
  });
  const receiptQuery = useQuery({
    queryKey: ["lpbs-candidate-qualification", receiptId],
    queryFn: () => getCandidateQualification(receiptId),
    enabled: Boolean(receiptId),
    refetchInterval: (query) => terminalReceipt(query.state.data?.receipt) ? false : 3000,
  });
  const prepareReadiness = useMutation({
    mutationFn: () => {
      if (!terminalReceipt(receiptQuery.data?.receipt)) throw new Error("Test Genie must reach a terminal receipt before readiness can be prepared");
      if (!result?.candidate || !destination || !context.data) throw new Error("Exact candidate, current policy, and destination are required");
      return readinessApi.prepareReview({
        scenario: context.data.scenario,
        profileId: release.profile_id,
        candidateCommit: sourceCommit,
        artifactDigest: result.candidate.artifact_manifest_digest ?? "",
        targets: targets.map((target) => target.id),
        channel: destination.channel,
        policyVersion: context.data.policy_version,
        deliverable: "desktop_release",
        trigger: "operator_review",
        candidateId: result.candidate.candidate_id,
        destinationRevisionId,
        authorizationEpoch: BigInt(authorizationEpoch),
      });
    },
    onSuccess: setReview,
  });

  const isCloudDestination = destination?.kind.toLowerCase() === "cloud";
  if (!isCloudDestination && destination?.kind.toLowerCase() !== "lpbs" && destination?.kind.toLowerCase() !== "lpbs-channel") return null;
  return <Card aria-label="Candidate preparation and journey evidence">
    <CardHeader>
      <CardTitle>Prepare signed candidate and journey evidence</CardTitle>
      <CardDescription>Build a new signed candidate from a clean, immutable S2C source release. This release supplies the typed target and immutable destination revision and authorization epoch.</CardDescription>
    </CardHeader>
    <CardContent className="space-y-4">
      {context.isLoading && <p className="text-sm text-slate-400">Loading current profile, readiness policy, and signing identity from Deployment Manager…</p>}
      {context.error && <p role="alert" className="text-amber-200">Current candidate preparation context is unavailable: {getErrorMessage(context.error)}</p>}
      {sources.isLoading && <p className="text-sm text-slate-400">Loading S2C source releases for commit <code>{sourceCommit}</code>…</p>}
      {sources.error && <p role="alert" className="text-amber-200">S2C source releases are unavailable: {getErrorMessage(sources.error)}</p>}
      {sources.data?.source_dirty && <p role="alert" className="text-amber-200">S2C reports a dirty source tree. Candidate materialization is disabled.</p>}
      {candidate && !supportedTarget && <p role="alert" className="text-amber-200">Test Genie qualification currently supports one exact desktop target: linux-x64 AppImage. This candidate has a different target set.</p>}
      {candidate && !capabilityDeclaration && <p role="alert" className="text-amber-200">This Deployment Manager release has no persisted capability declaration to carry into the new candidate.</p>}
      <div className="grid gap-3 text-sm md:grid-cols-2">
        <div><span className="text-slate-400">Source commit</span><p className="break-all"><code>{sourceCommit}</code></p></div>
        <div><span className="text-slate-400">Current profile revision</span><p><code>{context.data?.profile_revision ?? "unavailable"}</code></p></div>
        <div><span className="text-slate-400">Current readiness policy</span><p><code>{context.data?.policy_version ?? "?"} · {context.data?.policy_digest ?? "unavailable"}</code></p></div>
        <div><span className="text-slate-400">Current signing identity</span><p><code>{context.data?.linux_signer_ref ?? "unavailable"}</code></p></div>
      </div>
      <label className="block space-y-1 text-sm">Candidate source commit
        <input className="w-full rounded border border-white/15 bg-slate-950 p-2 font-mono" value={sourceCommit} onChange={(event) => { resetCandidate(); setSourceCommit(event.target.value.trim()); setSourceDigest(""); }} aria-label="Candidate source commit" />
      </label>
      <label className="block space-y-1 text-sm">Exact clean S2C release
        <select className="w-full rounded border border-white/15 bg-slate-950 p-2" value={sourceDigest} onChange={(event) => { resetCandidate(); setSourceDigest(event.target.value); }}>
          <option value="">Select a complete source release for {sourceCommit}</option>
          {exactSources.map((item) => <option key={item.release_digest} value={item.release_digest}>{item.release_digest} · {item.built_at}</option>)}
        </select>
      </label>
      {!sources.isLoading && !sources.error && !exactSources.length && <p role="alert" className="text-amber-200">No complete clean S2C source release matches this exact commit.</p>}
      {!sources.isLoading && !sources.error && !exactSources.length && <Button disabled={buildSource.isPending || !context.data?.scenario || !sourceCommit || !supportedTarget} onClick={() => buildSource.mutate()} variant="secondary" size="lg" shape="pill">{buildSource.isPending ? "Building pinned S2C source release…" : "Build exact S2C source release"}</Button>}
      {buildSource.error && <p role="alert" className="text-red-200">S2C source release build failed: {getErrorMessage(buildSource.error)}</p>}
      <label className="flex gap-2 text-sm text-slate-200">
        <input type="checkbox" checked={confirmedDestination} onChange={(event) => { resetCandidate(); setConfirmedDestination(event.target.checked); }} />
        <span>Use immutable {isCloudDestination ? "cloud" : "LPBS"} destination <code>{destinationRevisionId || "unavailable"}</code> on channel <code>{destination.channel}</code> with the release&apos;s bound authorization epoch <code>{authorizationEpoch || "unavailable"}</code>. I confirm this inherited binding is still the intended destination.</span>
      </label>
      <Button disabled={prepare.isPending || !context.data || !sourceDigest || !exactSources.some((item) => item.release_digest === sourceDigest) || !confirmedDestination || !candidate || !supportedTarget || !capabilityDeclaration || !destinationRevisionId || !authorizationEpoch} onClick={() => { resetCandidate(); prepare.mutate(); }} variant="primary" size="lg" shape="pill">
        {prepare.isPending ? "Building and registering candidate…" : "Build exact candidate"}
      </Button>
      {prepare.error && <p role="alert" className="text-red-200">{getErrorMessage(prepare.error)}</p>}
      {result?.candidate && <section aria-label="Finalized candidate" className="space-y-2 rounded border border-cyan-500/30 bg-cyan-500/5 p-4 text-sm">
        <h3 className="font-semibold text-cyan-100">Finalized candidate</h3>
        <p>Candidate: <code className="break-all">{result.candidate.candidate_id}</code></p>
        <p>Artifact manifest: <code className="break-all">{result.candidate.artifact_manifest_digest}</code></p>
        <p>Source release: <code className="break-all">{sourceDigest}</code></p>
        <p>Source commit: <code className="break-all">{result.candidate.candidate.source_revision}</code></p>
        <p>Profile revision: <code className="break-all">{result.candidate.candidate.profile_revision}</code></p>
        <p>Dependency lock: <code className="break-all">{result.candidate.candidate.dependency_lock_digest}</code></p>
        <p>Policy digest: <code className="break-all">{result.candidate.candidate.policy_digest}</code></p>
        <p>Source-derived build inputs: <code className="break-all">{JSON.stringify(result.candidate.candidate.build_inputs ?? {})}</code></p>
        {result.candidate.candidate.artifacts.map((artifact) => <p key={artifact.target.id}>Artifact {artifact.target.id}: <code className="break-all">{artifact.digest}</code> · signature <code className="break-all">{artifact.signature_digest}</code> · signer <code>{artifact.signer_ref}</code></p>)}
        <p>Intent: <code className="break-all">{result.candidate_intent?.candidate_intent_id}</code></p>
        <div className="space-y-2 pt-2">
          <Button disabled={qualification.isPending} onClick={() => qualification.mutate()} variant="secondary" size="lg" shape="pill">{qualification.isPending ? "Starting or reattaching Test Genie…" : receiptId ? "Reattach Test Genie qualification" : "Run Test Genie customer journey qualification"}</Button>
          {qualification.error && <p role="alert" className="text-red-200">{getErrorMessage(qualification.error)}</p>}
          {receiptId && <div aria-label="Test Genie qualification receipt" className="rounded border border-white/10 p-3">
            <p>Test Genie receipt: <code className="break-all">{receiptId}</code></p>
            {receiptQuery.isLoading && <p className="text-slate-400">Reading the durable Test Genie receipt…</p>}
            {receiptQuery.error && <p role="alert" className="text-amber-200">Qualification receipt could not be read: {getErrorMessage(receiptQuery.error)}</p>}
            {receiptQuery.data?.receipt && <><p>Journey qualification: <code>{receiptQuery.data.receipt.state}</code> · revision {receiptQuery.data.receipt.revision}</p><p className="text-slate-300">{receiptQuery.data.receipt.detail}</p></>}
          </div>}
          {!isCloudDestination && terminalReceipt(receiptQuery.data?.receipt) && <Button disabled={prepareReadiness.isPending} onClick={() => prepareReadiness.mutate()} variant="primary" size="lg" shape="pill">{prepareReadiness.isPending ? "Preparing readiness review…" : "Prepare readiness review from this candidate"}</Button>}
          {isCloudDestination && <p className="text-sm text-cyan-100">The cloud update panel below uses this exact candidate, intent, and Test Genie receipt.</p>}
          {prepareReadiness.error && <p role="alert" className="text-red-200">{getErrorMessage(prepareReadiness.error)}</p>}
          {review && <div aria-label="Prepared LPBS readiness review" className="rounded border border-cyan-500/20 p-3">
            <p className="font-medium text-cyan-100">Readiness review · {review.status}</p>
            <p>Review key: <code className="break-all">{review.reviewKey}</code></p>
            <p>Identity: <code className="break-all">{review.identity?.candidateId} · {review.identity?.artifactDigest}</code></p>
            {review.findings.map((finding, index) => {
              const criterion = structText(finding, "criterion_id") || structText(finding, "item_id") || `finding-${index + 1}`;
              const status = structText(finding, "status");
              return <p key={criterion} className={status === "passed" ? "text-emerald-200" : "text-amber-200"}>{criterion}: {status} · {structText(finding, "detail")}</p>;
            })}
            <p className="mt-2 text-amber-200">This is the computed candidate readiness decision. Release approval remains a separate human decision.</p>
          </div>}
        </div>
      </section>}
    </CardContent>
  </Card>;
}
