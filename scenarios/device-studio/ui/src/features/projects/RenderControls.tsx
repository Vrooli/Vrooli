import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Form as RclForm } from "@vrooli/react-component-library/Form/1";
import { createFormStore, useFormStore } from "@vrooli/react-component-library/FormStore/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { useEffect, useMemo, useRef, useState } from "react";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { create } from "@bufbuild/protobuf";
import { PresentationAppearance, PresentationKind, ReadabilityProofSchema, ReadabilityVerdict, RenderJobStatus, RenderMode, RenderOutputProfile, type ReadabilityProof, type RenderJob, type RenderOutput, type ShotRevision, type VideoSampleBinding } from "@vrooli/proto-types/device-studio/v1/shots/shots_pb";
import { rendersClient, getRenderOutputContent, getVideoSampleBinding, isRenderActive, isRenderCancellable, renderOutputContentURL, verifyRenderOutputContent } from "../../api/renders";
import { shotsClient } from "../../api/shots";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";

type Props = {
  projectId: string;
  shotId: string;
  revision?: ShotRevision;
  historical: boolean;
  hasUnsavedChanges: boolean;
  showOutput: boolean;
  onShowOutputChange: (show: boolean) => void;
  onFinalOutputChange?: (output?: FinalRenderOutput) => void;
  onAcceptVideoSample?: (binding: VideoSampleBinding) => Promise<void> | void;
  onDeclareReadabilityProof?: (proof: ReadabilityProof) => Promise<void>;
};

export type FinalRenderOutput = { url: string; renderId: string; revision: bigint; metadata: RenderOutput; isVideo: boolean; isSample: boolean };
type ReadabilityDraft = { regionName: string; requiredContent: string; criteria: string; regionX: string; regionY: string; regionWidth: string; regionHeight: string; minimumOutputWidth: string; minimumOutputHeight: string; minimumRegionWidth: string; minimumRegionHeight: string; proofStartMs: string; proofEndMs: string };

function retryKey(projectId: string, shotId: string, revision: bigint, mode: RenderMode): string {
  const suffix = mode === RenderMode.STILL ? "" : `:${mode}`;
  const slot = `device-studio:render:${projectId}:${shotId}:${revision}${suffix}`;
  try {
    const existing = globalThis.sessionStorage.getItem(slot);
    if (existing) return existing;
    const runtimeCrypto = Reflect.get(globalThis, "crypto") as { randomUUID?: () => string } | undefined;
    const random = runtimeCrypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`;
    globalThis.sessionStorage.setItem(slot, random);
    return random;
  } catch {
    return `${projectId}:${shotId}:${revision}`;
  }
}

function clearRetryKey(projectId: string, shotId: string, revision: bigint, mode: RenderMode) {
  const suffix = mode === RenderMode.STILL ? "" : `:${mode}`;
  try { globalThis.sessionStorage.removeItem(`device-studio:render:${projectId}:${shotId}:${revision}${suffix}`); } catch { /* Storage can be disabled. */ }
}

function RenderReadFailure({ message, disabled, onRetry }: { message: string; disabled: boolean; onRetry: () => void }) {
  const { t } = useTranslation();
  return <div role="alert"><p>{message}</p><Button type="button" variant="outline" disabled={disabled} onClick={onRetry}>{t(strings.media.retry)}</Button></div>;
}

type StatusKey = typeof strings.shot.renderQueued | typeof strings.shot.renderObserved | typeof strings.shot.renderReconcile | typeof strings.shot.renderCancelRequested | typeof strings.shot.renderSucceeded | typeof strings.shot.renderFailed | typeof strings.shot.renderCancelled | typeof strings.shot.renderUnknown;

function statusLabel(status: RenderJobStatus, t: (key: StatusKey) => string): string {
  const labels: Partial<Record<RenderJobStatus, string>> = {
    [RenderJobStatus.QUEUED]: t(strings.shot.renderQueued),
    [RenderJobStatus.OBSERVED]: t(strings.shot.renderObserved),
    [RenderJobStatus.NEEDS_RECONCILIATION]: t(strings.shot.renderReconcile),
    [RenderJobStatus.CANCEL_REQUESTED]: t(strings.shot.renderCancelRequested),
    [RenderJobStatus.SUCCEEDED]: t(strings.shot.renderSucceeded),
    [RenderJobStatus.FAILED]: t(strings.shot.renderFailed),
    [RenderJobStatus.CANCELLED]: t(strings.shot.renderCancelled),
  };
  return labels[status] ?? t(strings.shot.renderUnknown);
}

export function RenderControls({ projectId, shotId, revision, historical, hasUnsavedChanges, showOutput, onShowOutputChange, onFinalOutputChange, onAcceptVideoSample, onDeclareReadabilityProof }: Props) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [selectedJobId, setSelectedJobId] = useState("");
  const [submittedJob, setSubmittedJob] = useState<RenderJob>();
  const [pendingPhysicalPreviewId, setPendingPhysicalPreviewId] = useState("");
  const [outputUrlState, setOutputUrlState] = useState<{ key: string; url: string }>();
  const [viewedSampleIds, setViewedSampleIds] = useState<string[]>([]);
  const [acceptError, setAcceptError] = useState("");
  const [outputLinkError, setOutputLinkError] = useState("");
  const [proofEditorOpen, setProofEditorOpen] = useState(false);
  const [proofError, setProofError] = useState("");
  const [reviewNote, setReviewNote] = useState("");
  const [attestedOutputIdentity, setAttestedOutputIdentity] = useState("");
  const snapshot = revision?.snapshot;
  const videoProofMode = Boolean(snapshot?.videoTiming || snapshot?.physicalBinding?.motionOutput);
  const readabilityProof = snapshot?.readabilityProof;
  const proofStore = useMemo(() => createFormStore<ReadabilityDraft>({ initialValues: {
    regionName: "Required screen text", requiredContent: "The named headline and primary value",
    criteria: "Every required character is distinguishable at the delivered image size.",
    regionX: "0.05", regionY: "0.1", regionWidth: "0.9", regionHeight: "0.25",
    minimumOutputWidth: "800", minimumOutputHeight: "800", minimumRegionWidth: "400", minimumRegionHeight: "80",
    proofStartMs: "0", proofEndMs: "5000",
  } }), []);
  const proofFields = {
    regionName: useFormStore(proofStore, "regionName"), requiredContent: useFormStore(proofStore, "requiredContent"),
    criteria: useFormStore(proofStore, "criteria"), regionX: useFormStore(proofStore, "regionX"),
    regionY: useFormStore(proofStore, "regionY"), regionWidth: useFormStore(proofStore, "regionWidth"),
    regionHeight: useFormStore(proofStore, "regionHeight"), minimumOutputWidth: useFormStore(proofStore, "minimumOutputWidth"),
    minimumOutputHeight: useFormStore(proofStore, "minimumOutputHeight"), minimumRegionWidth: useFormStore(proofStore, "minimumRegionWidth"),
    minimumRegionHeight: useFormStore(proofStore, "minimumRegionHeight"), proofStartMs: useFormStore(proofStore, "proofStartMs"),
    proofEndMs: useFormStore(proofStore, "proofEndMs"),
  };

  const jobs = useInfiniteQuery({
    queryKey: ["renders", projectId],
    initialPageParam: "",
    queryFn: ({ pageParam }) => rendersClient.listRenders({ projectId, pageSize: 50, pageToken: pageParam }),
    getNextPageParam: (page) => page.nextPageToken || undefined,
    refetchInterval: (query) => {
      const currentRevision = revision?.revision;
      const canFollowPreview = Boolean(currentRevision && !historical && !hasUnsavedChanges);
      const listedPreview = query.state.data?.pages.flatMap((page) => page.jobs).find((job) => job.id === pendingPhysicalPreviewId);
      const pendingPreview = listedPreview ?? (submittedJob?.id === pendingPhysicalPreviewId ? submittedJob : undefined);
      const previewActive = canFollowPreview && pendingPreview?.shotId === shotId && pendingPreview.shotRevision === currentRevision && pendingPreview.renderMode === RenderMode.PHYSICAL_PREVIEW_PNG && isRenderActive(pendingPreview.status);
      if (previewActive) return 250;
      return query.state.data?.pages.some((page) => page.jobs.some((job) => isRenderActive(job.status))) ? 2000 : false;
    },
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: true,
  });

  const submit = useMutation({
    mutationFn: async (input: { projectId: string; shotId: string; revision: bigint; idempotencyKey: string; mode: RenderMode; profile: RenderOutputProfile }) => {
      return rendersClient.submitRender({
        projectId: input.projectId, shotId: input.shotId, revision: input.revision,
        idempotencyKey: input.idempotencyKey,
        outputProfile: input.profile, renderMode: input.mode, sampleOutputIndex: 0,
      });
    },
    onSuccess: ({ job }, input) => {
      if (!job) return;
      clearRetryKey(input.projectId, input.shotId, input.revision, input.mode);
      if (input.projectId === projectId && input.shotId === shotId && input.revision === revision?.revision) {
        setSubmittedJob(job);
        setSelectedJobId(job.id);
        setPendingPhysicalPreviewId(input.mode === RenderMode.PHYSICAL_PREVIEW_PNG ? job.id : "");
        onShowOutputChange(false);
        setOutputUrlState(undefined);
      }
      void queryClient.invalidateQueries({ queryKey: ["renders", input.projectId] });
    },
    onError: () => { /* Keep the same session idempotency key for an uncertain retry. */ },
  });

  const cancel = useMutation({
    mutationFn: (job: RenderJob) => rendersClient.cancelRender({ projectId, renderId: job.id, expectedVersion: job.version }),
    onSuccess: ({ job }) => {
      if (job) setSubmittedJob(job);
      void queryClient.invalidateQueries({ queryKey: ["renders", projectId] });
    },
    onError: () => { void queryClient.invalidateQueries({ queryKey: ["renders", projectId] }); },
  });
  const acceptSample = useMutation({
    mutationFn: (input: { projectId: string; shotId: string; revision: bigint; renderId: string }) => getVideoSampleBinding(input.projectId, input.shotId, input.renderId),
    onSuccess: async (binding, input) => {
      if (input.projectId === projectId && input.shotId === shotId && input.revision === revision?.revision) await onAcceptVideoSample?.(binding);
      setAcceptError("");
    },
    onError: (error) => setAcceptError(errorMessage(error, t)),
  });
  const declareProof = useMutation({
    mutationFn: (values: ReadabilityDraft) => {
      if (!onDeclareReadabilityProof) throw new Error("Proof declaration editing is unavailable.");
      const n = (name: keyof ReadabilityDraft) => Number(values[name]);
      const proof = create(ReadabilityProofSchema, {
        regionName: values.regionName.trim(), requiredContent: values.requiredContent.trim(), criteria: values.criteria.trim(),
        regionX: n("regionX"), regionY: n("regionY"), regionWidth: n("regionWidth"), regionHeight: n("regionHeight"),
        minimumOutputWidthPixels: n("minimumOutputWidth"), minimumOutputHeightPixels: n("minimumOutputHeight"),
        minimumRegionWidthPixels: n("minimumRegionWidth"), minimumRegionHeightPixels: n("minimumRegionHeight"),
        proofStartMs: videoProofMode ? BigInt(n("proofStartMs")) : 0n,
        proofEndMs: videoProofMode ? BigInt(n("proofEndMs")) : 0n,
      });
      return onDeclareReadabilityProof(proof);
    },
    onSuccess: () => { setProofError(""); setProofEditorOpen(false); },
    onError: (error) => setProofError(errorMessage(error, t)),
  });

  const allJobs = useMemo(() => {
    const rows = jobs.data?.pages.flatMap((page) => page.jobs) ?? [];
    if (submittedJob && !rows.some((job) => job.id === submittedJob.id)) rows.unshift(submittedJob);
    return rows.filter((job) => job.shotId === shotId);
  }, [jobs.data, shotId, submittedJob]);
  const selectedJob = allJobs.find((job) => job.id === selectedJobId) ?? allJobs[0];
  const selectedPNG = Boolean(selectedJob?.output?.mediaType.toLowerCase() === "image/png");
  const selectedStillIsFinal = selectedJob?.renderMode === RenderMode.STILL || selectedJob?.renderMode === RenderMode.PHYSICAL_STILL_PNG;
  const selectedVideoIsFinal = selectedJob?.renderMode === RenderMode.VIDEO_FINAL_MP4 || selectedJob?.renderMode === RenderMode.PHYSICAL_VIDEO_FINAL_MP4;
  const readabilityOutputAvailable = Boolean(selectedJob && ((selectedPNG && selectedStillIsFinal) || (selectedJob.output?.mediaType.toLowerCase() === "video/mp4" && selectedVideoIsFinal)));
  const readabilityReview = useQuery({
    queryKey: ["output-readability-review", projectId, shotId, selectedJob?.shotRevision.toString(), selectedJob?.id, selectedJob?.output?.sha256],
    queryFn: () => shotsClient.getOutputReadabilityReview({ projectId, shotId, shotRevision: selectedJob!.shotRevision, renderId: selectedJob!.id, outputSha256: selectedJob!.output!.sha256 }),
    enabled: Boolean(readabilityProof && selectedJob?.status === RenderJobStatus.SUCCEEDED && readabilityOutputAvailable && selectedJob.shotId === shotId && selectedJob.shotRevision === revision?.revision),
    retry: false,
  });
  const readabilityAdequate = Boolean(readabilityProof && selectedJob?.output &&
    selectedJob.output.widthPixels >= readabilityProof.minimumOutputWidthPixels && selectedJob.output.heightPixels >= readabilityProof.minimumOutputHeightPixels &&
    Math.floor(readabilityProof.regionWidth * selectedJob.output.widthPixels) >= readabilityProof.minimumRegionWidthPixels &&
    Math.floor(readabilityProof.regionHeight * selectedJob.output.heightPixels) >= readabilityProof.minimumRegionHeightPixels);
  const readabilityDecision = useMutation({
    mutationFn: (verdict: ReadabilityVerdict) => shotsClient.reviewOutputReadability({
      projectId, shotId, shotRevision: selectedJob!.shotRevision, renderId: selectedJob!.id,
      outputSha256: selectedJob!.output!.sha256, verdict, note: reviewNote, explicitlyInspectedFinalSize: attestedOutputIdentity === outputIdentity,
    }),
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: ["output-readability-review", projectId, shotId] }); },
  });
  useEffect(() => {
    if (!pendingPhysicalPreviewId) return;
    if (!revision || historical || hasUnsavedChanges) {
      setPendingPhysicalPreviewId("");
      return;
    }
    const pending = allJobs.find((job) => job.id === pendingPhysicalPreviewId);
    if (!pending || pending.shotRevision !== revision.revision || pending.renderMode !== RenderMode.PHYSICAL_PREVIEW_PNG) {
      if (pending) setPendingPhysicalPreviewId("");
      return;
    }
    if (pending.status === RenderJobStatus.FAILED || pending.status === RenderJobStatus.CANCELLED || pending.status === RenderJobStatus.SUCCEEDED) {
      setPendingPhysicalPreviewId("");
      if (pending.status === RenderJobStatus.SUCCEEDED && pending.output) {
        setSelectedJobId(pending.id);
        onShowOutputChange(true);
      }
    }
  }, [allJobs, hasUnsavedChanges, historical, onShowOutputChange, pendingPhysicalPreviewId, revision]);
  const outputKey = selectedJob?.output ? `${selectedJob.id}:${selectedJob.output.sha256}` : "";
  const outputIsVideo = selectedJob?.output?.mediaType.toLowerCase() === "video/mp4";
  const outputIdentity = selectedJob?.output ? [selectedJob.id, selectedJob.shotRevision.toString(), selectedJob.output.sha256, selectedJob.output.contentUrl, selectedJob.output.mediaType, selectedJob.output.sizeBytes.toString(), selectedJob.output.widthPixels, selectedJob.output.heightPixels].join(":") : "";
  const selectedJobRef = useRef(selectedJob);
  selectedJobRef.current = selectedJob;
  const outputQuery = useQuery({
    queryKey: ["render-output", projectId, selectedJob?.id, selectedJob?.output?.sha256],
    enabled: showOutput && !outputIsVideo && selectedJob?.status === RenderJobStatus.SUCCEEDED && !!selectedJob.output,
    queryFn: async () => {
      if (!selectedJob?.output) throw new Error("The completed render has no output metadata.");
      const blob = await getRenderOutputContent(projectId, selectedJob.id, selectedJob.output.contentUrl);
      return verifyRenderOutputContent(blob, selectedJob.output);
    },
    staleTime: 0,
    gcTime: 0,
    retry: false,
  });

  useEffect(() => {
    if (!showOutput || !outputKey) { setOutputUrlState(undefined); setOutputLinkError(""); return; }
    const currentJob = selectedJobRef.current;
    if (!currentJob?.output) { setOutputUrlState(undefined); return; }
    if (currentJob.output.mediaType.toLowerCase() === "video/mp4") {
      try {
        const url = renderOutputContentURL(projectId, currentJob.id, currentJob.output.contentUrl);
        setOutputLinkError("");
        setOutputUrlState({ key: outputKey, url });
        onFinalOutputChange?.({ url, renderId: currentJob.id, revision: currentJob.shotRevision, metadata: currentJob.output, isVideo: true, isSample: currentJob.renderMode === RenderMode.VIDEO_SAMPLE_PNG });
      } catch (error) {
        setOutputUrlState(undefined);
        setOutputLinkError(errorMessage(error, t));
        onFinalOutputChange?.(undefined);
      }
      return () => { onFinalOutputChange?.(undefined); };
    }
    if (!outputQuery.data) { setOutputUrlState(undefined); return; }
    const url = URL.createObjectURL(outputQuery.data);
    setOutputUrlState({ key: outputKey, url });
    onFinalOutputChange?.({ url, renderId: currentJob.id, revision: currentJob.shotRevision, metadata: currentJob.output, isVideo: false, isSample: currentJob.renderMode === RenderMode.VIDEO_SAMPLE_PNG });
    return () => {
      URL.revokeObjectURL(url);
      onFinalOutputChange?.(undefined);
    };
  }, [projectId, outputIsVideo, outputQuery.data, outputKey, outputIdentity, showOutput, onFinalOutputChange, t]);

  const conflict = cancel.error instanceof ConnectError && cancel.error.code === Code.Aborted;
  const submitError = submit.error ? errorMessage(submit.error, t) : "";
  const acceptErrorIsCurrent = acceptSample.variables?.projectId === projectId && acceptSample.variables.shotId === shotId && acceptSample.variables.revision === revision?.revision;
  const visibleAcceptError = acceptErrorIsCurrent ? acceptError : "";
  const revisionNumber = revision?.revision.toString() ?? "";
  const outputUrl = showOutput && outputUrlState?.key === outputKey ? outputUrlState.url : "";
  const selectedIsVideoSample = selectedJob?.renderMode === RenderMode.VIDEO_SAMPLE_PNG;
  const visibleJobId = selectedJob?.id ?? "";
  useEffect(() => {
    if (!showOutput || !outputUrl || !visibleJobId || !selectedIsVideoSample || outputIsVideo) return;
    setViewedSampleIds((current) => current.includes(visibleJobId) ? current : [...current, visibleJobId]);
  }, [showOutput, outputUrl, visibleJobId, selectedIsVideoSample, outputIsVideo]);
  const submitIsCurrent = submit.variables?.projectId === projectId && submit.variables.shotId === shotId && submit.variables.revision === revision?.revision;
  const submitErrorIsCurrent = submit.isError && submitIsCurrent;
  const submitBusyForCurrent = submit.isPending && submitIsCurrent;
  const videoTiming = revision?.snapshot?.videoTiming;
  const physicalBinding = revision?.snapshot?.physicalBinding;
  const physicalMotion = Boolean(physicalBinding?.motionOutput);
  const physicalShot = Boolean(physicalBinding);
  const physicalRecording = Boolean(physicalShot && videoTiming);
  const isVideo = Boolean(videoTiming || physicalMotion);
  const autoPhone = revision?.snapshot?.presentation?.kind === PresentationKind.PHONE_SYSTEM && revision.snapshot.presentation.phoneSystemChrome?.appearance === PresentationAppearance.AUTO;
  const sampleMode = physicalMotion ? RenderMode.PHYSICAL_VIDEO_FINAL_MP4 : videoTiming ? RenderMode.VIDEO_SAMPLE_PNG : physicalShot ? RenderMode.PHYSICAL_STILL_PNG : RenderMode.STILL;
  const finalMode = physicalMotion ? RenderMode.PHYSICAL_VIDEO_FINAL_MP4 : physicalShot ? RenderMode.PHYSICAL_STILL_PNG : isVideo ? RenderMode.VIDEO_FINAL_MP4 : RenderMode.STILL;
  const hasViewedSample = allJobs.some((job) => job.shotRevision === revision?.revision && job.renderMode === RenderMode.VIDEO_SAMPLE_PNG && job.status === RenderJobStatus.SUCCEEDED && viewedSampleIds.includes(job.id));
  const canFinalVideo = Boolean(isVideo && revision?.renderEligible && (physicalMotion || (!autoPhone ? hasViewedSample : videoTiming?.sampleBinding)));
  const submitInput = revision && revision.renderEligible ? {
    projectId, shotId, revision: revision.revision,
    idempotencyKey: retryKey(projectId, shotId, revision.revision, sampleMode), mode: sampleMode,
    profile: physicalMotion ? RenderOutputProfile.MP4_H264_SDR_V1 : RenderOutputProfile.PNG_V1,
  } : undefined;
  const previewInput = revision && revision.renderEligible && physicalShot ? {
    projectId, shotId, revision: revision.revision,
    idempotencyKey: retryKey(projectId, shotId, revision.revision, RenderMode.PHYSICAL_PREVIEW_PNG),
    mode: RenderMode.PHYSICAL_PREVIEW_PNG,
    profile: RenderOutputProfile.PHYSICAL_PREVIEW_PNG_V1,
  } : undefined;
  const finalInput = revision && canFinalVideo && videoTiming ? {
    projectId, shotId, revision: revision.revision,
    idempotencyKey: retryKey(projectId, shotId, revision.revision, finalMode), mode: finalMode,
    profile: RenderOutputProfile.MP4_H264_SDR_V1,
  } : undefined;
  const retrySubmit = () => {
    const submitted = submit.variables;
    if (submitted) submit.mutate(submitted);
  };

  return <Card className="shot-render-controls">
    <CardHeader><CardTitle as="h3">{t(strings.shot.renderTitle)}</CardTitle></CardHeader>
    <CardContent className="shot-fields">
      {!revision ? <p role="status">{t(strings.shot.renderRevisionLoading)}</p> : <>
        <p className="shot-help">{historical ? t(strings.shot.renderHistorical, { revision: revisionNumber }) : hasUnsavedChanges ? t(strings.shot.renderUnsaved, { revision: revisionNumber }) : t(strings.shot.renderSaved, { revision: revisionNumber })}</p>
        {!revision.renderEligible && <div role="alert"><p>{t(strings.shot.renderBlocked)}</p>{revision.issues.filter((issue) => issue.blocksRender).map((issue, index) => <p key={`${issue.fieldPath}-${index}`}>{issue.summary}{issue.repair ? ` ${issue.repair}` : ""}</p>)}</div>}
        {submitErrorIsCurrent && <div role="alert"><p>{submitError || t(strings.shot.renderSubmitError)}</p><Button variant="outline" className="min-h-11" disabled={submitBusyForCurrent} onClick={retrySubmit}>{t(strings.shot.renderRetrySubmit)}</Button></div>}
        {physicalShot && !physicalRecording && <div className="flex flex-wrap items-center gap-space-sm">
          <Button variant="outline" className="min-h-11" disabled={!previewInput || submitBusyForCurrent} onClick={() => previewInput && submit.mutate(previewInput)}>{submitBusyForCurrent ? t(strings.shot.renderSubmitting) : t(strings.physical.renderPreview)}</Button>
          <span className="shot-help">{t(strings.physical.previewDraft)}</span>
        </div>}
        {!isVideo && <Button className="studio-primary min-h-11" disabled={!submitInput || submitBusyForCurrent} onClick={() => submitInput && submit.mutate(submitInput)}>{submitBusyForCurrent ? t(strings.shot.renderSubmitting) : physicalShot ? t(strings.physical.renderStill) : t(strings.shot.renderRevisionAction, { revision: revisionNumber })}</Button>}
        {physicalMotion && <Button className="studio-primary min-h-11" disabled={!submitInput || submitBusyForCurrent} onClick={() => submitInput && submit.mutate(submitInput)}>{submitBusyForCurrent ? t(strings.shot.renderSubmitting) : t(strings.physical.renderMotion)}</Button>}
        {isVideo && !physicalMotion && <div className="flex flex-wrap gap-space-sm">
          <Button className="studio-primary min-h-11" disabled={!submitInput || submitBusyForCurrent} onClick={() => submitInput && submit.mutate(submitInput)}>{submitBusyForCurrent ? t(strings.shot.renderSubmitting) : t(strings.shot.renderVideoSample)}</Button>
          <Button variant="outline" className="min-h-11" disabled={!finalInput || submitBusyForCurrent} onClick={() => finalInput && submit.mutate(finalInput)}>{t(strings.shot.renderVideoFinal, { revision: revisionNumber })}</Button>
        </div>}
        <section aria-label={t(strings.shot.readabilityTitle)} className="rounded border p-space-md">
          <h4>{t(strings.shot.readabilityTitle)}</h4>
          {readabilityProof && !proofEditorOpen ? <>
            <p>{t(strings.shot.readabilityDeclared, { region: readabilityProof.regionName, content: readabilityProof.requiredContent })}</p>
            <p className="shot-help">{readabilityProof.criteria}</p>
            <Button variant="outline" className="min-h-11" disabled={historical || hasUnsavedChanges || declareProof.isPending} onClick={() => {
              proofStore.reset({
                regionName: readabilityProof.regionName, requiredContent: readabilityProof.requiredContent, criteria: readabilityProof.criteria,
                regionX: String(readabilityProof.regionX), regionY: String(readabilityProof.regionY), regionWidth: String(readabilityProof.regionWidth), regionHeight: String(readabilityProof.regionHeight),
                minimumOutputWidth: String(readabilityProof.minimumOutputWidthPixels), minimumOutputHeight: String(readabilityProof.minimumOutputHeightPixels),
                minimumRegionWidth: String(readabilityProof.minimumRegionWidthPixels), minimumRegionHeight: String(readabilityProof.minimumRegionHeightPixels),
                proofStartMs: String(readabilityProof.proofStartMs), proofEndMs: String(readabilityProof.proofEndMs),
              });
              setProofEditorOpen(true);
            }}>{t(strings.shot.readabilityEdit)}</Button>
          </> : <RclForm store={proofStore} aria-label={t(strings.shot.readabilityTitle)} onSubmit={declareProof.mutate}>
            <div className="grid gap-space-sm">
            <label>{t(strings.shot.readabilityRegion)}<RclInput value={proofFields.regionName.value} onChange={(event) => proofFields.regionName.setValue(event.target.value)} required maxLength={80} /></label>
            <label>{t(strings.shot.readabilityContent)}<RclTextarea value={proofFields.requiredContent.value} onChange={(event) => proofFields.requiredContent.setValue(event.target.value)} required maxLength={512} /></label>
            <label>{t(strings.shot.readabilityCriteria)}<RclTextarea value={proofFields.criteria.value} onChange={(event) => proofFields.criteria.setValue(event.target.value)} required maxLength={1000} /></label>
            <p className="shot-help">{t(strings.shot.readabilityROIHelp)}</p>
            <div className="grid grid-cols-2 gap-space-sm">
              <label>{t(strings.shot.readabilityX)}<RclInput type="number" min="0" max="1" step="0.001" value={proofFields.regionX.value} onChange={(event) => proofFields.regionX.setValue(event.target.value)} required /></label>
              <label>{t(strings.shot.readabilityY)}<RclInput type="number" min="0" max="1" step="0.001" value={proofFields.regionY.value} onChange={(event) => proofFields.regionY.setValue(event.target.value)} required /></label>
              <label>{t(strings.shot.readabilityWidth)}<RclInput type="number" min="0.001" max="1" step="0.001" value={proofFields.regionWidth.value} onChange={(event) => proofFields.regionWidth.setValue(event.target.value)} required /></label>
              <label>{t(strings.shot.readabilityHeight)}<RclInput type="number" min="0.001" max="1" step="0.001" value={proofFields.regionHeight.value} onChange={(event) => proofFields.regionHeight.setValue(event.target.value)} required /></label>
              <label>{t(strings.shot.readabilityMinOutputWidth)}<RclInput type="number" min="1" max="16384" value={proofFields.minimumOutputWidth.value} onChange={(event) => proofFields.minimumOutputWidth.setValue(event.target.value)} required /></label>
              <label>{t(strings.shot.readabilityMinOutputHeight)}<RclInput type="number" min="1" max="16384" value={proofFields.minimumOutputHeight.value} onChange={(event) => proofFields.minimumOutputHeight.setValue(event.target.value)} required /></label>
              <label>{t(strings.shot.readabilityMinRegionWidth)}<RclInput type="number" min="1" max="16384" value={proofFields.minimumRegionWidth.value} onChange={(event) => proofFields.minimumRegionWidth.setValue(event.target.value)} required /></label>
              <label>{t(strings.shot.readabilityMinRegionHeight)}<RclInput type="number" min="1" max="16384" value={proofFields.minimumRegionHeight.value} onChange={(event) => proofFields.minimumRegionHeight.setValue(event.target.value)} required /></label>
              {videoProofMode && <>
                <label>{t(strings.shot.readabilityIntervalStart)}<RclInput type="number" min="0" step="1" value={proofFields.proofStartMs.value} onChange={(event) => proofFields.proofStartMs.setValue(event.target.value)} required /></label>
                <label>{t(strings.shot.readabilityIntervalEnd)}<RclInput type="number" min="1" step="1" value={proofFields.proofEndMs.value} onChange={(event) => proofFields.proofEndMs.setValue(event.target.value)} required /></label>
              </>}
            </div>
            <p className="shot-help">{t(videoProofMode ? strings.shot.readabilityIntervalVideoHelp : strings.shot.readabilityIntervalStill)}</p>
            {proofError && <p role="alert">{proofError}</p>}
            <div className="flex gap-space-sm">
              <Button className="min-h-11" type="submit" disabled={historical || hasUnsavedChanges || declareProof.isPending || !onDeclareReadabilityProof}>{t(declareProof.isPending ? strings.shot.readabilitySaving : strings.shot.readabilitySave)}</Button>
              {readabilityProof && <Button variant="outline" className="min-h-11" type="button" onClick={() => setProofEditorOpen(false)}>{t(strings.shot.readabilityCancel)}</Button>}
            </div>
            </div>
          </RclForm>}
        </section>
      </>}

      <h4>{t(strings.shot.renderJobs)}</h4>
      {jobs.error && <RenderReadFailure message={errorMessage(jobs.error, t)} disabled={jobs.isFetching} onRetry={() => { void jobs.refetch(); }} />}
      {jobs.isLoading && <p role="status">{t(strings.shot.renderLoadingJobs)}</p>}
      {!jobs.isLoading && !jobs.error && jobs.data && allJobs.length === 0 && <p>{t(strings.shot.renderNoJobs)}</p>}
      {allJobs.map((job) => <div className="shot-render-job" key={job.id}>
        <RclButton type="button" aria-pressed={selectedJob?.id === job.id} onClick={() => { setSelectedJobId(job.id); onShowOutputChange(false); }}>
          <span>{t(strings.shot.revision, { revision: job.shotRevision.toString() })}</span><span role="status">{statusLabel(job.status, t)}</span>
        </RclButton>
        {job.issue?.summary && <p role="alert">{job.issue.summary}</p>}
        {job.summary && <p>{job.summary}</p>}
        {isRenderCancellable(job.status) && <Button variant="outline" className="min-h-11" disabled={cancel.isPending} onClick={() => cancel.mutate(job)}>{cancel.isPending ? t(strings.shot.renderCancelPending) : t(strings.shot.renderCancel)}</Button>}
        {cancel.error && selectedJob?.id === job.id && <p role="alert">{conflict ? t(strings.shot.renderCancelConflict) : errorMessage(cancel.error, t)}</p>}
      </div>)}
      {selectedJob?.status === RenderJobStatus.SUCCEEDED && selectedJob.output && <section className="shot-render-result" aria-label={t(strings.shot.renderOutputDetails)}>
        {outputQuery.error && <RenderReadFailure message={errorMessage(outputQuery.error, t)} disabled={outputQuery.isFetching} onRetry={() => { void outputQuery.refetch(); }} />}
        {outputLinkError && <p role="alert">{outputLinkError}</p>}
        {outputQuery.isFetching && <p role="status">{t(strings.shot.renderVerifyingOutput)}</p>}
        <div className="shot-actions">
          <Button variant="outline" className="min-h-11" onClick={() => { onShowOutputChange(!showOutput); setOutputUrlState(undefined); }}>{showOutput ? t(strings.shot.renderHideOutput) : t(selectedIsVideoSample ? strings.shot.renderViewSample : outputIsVideo ? strings.shot.renderViewFinalMP4 : strings.shot.renderViewOutput)}</Button>
          {outputUrl && <a className="shot-download min-h-11" href={outputUrl} download={`device-studio-${selectedJob.id}.${outputIsVideo ? "mp4" : "png"}`}>{t(outputIsVideo ? strings.shot.renderDownloadMP4 : strings.shot.renderDownload)}</a>}
        </div>
        {selectedIsVideoSample && autoPhone && outputUrl && showOutput && <div><Button data-testid={selectors.shot.videoSampleAccept} variant="outline" className="min-h-11" disabled={acceptSample.isPending || !onAcceptVideoSample} onClick={() => { setAcceptError(""); acceptSample.mutate({ projectId, shotId, revision: selectedJob.shotRevision, renderId: selectedJob.id }); }}>{acceptSample.isPending ? t(strings.shot.renderVerifyingOutput) : t(strings.shot.renderUseSample)}</Button>{visibleAcceptError && <p role="alert">{visibleAcceptError}</p>}</div>}
        {showOutput && outputUrl && <details><summary>{t(strings.shot.renderOutputDetails)}</summary><p>{t(strings.shot.renderOutputMetadata, { width: selectedJob.output.widthPixels, height: selectedJob.output.heightPixels, mediaType: selectedJob.output.mediaType, bytes: selectedJob.output.sizeBytes.toString() })}</p><code>{selectedJob.output.sha256}</code></details>}
        {readabilityOutputAvailable && <div className="mt-space-md border-t pt-space-md" data-testid="readability-review">
          <h4>{t(strings.shot.readabilityTitle)}</h4>
          {!readabilityProof ? <p role="status">{t(strings.shot.readabilityNotDeclared)}</p> : readabilityReview.data?.review ? <p role="status">{readabilityReview.data.review.verdict === ReadabilityVerdict.ACCEPTED ? t(strings.shot.readabilityAccepted) : t(strings.shot.readabilityRejected)}</p> : <p role="status">{t(strings.shot.readabilityUnreviewed)}</p>}
          {readabilityProof && readabilityReview.isError && !(readabilityReview.error instanceof ConnectError && readabilityReview.error.code === Code.NotFound) && <p role="alert">{errorMessage(readabilityReview.error, t)}</p>}
          {selectedJob.shotRevision !== revision?.revision && <p role="alert">{t(strings.shot.readabilityOldRevision)}</p>}
          {readabilityProof && showOutput && outputUrl && <div className="mt-space-sm max-h-[70vh] max-w-full overflow-auto border" data-testid="readability-native-size-view" aria-label={t(strings.shot.readabilityNativeSizeView, { width: selectedJob.output.widthPixels, height: selectedJob.output.heightPixels })}>
            <div className="relative" style={{ width: `${selectedJob.output.widthPixels}px`, height: `${selectedJob.output.heightPixels}px` }}>
              {outputIsVideo ? <video controls src={outputUrl} aria-label={t(strings.shot.readabilityReviewImage)} className="block" style={{ width: `${selectedJob.output.widthPixels}px`, height: `${selectedJob.output.heightPixels}px`, maxWidth: "none" }} onLoadedMetadata={(event) => { const start = Number(readabilityProof.proofStartMs) / 1000; if (start < event.currentTarget.duration) event.currentTarget.currentTime = start; }} /> : <img src={outputUrl} alt={t(strings.shot.readabilityReviewImage)} className="block" style={{ width: `${selectedJob.output.widthPixels}px`, height: `${selectedJob.output.heightPixels}px`, maxWidth: "none" }} />}
              <div aria-label={readabilityProof.regionName} className="pointer-events-none absolute border-2 border-red-500" style={{ left: `${readabilityProof.regionX * 100}%`, top: `${readabilityProof.regionY * 100}%`, width: `${readabilityProof.regionWidth * 100}%`, height: `${readabilityProof.regionHeight * 100}%` }} />
            </div>
          </div>}
          {readabilityProof && (readabilityProof.proofStartMs !== 0n || readabilityProof.proofEndMs !== 0n) ? <p>{t(strings.shot.readabilityVideoInterval, { start: Number(readabilityProof.proofStartMs) / 1000, end: Number(readabilityProof.proofEndMs) / 1000 })}</p> : readabilityProof ? <p>{t(strings.shot.readabilityDeclared, { region: readabilityProof.regionName, content: readabilityProof.requiredContent })}</p> : null}
          {readabilityProof && showOutput && outputUrl && selectedJob.shotRevision === revision?.revision && !readabilityReview.data?.review && <>
            <p>{readabilityProof.criteria}</p>
            <label className="flex items-start gap-space-sm">
              <RclCheckbox
                aria-label={t(strings.shot.readabilityAttestation)}
                checked={attestedOutputIdentity === outputIdentity}
                onChange={(event) => setAttestedOutputIdentity(event.currentTarget.checked ? outputIdentity : "")}
              />
              <span>{t(strings.shot.readabilityAttestation)}</span>
            </label>
            <label>{t(strings.shot.readabilityReviewNote)}<RclTextarea value={reviewNote} onChange={(event) => setReviewNote(event.target.value)} maxLength={1000} /></label>
            <div className="flex gap-space-sm">
              <Button className="min-h-11" disabled={readabilityDecision.isPending || !readabilityAdequate || attestedOutputIdentity !== outputIdentity} onClick={() => readabilityDecision.mutate(ReadabilityVerdict.ACCEPTED)}>{t(strings.shot.readabilityAccept)}</Button>
              <Button variant="outline" className="min-h-11" disabled={readabilityDecision.isPending || attestedOutputIdentity !== outputIdentity} onClick={() => readabilityDecision.mutate(ReadabilityVerdict.REJECTED)}>{t(strings.shot.readabilityReject)}</Button>
            </div>
          </>}
          {readabilityDecision.error && <p role="alert">{errorMessage(readabilityDecision.error, t)}</p>}
        </div>}
      </section>}
      {jobs.hasNextPage && <Button variant="outline" className="min-h-11" disabled={jobs.isFetchingNextPage} onClick={() => void jobs.fetchNextPage()}>{jobs.isFetchingNextPage ? t(strings.shot.renderLoadingJobs) : t(strings.shot.renderLoadMore)}</Button>}
    </CardContent>
  </Card>;
}
