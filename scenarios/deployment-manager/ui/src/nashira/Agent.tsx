import { AgentAccount } from "./AgentAccount";
import { storeEntry } from "./storeEntry";
import { useEffect, useState } from "react";
import { Bot, Wrench } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Folio } from "./Folio";
import { request } from "./shops";
import { SetupOptions, SetupStatus } from "./AgentSetup";
import { states, active, action, remember, type Receipt } from "./agentTask";
import { useSetupRequest } from "./useSetupRequest";
import { landingApp } from "./websiteStatus";
import "./agent.css";

type Props = {
  app: string;
  subject: string;
  label?: string;
  issues: string[];
  back: () => void;
  done: () => void;
  manual?: (issue: string) => void;
};

export function Agent(props: Props) {
  return (
    <Task
      key={JSON.stringify([props.app, props.subject, props.issues])}
      {...props}
    />
  );
}

function Task({ app, subject, label, issues, back, done, manual }: Props) {
  const tasks = Array.from(
    new Set(issues.map((s) => s.trim()).filter(Boolean)),
  );
  if (!tasks.length) tasks.push("Check deployment readiness");
  const store = storeEntry(tasks[0] ?? "");
  const storageKey = "deployment-manager.agent." + app + "." + subject;
  const [reference, setReference] = useState(() => remember(storageKey));
  const [approval, setApproval] = useState(() => crypto.randomUUID());
  const [access, setAccess] = useState(false);
  const [agent, setAgent] = useState(true);
  const [instructions, setInstructions] = useState("");
  const [selected, setSelected] = useState(tasks);
  const [draft, setDraft] = useState(false);
  const [minutes, setMinutes] = useState("10");
  const setup = useSetupRequest();
  const canCheck =
    app === landingApp && /^[a-z0-9.-]+\.[a-z]{2,63}$/.test(subject);
  const [approvedSite, setApprovedSite] = useState("");
  const checkWebsite = canCheck && approvedSite === subject;
  const [observation, setObservation] = useState<Receipt["observation"]>();
  const validTime =
    selected.length > 0 &&
    selected.length <= 32 &&
    /^([1-9]|[12][0-9]|30)$/.test(minutes);
  const cache = useQueryClient();
  const path = "agent/tasks/" + (reference || approval);
  const run = useQuery({
    queryKey: [path],
    queryFn: () => request<Receipt>(path),
    enabled: Boolean(reference),
    staleTime: 2500,
    retry: false,
    refetchInterval: (query) =>
      query.state.error
        ? false
        : active(query.state.data?.status)
          ? 3000
          : query.state.data?.setup?.status === "requested"
            ? 15000
            : false,
  });
  const submit = useMutation({
    mutationFn: (stop: boolean) =>
      request<Receipt>(
        path,
        stop
          ? {}
          : {
              app,
              subject,
              issues: selected,
              instructions: instructions.trim(),
              draft,
              minutes: Number(minutes),
              ...setup.body,
              ...(checkWebsite ? { check_website: true } : {}),
            },
        stop ? "DELETE" : "POST",
      ),
    retry: false,
    onSuccess: (result) => {
      void cache.cancelQueries({ queryKey: [path] });
      cache.setQueryData([path], result);
      if (result.observation) setObservation(result.observation);
      if (!reference) setReference(approval);
    },
  });
  const receipt = run.data;
  const error = submit.error || run.error;
  const busy = submit.isPending;
  function edit() {
    if (submit.isError) {
      setApproval(crypto.randomUUID());
      remember(storageKey, "");
      submit.reset();
    }
  }

  useEffect(() => {
    document.querySelector("[data-rcl-app-shell-main]")?.scrollTo?.(0, 0);
  }, [access, reference]);

  return (
    <Folio
      page="help"
      title="Resolve issues"
      sub={
        store
          ? (subject.split(" · ")[0] ?? subject) + " · " + store.destination
          : (label ?? subject)
      }
      back={back}
      backLabel="Back"
    >
      <div className="ws-help">
        {error && <p role="alert">{error.message}</p>}
        {reference ? (
          <>
            {receipt && (
              <div role="status">
                <h2>{states[receipt.status] ?? "Run status unconfirmed"}</h2>
                {active(receipt.status) && (
                  <progress
                    aria-label="Run progress"
                    value={receipt.progress || undefined}
                    max={100}
                  />
                )}
                <div className="wh-summary">
                  <b>Agent Manager run</b>
                  <p>{receipt.run_id}</p>
                  {receipt.review_url && (
                    <a
                      className="b"
                      href={receipt.review_url}
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      Review run in Agent Manager ↗
                    </a>
                  )}
                  <p className="wh-note">
                    {receipt.files} {receipt.files === 1 ? "file" : "files"}{" "}
                    changed in the sandbox. Check the release again after
                    reviewing the result.
                  </p>
                </div>
              </div>
            )}
            {observation && (
              <section className="wh-summary">
                <b>Public check sent to the agent</b>
                <p>
                  {observation.domain} ·{" "}
                  {new Date(observation.checked_at).toLocaleString()}
                </p>
                <ul>
                  <li>Homepage · {observation.homepage || "No response"}</li>
                  <li>
                    Website · {observation.ui || "No response"} ·{" "}
                    {observation.ui_ready ? "Ready" : "Readiness unconfirmed"}
                  </li>
                  <li>
                    API · {observation.api || "No response"} ·{" "}
                    {observation.api_ready ? "Ready" : "Readiness unconfirmed"}
                  </li>
                </ul>
              </section>
            )}
            <AgentAccount tasks={tasks} manual={manual} />
            {receipt?.setup && (
              <SetupStatus setup={receipt.setup} back={back} />
            )}
            {run.isLoading && <p role="status">Checking your run…</p>}
            <div className="wh-flex">
              {receipt &&
                (active(receipt.status) || receipt.status === "parked") && (
                  <button
                    className="b"
                    disabled={busy}
                    onClick={() => submit.mutate(true)}
                  >
                    Stop task
                  </button>
                )}
              <button
                className="b"
                disabled={run.isFetching || busy}
                onClick={() => {
                  submit.reset();
                  void run.refetch();
                }}
              >
                Refresh status
              </button>
              <button className="b pri" onClick={done}>
                Return to deployment
              </button>
              {(error || (receipt && !active(receipt.status))) && (
                <button
                  className="b"
                  disabled={busy}
                  onClick={() => {
                    remember(storageKey, "");
                    setReference(null);
                    setApproval(crypto.randomUUID());
                    setAccess(false);
                    submit.reset();
                  }}
                >
                  Plan another task
                </button>
              )}
            </div>
          </>
        ) : (
          <>
            {agent && (
              <div className="milestones">
                <button
                  disabled={busy}
                  aria-current={!access ? "step" : undefined}
                  onClick={() => setAccess(false)}
                >
                  1 · Tasks
                </button>
                <button
                  disabled={!selected.length || busy}
                  aria-current={access ? "step" : undefined}
                  onClick={() => setAccess(true)}
                >
                  2 · Access &amp; limit
                </button>
              </div>
            )}
            {!access ? (
              <>
                <div
                  className="wh-tabs"
                  role="group"
                  aria-label="Who makes the changes"
                >
                  <button
                    className="b"
                    aria-pressed={agent}
                    onClick={() => setAgent(true)}
                  >
                    <Bot size={18} /> Ask an agent
                  </button>
                  <button
                    className="b"
                    aria-pressed={!agent}
                    onClick={() => setAgent(false)}
                  >
                    <Wrench size={17} /> Do it myself
                  </button>
                </div>
                <p className="wh-note" style={{ marginTop: 14 }}>
                  {agent
                    ? "Check the actions you want to delegate. You’ll handle the rest."
                    : "Return to the setup screen to make your changes."}
                </p>
                {tasks.map((issue) => {
                  const byAgent = agent && selected.includes(issue);
                  const entry = storeEntry(issue);
                  const title = entry?.requirement ?? issue;
                  return (
                    <div key={issue} className="wh-item">
                      {agent && (
                        <input
                          type="checkbox"
                          aria-label={"Delegate " + title}
                          checked={byAgent}
                          onChange={() => {
                            edit();
                            setSelected(
                              byAgent
                                ? selected.filter((s) => s !== issue)
                                : [...selected, issue],
                            );
                          }}
                        />
                      )}
                      <div>
                        <b>{title}</b>
                        <div className="wh-note">
                          {byAgent ? "Agent" : "You"} ·{" "}
                          {!byAgent && entry ? entry.detail : action(title)}
                        </div>
                      </div>
                      {!byAgent && manual && (
                        <button className="b" onClick={() => manual(issue)}>
                          Open setup
                        </button>
                      )}
                    </div>
                  );
                })}
                <AgentAccount tasks={tasks} manual={manual} />
                {agent && (
                  <>
                    <label style={{ display: "block", marginTop: 18 }}>
                      <b>Instructions for the agent</b> (optional)
                      <textarea
                        rows={2}
                        value={instructions}
                        maxLength={2000}
                        onChange={(e) => {
                          edit();
                          setInstructions(e.target.value);
                        }}
                        placeholder="What should stay the same? Add any background or constraints."
                      />
                    </label>
                    <p className="wh-note">
                      Leave out passwords and keys. Instructions can’t expand
                      the approved scope.
                    </p>
                  </>
                )}
                <div className="dbtn">
                  {agent ? (
                    <button
                      className="b pri"
                      disabled={!selected.length}
                      onClick={() => setAccess(true)}
                    >
                      Review access →
                    </button>
                  ) : (
                    <button className="b pri" onClick={back}>
                      Back to setup
                    </button>
                  )}
                  {agent && (
                    <button className="b" onClick={back}>
                      Cancel
                    </button>
                  )}
                </div>
              </>
            ) : (
              <>
                <h2>Access for this task</h2>
                <p className="wh-note">
                  The agent can inspect the workspace in a protected sandbox.
                </p>
                <label className="wh-flex" style={{ minHeight: 44 }}>
                  <input
                    type="checkbox"
                    checked={draft}
                    disabled={busy}
                    onChange={(e) => {
                      edit();
                      setDraft(e.target.checked);
                    }}
                  />
                  <span style={{ flex: 1 }}>
                    Draft changes to {app} for my review
                  </span>
                </label>

                <div className="wh-cap">
                  <label>
                    <b>Run time (min)</b>
                    <input
                      inputMode="numeric"
                      value={minutes}
                      disabled={busy}
                      onChange={(e) => {
                        edit();
                        setMinutes(e.target.value);
                      }}
                      aria-invalid={!validTime}
                    />
                  </label>
                  <p className="wh-note">
                    Up to 20 turns or 100,000 weighted tokens. Agent Manager
                    usage limits still apply.
                  </p>
                </div>
                {canCheck && (
                  <fieldset className="wh-setup" disabled={busy}>
                    <legend>Public website</legend>
                    <label className="wh-flex">
                      <input
                        type="checkbox"
                        checked={checkWebsite}
                        onChange={(event) => {
                          edit();
                          setApprovedSite(event.target.checked ? subject : "");
                        }}
                      />
                      <span>Check {subject} for this task</span>
                    </label>
                    <p className="wh-note">
                      Deployment Manager checks the homepage and both health
                      endpoints anonymously. The agent gets the status codes and
                      readiness results and stays offline.
                    </p>
                  </fieldset>
                )}
                <SetupOptions setup={setup} busy={busy} edit={edit} />
                {!validTime && (
                  <p role="alert">
                    {selected.length > 32
                      ? "Select up to 32 issues."
                      : "Choose a run time from 1 to 30 minutes."}
                  </p>
                )}
                <div className="wh-summary">
                  <b>
                    {selected.length} delegated ·{" "}
                    {tasks.length - selected.length} manual
                  </b>
                  <p className="wh-note">
                    {draft ? "Draft only" : "Read only"} · Nothing is applied or
                    published automatically.
                  </p>
                  {checkWebsite && (
                    <p className="wh-note">One public check of {subject}</p>
                  )}
                  {setup.steps.length > 0 && (
                    <p className="wh-note">
                      {setup.steps.length} requested from the operator.{" "}
                      {setup.description} No payment authorized.
                    </p>
                  )}
                  <details>
                    <summary>Task details</summary>
                    <ul>
                      {selected.map((s) => (
                        <li key={s}>{s}</li>
                      ))}
                    </ul>
                    {instructions}
                  </details>
                </div>
                <div className="wh-flex">
                  <button
                    className="b pri"
                    disabled={!validTime || !!setup.problem || busy}
                    onClick={() => {
                      remember(storageKey, approval);
                      submit.mutate(false);
                    }}
                  >
                    {busy
                      ? "Requesting task…"
                      : submit.isError
                        ? "Retry task"
                        : setup.steps.length
                          ? "Approve task & ask operator"
                          : "Approve task"}
                  </button>
                  <button className="b" disabled={busy} onClick={back}>
                    Cancel
                  </button>
                </div>
              </>
            )}
          </>
        )}
      </div>
    </Folio>
  );
}
