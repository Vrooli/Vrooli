import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useEffect, useState } from "react";
import { request, type DatasetReply } from "./client";
import { buildApiUrl } from "@vrooli/api-base";
import { PlanReview } from "./PlanReview";
import { isPreview, type Preview } from "./preview";
import { API_BASE } from "../../api/client";

type Props = {
  base: string;
  manifestPath: string;
  datasets: string[];
  busy: boolean;
  report: DatasetReply | null;
  error: string;
  run: (action: () => Promise<DatasetReply>, success: string) => Promise<void>;
};

export function TrainingJob({
  base,
  manifestPath,
  datasets,
  busy,
  report,
  error,
  run,
}: Props) {
  const { t } = useTranslation();
  const [jobId, setJobId] = useState("");
  const [previewed, setPreviewed] = useState<Preview>();
  const [trainingReviewed, setTrainingReviewed] = useState(false);
  const [estimate, setEstimate] = useState("");
  const [reclaim,setReclaim] = useState(false);
  const [tracking, setTracking] = useState(false);
  const [jobEvents, setJobEvents] = useState<string[]>([]);
  useEffect(() => {
    if (!tracking || !jobId) return;
    const source = new EventSource(
      buildApiUrl(`/api/v1/models/jobs/${encodeURIComponent(jobId)}/events`, {
        baseUrl: API_BASE,
      }),
    );
    source.onmessage = (event: MessageEvent<string>) =>
      setJobEvents((events) => [...events.slice(-39), event.data]);
    source.onerror = () => source.close();
    return () => source.close();
  }, [tracking, jobId]);

  function selectJob(id: string) {
    setTracking(false);
    setEstimate("");setReclaim(false);
    setPreviewed(undefined);
    setTrainingReviewed(false);
    setJobId(id);
  }

  const prepare = () =>
    run(async () => {
      selectJob("");
      const result = await request<DatasetReply & { jobId: string }>(
        "/api/v1/models/jobs/prepare",
        {
          method: "POST",
          body: JSON.stringify({ file: manifestPath, base }),
        },
      );
      selectJob(result.jobId);
      return result;
    }, t(strings.workspace.planCreated));

  const training = (dryRun: boolean) =>
    run(
      async () => {
        setTrainingReviewed(false);
        setPreviewed(undefined);
        const result = await request<DatasetReply>("/api/v1/models/jobs/run", {
          method: "POST",
          body: JSON.stringify({
            jobId,
            dryRun,
            runEstimate:dryRun ? undefined : estimate+"m",
            allowReclaim:dryRun ? undefined : reclaim,
            planSha256: dryRun ? undefined : previewed?.plan_sha256,
            confirmation: dryRun
              ? ""
              : "I reviewed the plan and authorize training",
          }),
        });
        if (dryRun) {
          if (!isPreview(result, jobId))
            throw new Error(t(strings.workspace.invalidPlan));
          setPreviewed(result);
        } else {
          setTracking(true);
          setJobEvents([]);
        }
        return result;
      },
      dryRun
        ? "Training plan preview completed; no training was started."
        : "Training submitted to Model Forge.",
    );

  // A previous training response may outlive its controls in the shared
  // Forge report. Keep that receipt scoped to the matching job.
  const receiptJob = report?.jobId ?? report?.job_id;
  return (
    <>
      <button
        type="button"
        className="rounded-lg border border-app-border px-3 py-2 text-sm disabled:opacity-50"
        disabled={
          busy ||
          !base ||
          !datasets.includes(manifestPath) ||
          !manifestPath.split("/").at(-3)?.startsWith("prose-")
        }
        onClick={() => void prepare()}
      >
        {t(strings.workspace.prepareJob)}
      </button>
      <label
        className="mt-4 block text-sm font-medium"
        htmlFor="training-job-id"
      >
        {t(strings.workspace.qualifiedForgeJobId)}{" "}
      </label>
      <div className="mt-2 flex flex-wrap gap-2">
        <input
          id="training-job-id"
          className="min-w-0 basis-60 grow rounded-lg border border-app-border bg-app-background px-3 py-2"
          placeholder={t(strings.workspace.jobId)}
          value={jobId}
          disabled={busy}
          onChange={(event) => selectJob(event.target.value)}
        />
        <button
          type="button"
          disabled={busy || !jobId}
          onClick={() => void training(true)}
          className="rounded-lg border border-app-border px-3 py-2 text-sm disabled:opacity-50"
        >
          {t(strings.workspace.previewPlan)}{" "}
        </button>
      </div>
      {previewed && <>
 <PlanReview plan={previewed} />
 <label className="mt-3 block text-sm">{t(strings.studioTraining.estimatedDurationInMinutes)}
 <input required min="1" max="10080" type="number" className="ml-2 rounded border p-2" value={estimate} onChange={e=>{setEstimate(e.target.value);setTrainingReviewed(false)}}/>
 </label>
 <label className="mt-3 flex gap-2 text-sm">
 <input type="checkbox" checked={reclaim} onChange={e=>{setReclaim(e.target.checked);setTrainingReviewed(false)}}/>
 {t(strings.studioTraining.allowIdleServersToStepDownSoTheJobCanUseThisMachi)}
 </label>
 </>}
      <label className="mt-3 flex items-start gap-2 text-sm">
        <input
          className="mt-1"
          type="checkbox"
          disabled={busy || previewed?.job_id !== jobId}
          checked={trainingReviewed}
          onChange={(event) => setTrainingReviewed(event.target.checked)}
        />
        <span>
          {t(strings.workspace.iReviewedTheQualifiedPlanAndAuthorize)}{" "}
        </span>
      </label>
      <button
        type="button"
        disabled={
          busy || !jobId || !reclaim || !Number.isInteger(Number(estimate)) || Number(estimate)<1 || Number(estimate)>10080 || !trainingReviewed || previewed?.job_id !== jobId
        }
        onClick={() => void training(false)}
        className="mt-3 rounded-lg bg-amber-700 px-3 py-2 text-sm text-white disabled:opacity-50"
      >
        {t(strings.workspace.submitTrainingJob)}{" "}
      </button>
      {tracking && (
        <div className="mt-4">
          <h3 className="text-sm font-semibold">
            {t(strings.workspace.liveJobEvents)} {jobId}
          </h3>
          <pre
            className="mt-2 max-h-48 overflow-auto rounded-lg bg-app-background p-3 text-xs"
            aria-live="polite"
          >
            {jobEvents.length
              ? jobEvents.join("\n")
              : "Waiting for Model Forge events…"}
          </pre>
        </div>
      )}
      {report !== previewed && (!receiptJob || receiptJob === jobId) && (
        <pre
          className="mt-4 max-h-80 overflow-auto rounded-lg bg-app-background p-4 text-xs"
          aria-label={t(strings.workspace.modelForgeReport)}
        >
          {report
            ? JSON.stringify(report, null, 2)
            : error
              ? "Report unavailable"
              : "Loading Model Forge report…"}
        </pre>
      )}
    </>
  );
}
