import { useState } from "react";
import { publisher } from "../../api/channelManager";
import { ReleaseControls } from "../publication/ReleaseControls";
import { date, display, input, type Action, type Release, type Save } from "./ledger";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { Commit } from "./Commit";

export function ActionCard({
  a,
  release,
  save,
  canRun,
}: {
  a: Action;
  release?: Release;
  save: Save;
  canRun: boolean;
}) {
  const [inspecting, setInspecting] = useState(false);
  const [review, setReview] = useState("");
  const root = "/actions/" + encodeURIComponent(a.id);
  const due = Date.parse(a.window) <= Date.now();
  return (
    <details data-testid={selectors.operator.actionReady} className="op-card">
      <summary data-testid={selectors.operator.dueAction}>
        {display(a.kind)} · {a.rolled_count}{" "}
        <small>
          {date(a.window)} · {a.status}
          {release && " · " + release.draft_id}
        </small>
      </summary>
      {a.execution_error && <p role="alert">{a.execution_error}</p>}
      {a.execution_id && (
        <small>
          {" "}
          {i18n.t(strings.operations.deviceControlExecution)} {a.execution_id}
          {i18n.t(strings.operations.CheckItsResultBeforeRecordingComplet)}{" "}
        </small>
      )}
      {release ? (
        <ReleaseControls releaseId={release.id} lazy />
      ) : a.kind === "publish" ? (
        <p>{i18n.t(strings.operations.publicationRequiresRelease)}</p>
      ) : inspecting || (a.status === "executing" && !a.execution_id) ? (
        <>
          <p>{i18n.t(strings.operations.checkOriginalAttempt)}</p>
          <button type="button" className="btn line" onClick={() => {
            void publisher.getBrowserExecutionReview({actionId:a.id}).then(
              r => setReview(r.executionId + " · " + display(r.status)),
              () => setReview(i18n.t(strings.operations.runUnconfirmed)),
            );
          }}>{i18n.t(strings.operations.checkExecution)}</button>
          <button type="button" className="btn line" onClick={() => {
            void publisher.recoverBrowserAction({actionId:a.id}).then(
              r => setReview(i18n.t(strings.operations.runRecovered,{id:r.executionId})),
              () => setReview(i18n.t(strings.operations.runUnconfirmed)),
            );
          }}>{i18n.t(strings.operations.recoverReceipt)}</button>
          {review && <p role="status">{review}</p>}
        </>
      ) : !due ? (
        <p>{i18n.t(strings.operations.thisActionIsScheduledForLaterRefresh)}</p>
      ) : (
        <>
          {canRun && !a.execution_id && (
            <Commit
              label={i18n.t(strings.operations.startBrowserAction)}
              submit={async () => {
                setInspecting(true);
                await save(
                  root + "/dispatch-browser",
                  {},
                  i18n.t(strings.operations.browserExecutionRequestedVerifyTheOu),
                );
              }}
            >
              <label className="op-check">
                <input type="checkbox" required />
                {i18n.t(strings.operations.iApproveRunning)} {a.kind}{" "}
                {i18n.t(strings.operations.inTheAssignedBrowserNow)}{" "}
              </label>
            </Commit>
          )}
            <Commit
              testId={selectors.operator.completeButton}
              label={i18n.t(strings.operations.recordCompletion)}
              submit={(d) =>
                save(
                  root + "/complete",
                  { evidence: input(d, "evidence") },
                  i18n.t(strings.operations.completionRecorded),
                )
              }
            >
              <label>
                {" "}
                {i18n.t(strings.operations.whatConfirmsCompletion)}{" "}
                <input required name="evidence" data-testid={selectors.operator.evidenceInput} />
              </label>
            </Commit>
        </>
      )}
    </details>
  );
}
