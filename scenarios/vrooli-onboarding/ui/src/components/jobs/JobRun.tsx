import { Code, type ConnectError } from "@connectrpc/connect";
import { Decision, type FileChange, type GetJobRunResponse, JobState } from "@vrooli/proto-types/vrooli-onboarding/v1/firstjob/firstjob_pb";
import { useState } from "react";
import { useApi } from "../../api/context";
import { useJobRun, useJobWork } from "../../hooks/useJobs";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { type AskedJob, jobFromHistory, linesOf, outcome, tookTime } from "../../lib/jobs";
import { go, useHere } from "../../lib/router";
import { sentence } from "../../lib/words";
import { Act, Go } from "../pieces/controls";
import { Tick } from "../pieces/icons";
import { Dozen } from "../pieces/lists";
import { Linked } from "../pieces/Linked";
import { Loaded, Note, Title, Words } from "../pieces/words";
import { Diff } from "./Diff";

/** A job from start to end on one address: the work, what came of it, and keep, throw away or undo. */
export function JobRun({ id }: { id: string }) {
  const asked = jobFromHistory(useHere().data);
  useScene(asked ? { view: { at: "room", id: asked.appId } } : {});
  return <Loaded query={useJobRun(id)}>{(run) => (run.state === JobState.WORKING ? <AtWork run={run} /> : <Result key={`${run.runId}/${run.state}`} run={run} asked={asked} />)}</Loaded>;
}

function AtWork({ run }: { run: GetJobRunResponse }) {
  const { jobs } = useApi();
  const { busy, during } = useJobWork();
  return (
    <>
      <Title sub={t("change.canClose")}>{t("job.started")}</Title>
      <ol className="steps">
        {run.work.map((line, at) => {
          const now = at === run.work.length - 1;
          return <li key={`${at} ${line.text}`} data-state={now ? "working" : "done"}><i aria-hidden="true">{now ? null : <Tick />}</i><b>{line.text}</b><span>{now ? t("step.working") : t("step.done")}</span></li>;
        })}
      </ol>
      <div className="acts"><Act look="quiet" disabled={busy} onPress={() => { void during(() => jobs.stop(run.runId)); }}>{t("job.stop")}</Act></div>
    </>
  );
}

const TITLE: Partial<Record<JobState, string>> = {
  [JobState.KEPT]: "job.kept",
  [JobState.DISCARDED]: "job.discarded",
  [JobState.UNDONE]: "job.undone",
  [JobState.FAILED]: "job.failed",
  [JobState.STOPPED]: "job.stopped",
};

function Result({ run, asked }: { run: GetJobRunResponse; asked?: AskedJob }) {
  const { jobs } = useApi();
  const { busy, during } = useJobWork();
  const ready = run.state === JobState.READY;
  const title = TITLE[run.state];
  const again = `/jobs/${encodeURIComponent(run.runId)}/again`;
  // The app that did the work may want the yes on its own page. Then the answer is awaited from there.
  const [notice, setNotice] = useState<ConnectError>();
  const waiting = ready && notice?.code === Code.FailedPrecondition;
  const decideHere = ready && run.canKeep && notice?.code !== Code.Aborted;
  useJobRun(run.runId, waiting);
  const decide = (decision: Decision) => during(() => jobs.decide(run.runId, decision), (error) => {
    if (error.code !== Code.FailedPrecondition && error.code !== Code.Aborted) return false;
    setNotice(error);
    return true;
  });
  const keep = (): void => { void decide(Decision.KEEP).then((kept) => { if (kept?.state === JobState.KEPT && asked) go(again, { data: asked }); }); };
  return (
    <>
      <Title sub={ready ? [tookTime(run), run.files.length ? t("job.notSaved") : ""].filter(Boolean).join(" ") : undefined}>{title ? t(title) : outcome(run)}</Title>
      {run.error || run.nextAction ? <Note tone={run.error ? "bad" : undefined} icon="mind"><Linked>{[run.error, run.nextAction].filter(Boolean).map(sentence).join(" ")}</Linked></Note> : null}
      {notice ? <Note icon="mind"><Linked>{notice.rawMessage}</Linked>{waiting ? ` ${t("job.awaited")}` : ""}</Note> : null}
      {run.summary && (title || !run.after) ? <p className="sub summary">{run.summary}</p> : null}
      {run.files.length ? <Dozen name="files" className="rows" items={run.files} render={(file) => <FileRow key={file.path} file={file} />} /> : null}
      <div className="acts">
        {decideHere ? <Act look="main" big disabled={busy} onPress={keep}>{t("job.keep")}</Act> : null}
        {decideHere ? <Act look="quiet" disabled={busy} onPress={() => { void decide(Decision.DISCARD); }}>{t("job.discard")}</Act> : null}
        {run.state === JobState.KEPT && run.canUndo ? <Act disabled={busy} onPress={() => { void decide(Decision.UNDO); }}>{t("job.undo")}</Act> : null}
        {asked && (run.state === JobState.KEPT || (ready && !run.files.length)) ? <a className="textbutton" href={again} onClick={(event) => { event.preventDefault(); go(again, { data: asked }); }}>{t("job.sameAgain")}</a> : null}
        {asked && (run.state === JobState.FAILED || run.state === JobState.STOPPED || (ready && run.files.length > 0 && !decideHere)) ? <Go to={`/app/${encodeURIComponent(asked.appId)}/job`} className="mainlink">{t("act.tryAgain")}</Go> : null}
        {decideHere ? null : <Go to="/" className="textbutton">{t("needs.home")}</Go>}
      </div>
    </>
  );
}

/** One file with what changed in it, line by line. */
function FileRow({ file }: { file: FileChange }) {
  return (
    <li>
      <details className="why">
        <summary><Words name={file.path.split("/").at(-1)} note={file.path} /><span className="side"><span aria-hidden="true">{linesOf(file)}</span><span className="unseen">{t("job.lines", { added: file.linesAdded, removed: file.linesRemoved })}</span></span></summary>
        <Diff name={file.path} text={file.diff} />
      </details>
    </li>
  );
}
