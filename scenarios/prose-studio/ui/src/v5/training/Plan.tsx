import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { isPreview } from "../../features/models/preview";
import { useTranslation } from "../../i18n";
import { type Corpus, call, url, useAction } from "./api";
import { Fact, Notice } from "./common";
const confirmation = "I reviewed the plan and authorize training";
export function Plan({ job, c }: { job: string; c: Corpus }) {
  const { t } = useTranslation();

  const [approved, setApproved] = useState("");
  const [estimate, setEstimate] = useState("");
  const [startNow, setStartNow] = useState(true);
  const [allowReclaim, setReclaim] = useState(false);
  const navigate = useNavigate();
  const action = useAction();
  const preview = useQuery({
    queryKey: ["training", "preview", job],
    queryFn: async () => {
      const result = await call<Record<string, unknown>>("jobs/run", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ jobId: job, dryRun: true }),
      });
      if (!isPreview(result, job))
        throw new Error(t(strings.studioTraining.wrongPlan));
      return result;
    },
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const plan = preview.data;
  function submit() {
    if (
      !plan ||
      approved !== plan.plan_sha256 ||
      !allowReclaim ||
      Number(estimate) <= 0
    )
      return;
    setApproved("");
    action.run(async (send) => {
      await send("jobs/run", {
        jobId: job,
        dryRun: false,
        confirmation,
        planSha256: plan.plan_sha256,
        runEstimate: estimate + "m",
        allowReclaim,
        startNow,
      });
      await navigate(url(c, "history") + "?job=" + encodeURIComponent(job), {
        replace: true,
      });
    });
  }
  return (
    <div className="tr-two">
      <section>
        <h2>{t(strings.studioTraining.reviewRun)}</h2>
        <Fact label={t(strings.studioTraining.runID)}>{job}</Fact>
        {preview.isLoading && (
          <p role="status">{t(strings.studioTraining.verifyingPlan)}</p>
        )}
        <Notice error={preview.error} retry={preview.refetch} />
        {plan && (
          <>
            <Fact label={t(strings.studioTraining.planSHA256)}>
              {plan.plan_sha256}
            </Fact>
            {plan.invocations.map(({ engine, args }, i) => (
              <div key={i}>
                <h3>{engine}</h3>
                {[
                  "base",
                  "recipe",
                  "dataset-id",
                  "dataset-split",
                  "epochs",
                  "rank",
                ].map((key) => {
                  const index = args.indexOf("--" + key);
                  return index >= 0 ? (
                    <Fact label={key} key={key}>
                      {args[index + 1]}
                    </Fact>
                  ) : null;
                })}
              </div>
            ))}
            <details className="tx-inspect">
              <summary>{t(strings.studioTraining.planDetails)}</summary>
              <pre>{JSON.stringify(plan, null, 2)}</pre>
            </details>
          </>
        )}
      </section>
      <section>
        <h3>{t(strings.studioTraining.onThisMachine)}</h3>
        <p>
          {t(
            strings.studioTraining
              .modelForgeWillQueueThisJobUsingLocalCapacityYouCa,
          )}{" "}
        </p>
        {plan && !preview.error && (
          <form
            onSubmit={(e) => {
              e.preventDefault();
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
                onChange={(e) => {
                  setEstimate(e.target.value);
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
                onChange={(e) => {
                  setReclaim(e.target.checked);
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
                checked={approved === plan.plan_sha256}
                onChange={(e) =>
                  setApproved(e.target.checked ? plan.plan_sha256 : "")
                }
              />
              {t(strings.studioTraining.authorise)}
            </label>
            <button
              className="primary"
              disabled={
                approved !== plan.plan_sha256 ||
                action.busy ||
                preview.isFetching
              }
            >
              {t(strings.studioTraining.startTraining)}{" "}
            </button>
          </form>
        )}
        <Link to={url(c, "train")}>
          {t(strings.studioTraining.adjustSettings)}
        </Link>
        <Notice error={action.error} />
        <Link className="link" to={url(c, "history")}>
          {t(strings.studioTraining.runHistory)}{" "}
        </Link>
      </section>
    </div>
  );
}
