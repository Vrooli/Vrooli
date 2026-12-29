import { useState } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useAction, useData } from "./api";
import { Fact, Notice } from "./common";

const resumeConfirmation =
  "I reviewed the checkpoint and timing and authorize resuming this job";
const jobPath = (id: string) => "jobs/" + encodeURIComponent(id);

type Recovery = {
  job_id: string;
  state: string;
  attempt: number;
  max_attempts: number;
  cause: string;
  remedy: string;
  eligible: boolean;
  reason?: string;
  plan_sha256?: string;
  checkpoint?: string;
  checks: Record<string, boolean>;
};

const checkLabels = {
  state: strings.studioTraining.training,
  checkpoint: strings.studioTraining.recoveryCheckpoint,
  review: strings.studioTraining.recoveryReview,
  reviewUnexpired: strings.studioTraining.recoveryReview,
  planDigest: strings.studioTraining.planSHA256,
  snapshot: strings.studioTraining.recoverySnapshotRights,
  rights: strings.studioTraining.recoverySnapshotRights,
  hardware: strings.studioTraining.recoveryHardware,
  retryBound: strings.studioTraining.recoveryRetryBound,
} as const;

export function JobRecovery({ id }: { id: string }) {
  const { t } = useTranslation();
  const action = useAction();
  const recovery = useData<Recovery>(jobPath(id) + "/resume");
  const [approved, setApproved] = useState("");
  const [estimate, setEstimate] = useState("15");
  const [startNow, setStartNow] = useState(true);
  const [allowReclaim, setAllowReclaim] = useState(false);
  const [queued, setQueued] = useState(false);
  const data = recovery.data;

  function submit() {
    if (
      !data?.plan_sha256 ||
      approved !== data.plan_sha256 ||
      !allowReclaim ||
      Number(estimate) <= 0
    )
      return;
    setApproved("");
    action.run(async (send) => {
      await send(jobPath(id) + "/resume", {
        confirmation: resumeConfirmation,
        planSha256: data.plan_sha256,
        runEstimate: estimate + "m",
        allowReclaim,
        startNow,
      });
      setQueued(true);
    });
  }

  return (
    <section>
      <h3>{t(strings.studioTraining.recovery)}</h3>
      <Notice error={recovery.error} retry={recovery.refetch} />
      {data && (
        <>
          <Fact label={t(strings.studioTraining.recoveryCause)}>
            {data.cause}
          </Fact>
          <p>{data.remedy}</p>
          {!data.eligible && data.reason && (
            <p className="tr-issue">{data.reason}</p>
          )}
          {data.checkpoint && (
            <Fact label={t(strings.studioTraining.recoveryCheckpoint)}>
              {data.checkpoint}
            </Fact>
          )}
          <details className="tx-inspect">
            <summary>{t(strings.studioTraining.recoveryChecks)}</summary>
            <ul>
              {Object.entries(data.checks).map(([key, ok]) => (
                <li key={key}>
                  {ok ? "✓ " : "✗ "}
                  {t(
                    key in checkLabels
                      ? checkLabels[key as keyof typeof checkLabels]
                      : strings.studioTraining.recovery,
                  )}
                </li>
              ))}
            </ul>
          </details>
          {queued && (
            <p role="status">{t(strings.studioTraining.resumeQueued)}</p>
          )}
          {data.eligible && !queued && data.plan_sha256 && (
            <form
              onSubmit={(event) => {
                event.preventDefault();
                submit();
              }}
            >
              <label>
                {t(strings.studioTraining.estimatedDurationInMinutes)}{" "}
                <input
                  type="number"
                  required
                  min={1}
                  max={10080}
                  step={1}
                  value={estimate}
                  onChange={(event) => {
                    setEstimate(event.target.value);
                    setApproved("");
                  }}
                />
              </label>
              <label>
                {t(strings.studioTraining.trainingTiming)}
                <select
                  value={startNow ? "now" : "quiet"}
                  onChange={(event) => {
                    setStartNow(event.target.value === "now");
                    setApproved("");
                  }}
                >
                  <option value="now">
                    {t(strings.studioTraining.nextOpening)}
                  </option>
                  <option value="quiet">
                    {t(strings.studioTraining.quietHours)}
                  </option>
                </select>
              </label>
              <label className="tr-check">
                <input
                  type="checkbox"
                  checked={allowReclaim}
                  onChange={(event) => {
                    setAllowReclaim(event.target.checked);
                    setApproved("");
                  }}
                />
                {t(
                  strings.studioTraining
                    .allowIdleServersToStepDownSoTheJobCanUseThisMachi,
                )}{" "}
              </label>
              <label className="tr-check">
                <input
                  type="checkbox"
                  disabled={!allowReclaim || !estimate}
                  checked={approved === data.plan_sha256}
                  onChange={(event) =>
                    setApproved(
                      event.target.checked && data.plan_sha256
                        ? data.plan_sha256
                        : "",
                    )
                  }
                />
                {t(strings.studioTraining.resumeConfirmation)}
              </label>
              <button
                className="primary"
                disabled={
                  approved !== data.plan_sha256 ||
                  action.busy ||
                  recovery.isFetching
                }
              >
                {t(strings.studioTraining.resumeRun)}{" "}
              </button>
            </form>
          )}
        </>
      )}
      <Notice error={action.error} />
    </section>
  );
}
