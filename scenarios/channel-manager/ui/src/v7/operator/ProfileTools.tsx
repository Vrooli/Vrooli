import { ReleaseControls } from "../publication/ReleaseControls";
import { useState } from "react";
import { Activity, CheckCircle2 } from "lucide-react";
import { date, display, input, type Ledger, type Profile, type Save } from "./ledger";
import { ActionCard } from "./ActionCard";
import { FormatCheck } from "./FormatCheck";
import { ProfileForm } from "./ProfileForm";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { Commit } from "./Commit";

export function ProfileTools({ ledger, current, save }: { ledger: Ledger; current: Profile; save: Save }) {
  const [tab, setTab] = useState("Queue");
  const platform = ledger.platforms[current.platform_id];
  const automation = ledger.automation?.[current.id];
  const root = "/identities/" + encodeURIComponent(current.id);
  const programs = Object.values(ledger.programs || {}).filter((x) => x.platform_id === current.platform_id);
  const actions = Object.values(ledger.actions || {})
    .filter((x) => x.identity_id === current.id && ["scheduled", "due", "executing"].includes(x.status))
    .sort((a, b) => a.window.localeCompare(b.window));
  const releases = Object.values(ledger.releases || {}).filter((x) => x.identity_id === current.id);
  const retired = current.status === "retired";
  const kinds =
    (current.status === "warming" ? programs[0]?.phases[0]?.allowed : platform?.action_kinds)?.filter(
      (x) => x !== "publish",
    ) || [];
  const events = (ledger.activity_events || [])
    .filter((x) => x.identity_id === current.id)
    .sort((a, b) => b.occurred_at.localeCompare(a.occurred_at));
  return (
    <>
      <div className="op-head">
        <Activity />
        <div className="grow">
          <strong>{current.display_label || current.handle || current.id}</strong>
          <small>
            {current.platform_id} · {current.status} · {platform?.daily_ceiling}{" "}
            {i18n.t(strings.operations.actionsPerDay)}{" "}
          </small>
        </div>
      </div>
      <div className="tabs">
        {(["Queue", "Releases", "Profile", "History"] as const).map((t) => (
          <button type="button" key={t} className="btn" aria-pressed={tab === t} onClick={() => setTab(t)}>
            {i18n.t(strings.operations[t])}
          </button>
        ))}
      </div>
      {tab === "Queue" && (
        <>
          <h3>
            {actions.length
              ? i18n.t(strings.operations.pending, { total: actions.length })
              : i18n.t(strings.operations.noPendingActions)}
          </h3>
          {actions.map((a) => (
            <ActionCard
              key={a.id}
              a={a}
              release={releases.find((r) => r.action_id === a.id)}
              save={save}
              canRun={!retired && !platform?.manual_handoff_only && current.purpose !== "personal" && !!automation?.enabled_kinds.includes(a.kind)}
            />
          ))}
          {!retired && (
            <>
              {kinds.length > 0 && (
                <Commit
                  testId={selectors.operator.queueButton}
                  label={i18n.t(strings.operations.queueManualAction)}
                  submit={(d) =>
                    save(
                      "/actions",
                      {
                        identity_id: current.id,
                        kind: input(d, "kind"),
                        seed: Date.now(),
                      },
                      i18n.t(strings.operations.actionQueued),
                    )
                  }
                >
                  <label>
                    {" "}
                    {i18n.t(strings.operations.nextAction)}{" "}
                    <select name="kind">
                      {kinds.map((k) => (
                        <option key={k}>{k}</option>
                      ))}
                    </select>
                  </label>
                </Commit>
              )}
              {programs.map((p) => (
                <details key={p.id}>
                  <summary data-testid={selectors.operator.program}>
                    {i18n.t(strings.operations.warmingProgram)} {display(p.id)}
                  </summary>
                  <p>
                    {i18n.t(strings.operations.allowedActionsInclude)}{" "}
                    {p.phases.flatMap((phase) => phase.allowed).join(", ")}.
                  </p>
                  <small>
                    {p.provenance.confidence} {i18n.t(strings.operations.RevisitAfter)}{" "}
                    {p.provenance.revisit_trigger}
                  </small>
                  {p.preconditions.map((c) => (
                    <small key={c}>
                      {display(c)} ·{" "}
                      {current.attestations?.[c]
                        ? i18n.t(strings.operations.confirmed)
                        : i18n.t(strings.operations.unconfirmed)}
                    </small>
                  ))}
                  {current.status === "warming" ? (
                    <p data-testid={selectors.operator.identityReady}>
                      {i18n.t(strings.operations.warmingInProgress)}
                    </p>
                  ) : (
                    <button
                      type="button"
                      className="btn line"
                      data-testid={selectors.operator.start}
                      disabled={p.preconditions.some((c) => !current.attestations?.[c])}
                      onClick={() =>
                        void save(
                          root + "/start",
                          { program_id: p.id },
                          i18n.t(strings.operations.warmingStarted),
                        )
                      }
                    >
                      {" "}
                      {i18n.t(strings.operations.startWarming)}{" "}
                    </button>
                  )}
                </details>
              ))}
              <details>
                <summary data-testid={selectors.operator.reach}>
                  {i18n.t(strings.operations.recordReach)}
                </summary>
                {(ledger.flags?.[current.id] || []).map((f, i) => (
                  <small key={i}>
                    {f.Metric} · {f.Value} {i18n.t(strings.operations.againstABaselineOf)} {f.Baseline}
                  </small>
                ))}
                <Commit
                  testId={selectors.operator.observeButton}
                  label={i18n.t(strings.operations.saveObservation)}
                  submit={(d) =>
                    save(
                      root + "/observations",
                      { metric: "reach", value: Number(d.get("reach")) },
                      i18n.t(strings.operations.reachRecorded),
                    )
                  }
                >
                  <label>
                    {" "}
                    {i18n.t(strings.operations.peopleReached)}{" "}
                    <input
                      required
                      type="number"
                      name="reach"
                      data-testid={selectors.operator.reachInput}
                      min="0"
                    />
                  </label>
                </Commit>
              </details>
            </>
          )}
        </>
      )}
      {tab === "Releases" && (
        <>
          <small> {i18n.t(strings.operations.contentDeskReleasesAppearHereRecordP)} </small>
          {!releases.length && <b>{i18n.t(strings.operations.noReleasesYet)}</b>}
          {releases.map((r) => (
            <details key={r.id}>
              <summary>
                {r.draft_id} · {r.status}
              </summary>
              <ReleaseControls releaseId={r.id} lazy />
              <small>
                {i18n.t(strings.operations.contentDeskDelivery)}{" "}
                {r.delivery_status || i18n.t(strings.operations.awaitingPublication)}
              </small>
              {Object.values(ledger.metric_samples || {})
                .filter((m) => m.release_id === r.id)
                .map((m, i) => (
                  <small key={i}>
                    {m.metric} · {m.value} · {m.delivery_status}
                  </small>
                ))}
              {r.published_url && (
                <Commit
                  label={i18n.t(strings.operations.recordAndSendToContentDesk)}
                  submit={(d) =>
                    save(
                      "/releases/" + encodeURIComponent(r.id) + "/metrics",
                      {
                        sample_id: input(d, "sample"),
                        metric: input(d, "metric"),
                        value: Number(d.get("value")),
                      },
                      i18n.t(strings.operations.measurementRecordedCheckDeliveryStat),
                    )
                  }
                >
                  <label>
                    {" "}
                    {i18n.t(strings.operations.sampleReference)} <input name="sample" required />
                  </label>
                  <div className="op-grid">
                    <label>
                      {" "}
                      {i18n.t(strings.operations.metric)} <input required name="metric" />
                    </label>
                    <label>
                      {" "}
                      {i18n.t(strings.operations.value)} <input type="number" name="value" min="0" required />
                    </label>
                  </div>
                </Commit>
              )}
            </details>
          ))}
          {platform && (platform.post_types?.length ?? 0) > 0 && <FormatCheck platform={platform} />}
        </>
      )}
      {tab === "Profile" && (
        <>
          <small>
            {current.purpose} · {current.environment_ref} · {current.automation_mode}
          </small>
          {!retired && (
            <>
              <details>
                <summary>{i18n.t(strings.operations.editProfile)}</summary>
                <ProfileForm ledger={ledger} current={current} save={save} />
              </details>
              <details>
                <summary>
                  {i18n.t(strings.operations.deviceControl)}{" "}
                  {automation?.profile_key || i18n.t(strings.operations.manual)}
                </summary>
                {platform?.manual_handoff_only || current.purpose === "personal" || !kinds.length ? (
                  <p>{i18n.t(strings.operations.thisPlatformAllowsManualHandoffsOnly)}</p>
                ) : !current.d009_acceptance_ref || current.automation_mode !== "operator-gated" ? (
                  <p>{i18n.t(strings.operations.noVerifiedBrowser)}</p>
                ) : (
                  <Commit
                    label={i18n.t(strings.operations.assignBrowser)}
                    submit={(d) =>
                      save(
                        root + "/automation",
                        {
                          consumer_profile_key: "operator-account",
                          session_profile_ref: input(d, "session"),
                          workflow_ref: input(d, "workflow"),
                          enabled_action_kinds: [input(d, "action")],
                          operator_note: input(d, "note"),
                        },
                        i18n.t(strings.operations.assignmentSavedEachRunRequiresApprov),
                      )
                    }
                  >
                    <small> {i18n.t(strings.operations.thisReplacesTheAssignmentForThisProf)} </small>
                    <label>
                      {" "}
                      {i18n.t(strings.operations.sessionProfileReference)} <input required name="session" />
                    </label>
                    <label>
                      {" "}
                      {i18n.t(strings.operations.workflowReference)} <input required name="workflow" pattern=".+@[1-9][0-9]*" placeholder={i18n.t(strings.operations.pinnedWorkflow)} />
                    </label>
                    <label>
                      {" "}
                      {i18n.t(strings.operations.allowedAction)}{" "}
                      <select name="action">
                        {kinds.map((k) => (
                          <option key={k}>{k}</option>
                        ))}
                      </select>
                    </label>
                    <label>
                      {" "}
                      {i18n.t(strings.operations.operatorNote)} <input name="note" />
                    </label>
                  </Commit>
                )}
              </details>
              <details>
                <summary>{i18n.t(strings.operations.retireProfile)}</summary>
                <Commit
                  label={i18n.t(strings.operations.retirePermanently)}
                  submit={() =>
                    save(root + "/retire", {}, i18n.t(strings.operations.profileRetiredHistoryRetained))
                  }
                >
                  <label className="op-check">
                    <input type="checkbox" required /> {i18n.t(strings.operations.retire)}{" "}
                    {current.handle || current.id} {i18n.t(strings.operations.andStopQueuingNewWork)}{" "}
                  </label>
                </Commit>
              </details>
            </>
          )}
        </>
      )}
      {tab === "History" &&
        (!events.length ? (
          <p>{i18n.t(strings.operations.noActivityYet)}</p>
        ) : (
          events.map((event) => (
            <div className="op-event" key={event.id}>
              <CheckCircle2 />
              <div>
                <b>{display(event.event_type)}</b>
                <small>
                  {date(event.occurred_at)} · {event.actor_type}
                </small>
              </div>
            </div>
          ))
        ))}
    </>
  );
}
