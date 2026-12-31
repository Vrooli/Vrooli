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
      {!due ? (
        <p>{i18n.t(strings.operations.thisActionIsScheduledForLaterRefresh)}</p>
      ) : (
        <>
          {canRun && !a.execution_id && (
            <Commit
              label={i18n.t(strings.operations.startBrowserAction)}
              submit={() =>
                save(
                  root + "/dispatch-browser",
                  {},
                  i18n.t(strings.operations.browserExecutionRequestedVerifyTheOu),
                )
              }
            >
              <label className="op-check">
                <input type="checkbox" required />
                {i18n.t(strings.operations.iApproveRunning)} {a.kind}{" "}
                {i18n.t(strings.operations.inTheAssignedBrowserNow)}{" "}
              </label>
            </Commit>
          )}
          {release ? (
            <Commit
              label={i18n.t(strings.operations.recordRelease)}
              submit={(d) =>
                save(
                  root + "/complete-release",
                  Object.fromEntries(d),
                  i18n.t(strings.operations.releaseRecorded),
                )
              }
            >
              <label>
                {" "}
                {i18n.t(strings.operations.platformPostID)} <input required name="platform_post_id" />
              </label>
              <label>
                {" "}
                {i18n.t(strings.operations.publishedAddress)}{" "}
                <input required type="url" pattern="https://.+" name="published_url" />
              </label>
              <label>
                {" "}
                {i18n.t(strings.operations.firstComment)}{" "}
                <select name="first_comment_status">
                  <option value="not_requested">{i18n.t(strings.operations.notRequested)}</option>
                  <option value="posted">{i18n.t(strings.operations.posted)}</option>
                  <option value="failed">{i18n.t(strings.operations.failed)}</option>
                </select>
              </label>
              <label>
                {" "}
                {i18n.t(strings.operations.commentEvidence)} <input name="first_comment_evidence" />
              </label>
            </Commit>
          ) : (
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
          )}
        </>
      )}
    </details>
  );
}
