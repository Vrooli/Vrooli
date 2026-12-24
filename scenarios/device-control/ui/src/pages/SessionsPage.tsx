import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Eye, MessageSquare, Play, RefreshCw, Send, ShieldOff } from "lucide-react";

import {
  actAgentSession,
  agentSessionKeys,
  controlAgentSession,
  createAgentSession,
  listAgentSessions,
  observeAgentSession,
  runAgentSession,
  steerAgentSession,
  type AgentSession,
  type AgentSessionActionOutcome,
  type AgentSessionObservationItem,
} from "../api/agentSessions";
import { Failure, Loading } from "../components/Feedback";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { useTranslation } from "../i18n";
import "./sessions.css";

function parseContext(raw: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const part of raw.split(",")) {
    const trimmed = part.trim();
    if (!trimmed) continue;
    const separator = trimmed.indexOf("=");
    if (separator <= 0) continue;
    const key = trimmed.slice(0, separator).trim();
    const value = trimmed.slice(separator + 1).trim();
    if (key && value) out[key] = value;
  }
  return out;
}

function parseModalities(raw: string): string[] {
  return raw
    .split(",")
    .map((item) => item.trim())
    .filter(Boolean);
}

export default function SessionsPage() {
  const { t } = useTranslation();
  const labels = strings.pages.sessions;
  const queryClient = useQueryClient();
  const [selectedID, setSelectedID] = useState("");
  const [deviceID, setDeviceID] = useState("");
  const [goal, setGoal] = useState("");
  const [context, setContext] = useState("");
  const [modalities, setModalities] = useState("state,semantics");
  const [packageName, setPackageName] = useState("");
  const [steering, setSteering] = useState("");
  const [actionJSON, setActionJSON] = useState('{"kind":"wait"}');
  const [inlineImage, setInlineImage] = useState(false);
  const [lastOutcomes, setLastOutcomes] = useState<AgentSessionActionOutcome[]>([]);
  const [actionError, setActionError] = useState<Error | null>(null);

  const sessions = useQuery({
    queryKey: agentSessionKeys.all,
    queryFn: ({ signal }) => listAgentSessions(signal),
    refetchInterval: (query) =>
      query.state.data?.some((item) => item.active_run_id) ? 1000 : false,
  });
  const items = useMemo(() => sessions.data ?? [], [sessions.data]);
  const selected: AgentSession | undefined =
    items.find((item) => item.id === selectedID) ?? items[0];

  useEffect(() => {
    if (!selectedID && items.length > 0) setSelectedID(items[0]!.id);
  }, [items, selectedID]);

  const updateSession = (session: AgentSession) => {
    queryClient.setQueryData<AgentSession[]>(agentSessionKeys.all, (current = []) =>
      current.map((item) => (item.id === session.id ? session : item)),
    );
    void queryClient.invalidateQueries({ queryKey: agentSessionKeys.all });
  };

  const create = useMutation({
    mutationFn: () =>
      createAgentSession({
        device_id: deviceID.trim(),
        goal: goal.trim(),
        context: parseContext(context),
        modalities: parseModalities(modalities),
      }),
    onSuccess: (session) => {
      setSelectedID(session.id);
      setGoal("");
      setContext("");
      void queryClient.invalidateQueries({ queryKey: agentSessionKeys.all });
    },
  });

  const observe = useMutation({
    mutationFn: (session: AgentSession) =>
      observeAgentSession(session.id, {
        modalities: parseModalities(modalities),
        package: packageName.trim() || undefined,
        inline_image: inlineImage,
      }),
    onSuccess: ({ session }) => updateSession(session),
  });

  const steer = useMutation({
    mutationFn: (session: AgentSession) => steerAgentSession(session.id, steering.trim()),
    onSuccess: (session) => {
      setSteering("");
      updateSession(session);
    },
  });

  const control = useMutation({
    mutationFn: ({
      session,
      action,
    }: {
      session: AgentSession;
      action: "pause" | "resume" | "cancel" | "take-over" | "release";
    }) => controlAgentSession(session.id, action),
    onSuccess: updateSession,
  });

  const run = useMutation({
    mutationFn: ({ session, dryRun }: { session: AgentSession; dryRun: boolean }) =>
      runAgentSession(session.id, session.revision, dryRun),
    onSuccess: updateSession,
  });

  const act = useMutation({
    mutationFn: async (session: AgentSession) => {
      setActionError(null);
      let parsed: unknown;
      try {
        parsed = JSON.parse(actionJSON);
      } catch (error) {
        throw new Error(labels.invalidActionJSON + ": " + (error as Error).message);
      }
      const actions = Array.isArray(parsed)
        ? (parsed as Array<{ kind: string; target?: string; arguments?: Record<string, unknown> }>)
        : [parsed as { kind: string; target?: string; arguments?: Record<string, unknown> }];
      return actAgentSession(session.id, actions, session.revision);
    },
    onSuccess: (result) => {
      setLastOutcomes(result.outcomes);
      updateSession(result.session);
    },
    onError: (error) => setActionError(error as Error),
  });

  const busy =
    create.isPending ||
    observe.isPending ||
    steer.isPending ||
    control.isPending ||
    run.isPending ||
    act.isPending;

  return (
    <div className="stack sessions" data-testid={selectors.pages.sessions}>
      <div className="row wrap sessions-title">
        <div className="grow">
          <h1>
            <MessageSquare size={26} aria-hidden /> {t(labels.title)}
          </h1>
          <p className="muted">{t(labels.subtitle)}</p>
        </div>
        <button type="button" className="ghost" onClick={() => void sessions.refetch()}>
          <RefreshCw size={16} aria-hidden /> {t(labels.refresh)}
        </button>
      </div>

      <Failure
        error={sessions.error}
        heading={t(labels.errorSessions)}
        retry={() => void sessions.refetch()}
      />
      <Failure error={create.error} />

      <section className="panel" aria-labelledby="sessions-create-title">
        <h2 id="sessions-create-title">{t(labels.createTitle)}</h2>
        <div className="sessions-form">
          <label>
            {t(labels.device)}
            <input
              value={deviceID}
              placeholder="host-desktop"
              onChange={(event) => setDeviceID(event.target.value)}
            />
          </label>
          <label>
            {t(labels.goal)}
            <input value={goal} onChange={(event) => setGoal(event.target.value)} />
          </label>
          <label>
            {t(labels.context)}
            <input
              value={context}
              placeholder="platform=linux,app=chromium"
              onChange={(event) => setContext(event.target.value)}
            />
          </label>
          <label>
            {t(labels.modalities)}
            <input value={modalities} onChange={(event) => setModalities(event.target.value)} />
          </label>
          <button
            type="button"
            className="primary"
            disabled={busy || !deviceID.trim()}
            onClick={() => create.mutate()}
          >
            {t(labels.create)}
          </button>
        </div>
      </section>

      {sessions.isPending ? (
        <Loading />
      ) : items.length === 0 ? (
        <p className="muted">{t(labels.empty)}</p>
      ) : (
        <div className="sessions-layout">
          <section className="panel" aria-labelledby="sessions-list-title">
            <h2 id="sessions-list-title">{t(labels.listTitle)}</h2>
            <div className="sessions-list">
              {items.map((item) => (
                <button
                  type="button"
                  key={item.id}
                  className={selected?.id === item.id ? "sessions-item active" : "sessions-item"}
                  onClick={() => setSelectedID(item.id)}
                >
                  <strong>{item.goal || item.device_id}</strong>
                  <small className="muted">
                    {item.device_id} · {item.state} · r{item.revision}
                  </small>
                </button>
              ))}
            </div>
          </section>

          {selected && (
            <section className="panel sessions-detail" aria-labelledby="sessions-detail-title">
              <div className="row wrap">
                <h2 id="sessions-detail-title" className="grow">
                  {selected.goal || selected.device_id}
                </h2>
                <span className="sessions-pill" data-state={selected.state}>
                  {selected.state}
                </span>
                <small className="muted">r{selected.revision}</small>
              </div>
              <p className="muted">
                {selected.device_id}
                {selected.context
                  ? " · " +
                    Object.entries(selected.context)
                      .map(([key, value]) => `${key}=${value}`)
                      .join(",")
                  : ""}
                {" · "}
                {selected.modalities.join(",")}
              </p>

              <div className="row wrap">
                <button
                  type="button"
                  className="primary"
                  disabled={busy}
                  onClick={() => observe.mutate(selected)}
                >
                  <Eye size={15} aria-hidden /> {t(labels.observe)}
                </button>
                <button
                  type="button"
                  disabled={busy || !selected.goal}
                  onClick={() => run.mutate({ session: selected, dryRun: true })}
                >
                  <Play size={15} aria-hidden /> {t(labels.runDry)}
                </button>
                {selected.state === "active" && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => control.mutate({ session: selected, action: "pause" })}
                  >
                    {t(labels.pause)}
                  </button>
                )}
                {(selected.state === "paused" || selected.state === "suspended") && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => control.mutate({ session: selected, action: "resume" })}
                  >
                    {t(labels.resume)}
                  </button>
                )}
                {selected.state !== "taken_over" && selected.state !== "cancelled" && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => control.mutate({ session: selected, action: "take-over" })}
                  >
                    <ShieldOff size={15} aria-hidden /> {t(labels.takeOver)}
                  </button>
                )}
                {selected.state === "taken_over" && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => control.mutate({ session: selected, action: "release" })}
                  >
                    {t(labels.release)}
                  </button>
                )}
                {selected.state !== "cancelled" && (
                  <button
                    type="button"
                    className="ghost"
                    disabled={busy}
                    onClick={() => control.mutate({ session: selected, action: "cancel" })}
                  >
                    {t(labels.cancel)}
                  </button>
                )}
              </div>

              <div className="sessions-form compact">
                <label>
                  {t(labels.package)}
                  <input
                    value={packageName}
                    placeholder="com.example.app"
                    onChange={(event) => setPackageName(event.target.value)}
                  />
                </label>
                <label className="sessions-check">
                  <input
                    type="checkbox"
                    checked={inlineImage}
                    onChange={(event) => setInlineImage(event.target.checked)}
                  />
                  {t(labels.inlineImage)}
                </label>
              </div>

              <Failure error={observe.error} />
              {selected.last_observation && (
                <div className="sessions-observation">
                  <h3>{t(labels.observation)}</h3>
                  {selected.last_observation.modalities.map((item) => (
                    <ObservationRow key={item.modality} item={item} />
                  ))}
                </div>
              )}

              <div className="sessions-form">
                <label>
                  {t(labels.steering)}
                  <input
                    value={steering}
                    onChange={(event) => setSteering(event.target.value)}
                    placeholder="Also verify the setting persists"
                  />
                </label>
                <button
                  type="button"
                  disabled={busy || !steering.trim()}
                  onClick={() => steer.mutate(selected)}
                >
                  <Send size={15} aria-hidden /> {t(labels.steer)}
                </button>
              </div>
              {selected.steering && selected.steering.length > 0 && (
                <ul className="sessions-steering">
                  {selected.steering.map((item, index) => (
                    <li key={`${item.at}-${index}`}>
                      {item.instruction}
                      <small className="muted">
                        {" "}
                        {item.consumed_at ? t(labels.consumed) : t(labels.pending)}
                      </small>
                    </li>
                  ))}
                </ul>
              )}
              <Failure error={steer.error} />

              <div className="sessions-form">
                <label>
                  {t(labels.actions)}
                  <textarea
                    rows={2}
                    value={actionJSON}
                    onChange={(event) => setActionJSON(event.target.value)}
                    placeholder='{"kind":"semantic-target","target":"Settings"}'
                  />
                </label>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => act.mutate(selected)}
                >
                  {t(labels.act)}
                </button>
              </div>
              <Failure error={actionError} />
              {lastOutcomes.length > 0 && (
                <ul className="sessions-outcomes">
                  {lastOutcomes.map((outcome) => (
                    <li key={`${outcome.index}-${outcome.at}`}>
                      {outcome.index}: {outcome.kind} — {outcome.status}
                      {outcome.message ? ` (${outcome.message})` : ""}
                    </li>
                  ))}
                </ul>
              )}
              <Failure error={act.error ?? control.error ?? run.error} />

              {selected.runs && selected.runs.length > 0 && (
                <div className="sessions-runs">
                  <h3>{t(labels.runs)}</h3>
                  {selected.runs.map((item) => (
                    <p key={item.id}>
                      <strong>{item.state}</strong> · {item.goal}
                      <small className="muted">
                        {" "}
                        {item.duration_ms ?? 0} ms · {item.planner_calls} planner ·{" "}
                        {item.inference_calls} inference
                      </small>
                    </p>
                  ))}
                </div>
              )}
            </section>
          )}
        </div>
      )}
    </div>
  );
}

function ObservationRow({ item }: { item: AgentSessionObservationItem }) {
  const { t } = useTranslation();
  const labels = strings.pages.sessions;
  return (
    <details className="sessions-modality">
      <summary>
        <strong>{item.modality}</strong> · {item.status}
        {item.reason ? <span className="muted"> — {item.reason}</span> : null}
      </summary>
      {item.data && (
        <pre>{JSON.stringify(item.data, null, 2).slice(0, 4000)}</pre>
      )}
      {item.next_action && <small className="muted">{t(labels.nextAction)}: {item.next_action}</small>}
    </details>
  );
}
