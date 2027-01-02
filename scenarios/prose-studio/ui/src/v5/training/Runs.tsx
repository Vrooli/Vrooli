import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { type Corpus, endpoint, url, useAction, useData } from "./api";
import { Fact, Notice } from "./common";
import { ComparisonDiagnosticsPanel } from "./ComparisonDiagnostics";
import { Configure } from "./Configure";
import { JobRecovery } from "./JobRecovery";
import { PrivateVoice } from "./PrivateVoice";
const jobPath = (id: string) => "jobs/" + encodeURIComponent(id);
type Job = {
  state: string;
  queueId?: string;
  queueStart?: string;
  submittedAt?: string;
  updated_at?: string;
  revoked?: boolean;
  reason?: string;
  progress?: number;
};
function Monitor({ id, c }: { id: string; c: Corpus }) {
  const { t } = useTranslation();

  const [poll, setPoll] = useState(15000);
  const [reason, setReason] = useState("");
  const [cancel, setCancel] = useState(false);
  const [events, setEvents] = useState<string[]>([]);
  const [progress, setProgress] = useState<number>();
  const [lost, setLost] = useState(false);
  const action = useAction();
  const job = useData<Job>(jobPath(id), poll);
  const data = job.data;
  const status = data?.state ?? "";
  const active = [
    "queued",
    "running",
    "training",
    "deferred",
    "submitted",
    "starting",
    "admitted",
  ].includes(status);
  const refresh = job.refetch;
  useEffect(() => {
    if (!active) {
      setPoll(0);
      return;
    }
    setPoll(15000);
    if (typeof EventSource === "undefined") return;
    const stream = new EventSource(endpoint(jobPath(id) + "/events"));
    let last = Date.now();
    function lostConnection() {
      setLost(true);
      setPoll(30000);
    }
    function received() {
      last = Date.now();
      setLost(false);
      setPoll(15000);
    }
    const watchdog = window.setInterval(() => {
      if (Date.now() - last >= 45000) lostConnection();
    }, 15000);
    stream.addEventListener("heartbeat", received);
    stream.addEventListener("disconnected", lostConnection);
    stream.addEventListener("resnapshot", () => {
      setProgress(undefined);
      setEvents([]);
      lostConnection();
      void refresh();
    });
    stream.onmessage = (event: MessageEvent<string>) => {
      try {
        const line = JSON.parse(event.data) as {
          job_id: string;
          type: string;
          state?: string;
          at?: string;
          progress?: { percent: number; step_id: string };
        };
        if (line.job_id !== id) return;
        received();
        const pct = line.progress?.percent;
        if (typeof pct === "number" && pct >= 0 && pct <= 100) setProgress(pct);
        const record = [
          line.at,
          line.state,
          line.progress?.step_id,
          typeof pct === "number" ? String(pct) + "%" : "",
        ]
          .filter(Boolean)
          .join(" · ");
        if (record)
          setEvents((prev) =>
            prev.at(-1) === record ? prev : [...prev.slice(-39), record],
          );
        if (line.type !== "progress") void refresh({ cancelRefetch: false });
      } catch {
        lostConnection();
      }
    };
    stream.onerror = lostConnection;
    return () => {
      window.clearInterval(watchdog);
      stream.close();
    };
  }, [active, id, refresh]);
  useEffect(() => {
    if (status)
      setEvents((prev) =>
        prev.at(-1) === status ? prev : [...prev.slice(-39), status],
      );
  }, [status]);
  return (
    <section>
      <span className="tag">{id}</span>
      <h2 aria-live="polite">
        {status ||
          (job.isLoading
            ? t(strings.studioTraining.checkingStatus)
            : t(strings.studioTraining.statusUnavailable))}
      </h2>
      <Notice error={job.error} retry={refresh} />
      {lost && active && (
        <p role="status">
          {t(
            strings.studioTraining.liveStreamDisconnectedCheckingTheJobDirectly,
          )}{" "}
        </p>
      )}
      {active && (
        <progress
          max={100}
          aria-label={t(strings.studioTraining.trainingProgress)}
          value={progress ?? data?.progress}
        />
      )}
      {data?.revoked && (
        <p className="tr-issue">
          {t(
            strings.studioTraining.permissionWasWithdrawnThisRunCannotBeUsed,
          )}{" "}
        </p>
      )}
      {data?.queueId && (
        <Fact label={t(strings.studioTraining.queueID)}>{data.queueId}</Fact>
      )}
      {(data?.queueStart === "now" || data?.queueStart === "quiet") && (
        <Fact label={t(strings.studioTraining.trainingTiming)}>
          {t(
            data.queueStart === "now"
              ? strings.studioTraining.nextOpening
              : strings.studioTraining.quietHours,
          )}
        </Fact>
      )}
      {data?.submittedAt && (
        <Fact label={t(strings.studioTraining.submitted)}>
          {new Date(data.submittedAt).toLocaleString()}
        </Fact>
      )}
      {data?.updated_at && (
        <Fact label={t(strings.studioTraining.lastUpdate)}>
          {new Date(data.updated_at).toLocaleString()}
        </Fact>
      )}
      {data?.reason && <p className="tr-issue">{data.reason}</p>}
      {!data?.revoked &&
        ["interrupted", "failed"].includes(status) && (
          <JobRecovery key={id} id={id} />
        )}
      {events.length > 0 && (
        <details className="tx-inspect">
          <summary>{t(strings.studioTraining.statusLog)}</summary>
          <ol>
            {events.map((msg, i) => (
              <li key={i}>{msg}</li>
            ))}
          </ol>
        </details>
      )}
      <div className="row">
        <button
          className="outline"
          disabled={job.isFetching}
          onClick={() => void refresh()}
        >
          {t(strings.studioTraining.refresh)}{" "}
        </button>
        {!data?.revoked &&
          !data?.submittedAt &&
          ["created", "planned", "prepared", "pending"].includes(status) && (
            <Link
              className="primary"
              to={url(c, "train") + "?job=" + encodeURIComponent(id)}
            >
              {t(strings.studioTraining.reviewPlan)}{" "}
            </Link>
          )}
        <Link to={url(c, "compare") + "?job=" + encodeURIComponent(id)}>
          {t(strings.studioTraining.validate)}{" "}
        </Link>
        {(active ||
          ["planned", "interrupted", "unverified"].includes(status)) && (
          <button disabled={action.busy} onClick={() => setCancel(!cancel)}>
            {t(strings.studioTraining.cancelRun)}{" "}
          </button>
        )}
      </div>
      {cancel &&
        (active ||
          ["planned", "interrupted", "unverified"].includes(status)) && (
          <>
            <label>
              {t(strings.studioTraining.whyStopTheRun)}{" "}
              <input
                value={reason}
                onChange={(e) => setReason(e.target.value)}
              />
            </label>
            <button
              className="primary"
              disabled={!reason.trim() || action.busy}
              onClick={() =>
                action.run(async (send) => {
                  await send(jobPath(id) + "/cancel", { reason });
                  setCancel(false);
                })
              }
            >
              {t(strings.studioTraining.confirmStop)}{" "}
            </button>
          </>
        )}
      <Notice error={action.error} />
      <a
        className="link"
        download={id + "-receipt.json"}
        href={endpoint(jobPath(id) + "/receipt")}
      >
        {t(strings.studioTraining.downloadReceipt)}{" "}
      </a>
    </section>
  );
}
export function Runs({ c, view }: { c: Corpus; view: string }) {
  const { t } = useTranslation();

  const [params, setParams] = useSearchParams();
  const jobs = c.jobs ?? [];
  const id = params.get("job") ?? jobs[0];
  if (id && !jobs.includes(id))
    return (
      <p className="tr-issue">
        {t(strings.studioTraining.runID)} · {id}{" "}
        <Link to={url(c, "history")}>{t(strings.studioTraining.allRuns)}</Link>
      </p>
    );
  if (view === "train") return <Configure c={c} />;
  if (view === "compare") return <Compare key={id} c={c} id={id} />;
  return (
    <div className="tr-two">
      <section>
        <h2>{t(strings.studioTraining.runHistory)}</h2>
        {jobs.length ? (
          jobs.map((job) => (
            <button
              key={job}
              className={"tr-sample " + (job === id ? "tr-chosen" : "")}
              onClick={() => setParams({ job })}
            >
              <span>
                <b>{job}</b>
              </span>
              {job === id ? t(strings.studioTraining.open) : "→"}
            </button>
          ))
        ) : (
          <p>
            {t(
              strings.studioTraining
                .noRunsYetCollectSamplesAndReviewWhatTheVoiceWillL,
            )}{" "}
          </p>
        )}
        <Link className="outline" to={url(c, "train")}>
          {t(strings.studioTraining.newRun)}{" "}
        </Link>
      </section>
      {id && <Monitor key={id} c={c} id={id} />}
    </div>
  );
}
type Reading = {
  id: string;
  original: string;
  goal: string;
  a: string;
  b: string;
  vote?: string;
};
type Comparison = {
  cases: Reading[];
  eligible?: boolean;
  reason?: string;
  diagnostics?: unknown;
};
function Ballot({ id, item }: { id: string; item: Reading }) {
  const { t } = useTranslation();

  const action = useAction();
  const [facts, setFacts] = useState(false);
  const [notes, setNotes] = useState("");
  const identical = item.a.trim() === item.b.trim();
  const choices = identical
    ? {
        tie: t(strings.studioTraining.tie),
        reject: t(strings.studioTraining.rejectBoth),
      }
    : {
        a: t(strings.studioTraining.preferA),
        b: t(strings.studioTraining.preferB),
        tie: t(strings.studioTraining.tie),
        reject: t(strings.studioTraining.rejectBoth),
      };
  return (
    <>
      <h2>{item.goal || t(strings.studioTraining.compareGoal)}</h2>
      <span className="tag">{t(strings.studioTraining.originalHeldOut)}</span>
      <div className="tr-excerpt">{item.original}</div>
      {identical ? (
        <div className="tr-pair tr-pair-single">
          <article className="tr-sheet">
            <span className="tag">
              {t(strings.studioTraining.bothReadings)}
            </span>
            <div className="tr-excerpt">{item.a}</div>
          </article>
        </div>
      ) : (
        <div className="tr-pair">
          {(["a", "b"] as const).map((key) => (
            <article className="tr-sheet" key={key}>
              <span className="tag">
                {t(strings.studioTraining.reading)} {key.toUpperCase()}
              </span>
              <div className="tr-excerpt">{item[key]}</div>
            </article>
          ))}
        </div>
      )}
      {item.vote ? (
        <h3>
          {t(strings.studioTraining.decisionRecorded)} {item.vote}
        </h3>
      ) : (
        <div className="tr-verdict">
          {identical && (
            <p className="quiet">
              {t(strings.studioTraining.identicalReadingsNote)}
            </p>
          )}
          <label>
            {t(strings.studioTraining.whatShouldCarryOver)}{" "}
            <textarea
              rows={2}
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
            />
          </label>
          <label className="tr-check">
            <input
              type="checkbox"
              checked={facts}
              onChange={(e) => setFacts(e.target.checked)}
            />
            {t(
              strings.studioTraining
                .bothReadingsKeepTheFactsAndAvoidBorrowedDetails,
            )}{" "}
          </label>
          <div className="row">
            {Object.entries(choices).map(([vote, label]) => (
              <button
                key={vote}
                className="outline"
                disabled={action.busy || (!facts && ["a", "b"].includes(vote))}
                onClick={() =>
                  action.run(async (send) => {
                    await send(jobPath(id) + "/votes", {
                      caseId: item.id,
                      vote,
                      facts,
                      notes,
                    });
                  })
                }
              >
                {label}
              </button>
            ))}
          </div>
          <p className="quiet">
            {t(
              strings.studioTraining.votesAreFinalATieKeepsYourCurrentVoice,
            )}{" "}
          </p>
          <Notice error={action.error} />
        </div>
      )}
    </>
  );
}
function Compare({ c, id }: { c: Corpus; id?: string }) {
  const { t } = useTranslation();

  const review = useData<Comparison>(id ? jobPath(id) + "/comparison" : "");
  const cases = review.data?.cases ?? [];
  const [selected, setSelected] = useState("");
  const item =
    cases.find((t) => t.id === selected) ??
    cases.find((t) => !t.vote) ??
    cases[0];
  return (
    <section className="tr-compare">
      <h2>{t(strings.studioTraining.compareAVoice)}</h2>
      {!id && (
        <p>
          {t(
            strings.studioTraining
              .buildAVoiceThenSeeHowItHandlesAPieceItNeverTraine,
          )}{" "}
        </p>
      )}
      {review.isLoading && <p>{t(strings.studioTraining.loadingReadings)}</p>}
      <Notice error={review.error} retry={review.refetch} />
      {review.data?.reason && <p>{review.data.reason}</p>}
      {review.data && (
        <ComparisonDiagnosticsPanel value={review.data.diagnostics} />
      )}
      {id && item && (
        <>
          <div className="row">
            <span className="tag">
              {t(strings.studioTraining.test)} {cases.indexOf(item) + 1}{" "}
              {t(strings.studioTraining.of)} {cases.length}
            </span>
            {cases.map((entry, i) => (
              <button
                className={entry === item ? "tr-on" : ""}
                key={entry.id}
                onClick={() => setSelected(entry.id)}
              >
                {i + 1}
                {entry.vote ? " ✓" : ""}
              </button>
            ))}
          </div>
          <Ballot key={item.id} item={item} id={id} />
          {review.data?.eligible && !review.error && <PrivateVoice id={id} />}
        </>
      )}
      <Link className="primary" to={url(c, "train")}>
        {t(strings.studioTraining.reviewDataset)}{" "}
      </Link>
      <Link to={url(c, "history")}>{t(strings.studioTraining.allRuns)}</Link>
    </section>
  );
}
