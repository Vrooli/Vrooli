import { useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Eye, MessageSquare, Play, RefreshCw, Send, ShieldOff } from "lucide-react";

import {
  actAgentSession,
  agentSessionKeys,
  controlAgentSession,
  createAgentSession,
  followAgentSession,
  listAgentSessionSkills,
  listAgentSessions,
  observeAgentSession,
  runAgentSession,
  runAgentSessionSkill,
  steerAgentSession,
  switchAgentSessionRuntime,
  type AgentSession,
  type AgentSessionActionOutcome,
  type AgentSessionObservationEvent,
  type AgentSessionObservationItem,
  type AgentSessionSkill,
  type DeviceSkillParameter,
} from "../api/agentSessions";
import { Failure, Loading } from "../components/Feedback";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { useTranslation } from "../i18n";
import { SetupTasks } from "./SetupTasks";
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

const OBSERVATION_PREFERENCES = [
  "semantic-first",
  "image-first",
  "semantic-only",
  "image-only",
] as const;

const PLANNING_MODES = ["automatic", "direct", "decide_accurate_controller"] as const;

const INFERENCE_PROFILES = ["local-only", "local-first", "cheap-first", "quality-first"] as const;

type SkillFieldValue = string | boolean;

type SkillArgumentError =
  | { issue: "required"; name: string }
  | { issue: "select"; name: string }
  | { issue: "integer"; name: string };

function initialSkillValues(skill: AgentSessionSkill): Record<string, SkillFieldValue> {
  const values: Record<string, SkillFieldValue> = {};
  for (const parameter of skill.parameters ?? []) {
    if (parameter.type === "boolean") {
      values[parameter.name] = parameter.default === true;
    } else if (parameter.default !== undefined) {
      values[parameter.name] = String(parameter.default);
    } else {
      values[parameter.name] = "";
    }
  }
  return values;
}

function parseSkillArguments(
  skill: AgentSessionSkill,
  values: Record<string, SkillFieldValue>,
): { arguments?: Record<string, unknown>; error?: SkillArgumentError } {
  const parsed: Record<string, unknown> = {};
  for (const parameter of skill.parameters ?? []) {
    const raw = values[parameter.name];
    if (parameter.type === "boolean") {
      parsed[parameter.name] = raw === true;
      continue;
    }
    const text = typeof raw === "string" ? raw.trim() : "";
    if (!text) {
      if (parameter.required) {
        return {
          error: {
            issue: parameter.enum && parameter.enum.length > 0 ? "select" : "required",
            name: parameter.name,
          },
        };
      }
      continue;
    }
    if (parameter.type === "integer") {
      const number = Number(text);
      if (!Number.isFinite(number) || !Number.isInteger(number)) {
        return { error: { issue: "integer", name: parameter.name } };
      }
      parsed[parameter.name] = number;
    } else {
      parsed[parameter.name] = text;
    }
  }
  return { arguments: parsed };
}

function skillStepSummary(step: AgentSessionSkill["steps"][number]): string {
  const target = step.target ? ` → ${step.target}` : "";
  const repeat = step.repeat !== undefined ? ` ×${String(step.repeat)}` : "";
  return `${step.kind}${target}${repeat}`;
}

function SkillParameterField({
  parameter,
  value,
  onChange,
}: {
  parameter: DeviceSkillParameter;
  value: SkillFieldValue;
  onChange: (next: SkillFieldValue) => void;
}) {
  const { t } = useTranslation();
  const labels = strings.pages.sessions;
  const required = parameter.required ? (
    <span className="muted"> · {t(labels.skillRequired)}</span>
  ) : null;
  if (parameter.type === "boolean") {
    return (
      <label className="sessions-check sessions-skill-check">
        <input
          type="checkbox"
          checked={value === true}
          onChange={(event) => onChange(event.target.checked)}
        />
        <span>
          {parameter.name}
          {required}
        </span>
        {parameter.description ? <small className="muted">{parameter.description}</small> : null}
      </label>
    );
  }
  if (parameter.enum && parameter.enum.length > 0) {
    return (
      <label>
        <span>
          {parameter.name}
          {required}
        </span>
        <select value={String(value)} onChange={(event) => onChange(event.target.value)}>
          <option value="">—</option>
          {parameter.enum.map((candidate) => (
            <option key={candidate} value={candidate}>
              {candidate}
            </option>
          ))}
        </select>
        {parameter.description ? <small className="muted">{parameter.description}</small> : null}
      </label>
    );
  }
  return (
    <label>
      <span>
        {parameter.name}
        {required}
      </span>
      <input
        type={parameter.type === "integer" ? "number" : "text"}
        step={parameter.type === "integer" ? 1 : undefined}
        min={parameter.type === "integer" ? parameter.minimum : undefined}
        max={parameter.type === "integer" ? parameter.maximum : undefined}
        value={String(value)}
        onChange={(event) => onChange(event.target.value)}
      />
      {parameter.description ? <small className="muted">{parameter.description}</small> : null}
    </label>
  );
}

function DeviceSkillCard({
  session,
  skill,
  busy,
  onRun,
}: {
  session: AgentSession;
  skill: AgentSessionSkill;
  busy: boolean;
  onRun: (session: AgentSession, skill: AgentSessionSkill, args: Record<string, unknown>) => void;
}) {
  const { t } = useTranslation();
  const labels = strings.pages.sessions;
  const parameters = skill.parameters ?? [];
  const [values, setValues] = useState<Record<string, SkillFieldValue>>(() => initialSkillValues(skill));
  const [touched, setTouched] = useState(false);
  const parsed = parseSkillArguments(skill, values);
  const argumentError = touched && parsed.error
    ? t(
        parsed.error.issue === "required"
          ? labels.skillRequiredValue
          : parsed.error.issue === "select"
            ? labels.skillSelectValue
            : labels.skillEnterInteger,
        { name: parsed.error.name },
      )
    : "";
  const update = (name: string, next: SkillFieldValue) => {
    setTouched(true);
    setValues((current) => ({ ...current, [name]: next }));
  };
  return (
    <article className="sessions-skill" data-applicable={skill.applicable}>
      <div className="row wrap sessions-skill-head">
        <strong>{skill.name}</strong>
        <code>{skill.id}</code>
        <span
          className="sessions-pill"
          data-state={skill.applicable ? "active" : "cancelled"}
        >
          {skill.applicable ? t(labels.skillApplicable) : t(labels.skillUnavailable)}
        </span>
      </div>
      <p>{skill.description}</p>
      {skill.tags && skill.tags.length > 0 && (
        <div className="sessions-skill-tags">
          {skill.tags.map((tag) => (
            <span key={tag} className="sessions-skill-tag">
              {tag}
            </span>
          ))}
        </div>
      )}
      {skill.gaps && skill.gaps.length > 0 && (
        <div className="sessions-skill-gaps">
          <strong>{t(labels.skillGaps)}</strong>
          <ul>
            {skill.gaps.map((gap) => (
              <li key={gap}>{gap}</li>
            ))}
          </ul>
        </div>
      )}
      <details className="sessions-skill-steps">
        <summary>{t(labels.skillSteps, { count: skill.steps.length })}</summary>
        <ol>
          {skill.steps.map((step, index) => (
            <li key={`${step.kind}-${index}`}>
              <code>{skillStepSummary(step)}</code>
            </li>
          ))}
        </ol>
      </details>
      {skill.applicable && (
        <div className="sessions-skill-run">
          {parameters.length > 0 && (
            <div className="sessions-form compact">
              {parameters.map((parameter) => (
                <SkillParameterField
                  key={parameter.name}
                  parameter={parameter}
                  value={values[parameter.name] ?? (parameter.type === "boolean" ? false : "")}
                  onChange={(next) => update(parameter.name, next)}
                />
              ))}
            </div>
          )}
          {argumentError && (
            <small className="sessions-skill-error" role="alert">
              {argumentError}
            </small>
          )}
          <button
            type="button"
            className="primary"
            disabled={busy || parsed.arguments === undefined}
            onClick={() => {
              if (parsed.arguments !== undefined) onRun(session, skill, parsed.arguments);
            }}
          >
            <Play size={15} aria-hidden /> {t(labels.skillRun)}
          </button>
        </div>
      )}
    </article>
  );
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
  const [followEvents, setFollowEvents] = useState<AgentSessionObservationEvent[]>([]);
  const [followActive, setFollowActive] = useState(false);
  const [followError, setFollowError] = useState<Error | null>(null);
  const followController = useRef<AbortController | null>(null);
  const [runtimeVariant, setRuntimeVariant] = useState("primary");
  const [runtimePreference, setRuntimePreference] = useState("semantic-first");
  const [runtimeMode, setRuntimeMode] = useState("automatic");
  const [runtimeProfile, setRuntimeProfile] = useState("local-only");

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
    const first = items[0];
    if (!selectedID && first) setSelectedID(first.id);
  }, [items, selectedID]);

  const selectedId = selected?.id ?? "";
  const sessionSkills = useQuery({
    queryKey: [...agentSessionKeys.skills(selectedId), selected?.revision ?? 0],
    queryFn: ({ signal }) => listAgentSessionSkills(selectedId, signal),
    enabled: Boolean(selectedId),
  });

  useEffect(() => {
    const controller = followController.current;
    followController.current = null;
    controller?.abort();
    setFollowEvents([]);
    setFollowError(null);
    setFollowActive(false);
  }, [selectedId]);

  useEffect(
    () => () => {
      const controller = followController.current;
      followController.current = null;
      controller?.abort();
    },
    [],
  );

  useEffect(() => {
    if (selected?.state === "cancelled") followController.current?.abort();
  }, [selected?.state]);

  useEffect(() => {
    setRuntimeVariant(selected?.runtime?.variant ?? "primary");
    setRuntimePreference(selected?.runtime?.observation_preference ?? "semantic-first");
    setRuntimeMode(selected?.runtime?.planning_mode ?? "automatic");
    setRuntimeProfile(selected?.runtime?.inference_profile ?? "local-only");
  }, [
    selectedId,
    selected?.runtime?.variant,
    selected?.runtime?.observation_preference,
    selected?.runtime?.planning_mode,
    selected?.runtime?.inference_profile,
  ]);

  const startFollow = () => {
    if (!selected) return;
    const controller = new AbortController();
    followController.current?.abort();
    followController.current = controller;
    setFollowEvents([]);
    setFollowError(null);
    setFollowActive(true);
    void followAgentSession(
      selected.id,
      {
        modalities: parseModalities(modalities),
        package: packageName.trim() || undefined,
      },
      {
        signal: controller.signal,
        onEvent: (event) => {
          if (followController.current !== controller) return;
          setFollowEvents((current) => [...current.slice(-49), event]);
        },
      },
    )
      .catch((error: unknown) => {
        if (controller.signal.aborted) return;
        if (followController.current === controller) {
          setFollowError(error as Error);
          setFollowActive(false);
        }
      })
      .finally(() => {
        if (followController.current === controller) {
          followController.current = null;
          setFollowActive(false);
        }
      });
  };

  const stopFollow = () => {
    const controller = followController.current;
    followController.current = null;
    controller?.abort();
    setFollowActive(false);
  };

  const updateSession = (session: AgentSession) => {
    queryClient.setQueryData<AgentSession[]>(agentSessionKeys.all, (current = []) =>
      current.map((item) => (item.id === session.id ? session : item)),
    );
    void queryClient.invalidateQueries({ queryKey: agentSessionKeys.all });
    void queryClient.invalidateQueries({ queryKey: agentSessionKeys.skills(session.id) });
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
    onError: (error) => setActionError(error),
  });

  const runtimeSwitch = useMutation({
    mutationFn: (session: AgentSession) =>
      switchAgentSessionRuntime(session.id, {
        variant: runtimeVariant.trim(),
        observation_preference: runtimePreference,
        planning_mode: runtimeMode,
        inference_profile: runtimeProfile,
        expected_revision: session.revision,
      }),
    onSuccess: updateSession,
  });

  const skillRun = useMutation({
    mutationFn: ({
      session,
      skill,
      arguments: args,
    }: {
      session: AgentSession;
      skill: AgentSessionSkill;
      arguments: Record<string, unknown>;
    }) =>
      runAgentSessionSkill(session.id, {
        skill: skill.id,
        arguments: args,
        expected_revision: session.revision,
      }),
    onSuccess: (result) => {
      setLastOutcomes(result.outcomes);
      updateSession(result.session);
    },
  });

  const busy =
    create.isPending ||
    observe.isPending ||
    steer.isPending ||
    control.isPending ||
    run.isPending ||
    act.isPending ||
    skillRun.isPending ||
    runtimeSwitch.isPending;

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

      <SetupTasks />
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
              placeholder={t(labels.devicePlaceholder)}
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
              placeholder={t(labels.contextPlaceholder)}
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
                    {t(labels.sessionMeta, {
                      device: item.device_id,
                      state: item.state,
                      revision: item.revision,
                    })}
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
                <small className="muted">
                  {t(labels.revision, { revision: selected.revision })}
                </small>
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

              <section className="sessions-runtime" aria-labelledby="sessions-runtime-title">
                <div className="row wrap">
                  <h3 id="sessions-runtime-title" className="grow">
                    {t(labels.runtimeTitle)}
                  </h3>
                  <small className="muted">
                    {t(labels.runtimeCurrent, {
                      variant: selected.runtime?.variant ?? "primary",
                      preference: selected.runtime?.observation_preference ?? "semantic-first",
                      mode: selected.runtime?.planning_mode ?? "automatic",
                      profile: selected.runtime?.inference_profile ?? "local-only",
                    })}
                  </small>
                </div>
                <div className="sessions-form compact">
                  <label>
                    {t(labels.runtimeVariant)}
                    <input
                      value={runtimeVariant}
                      onChange={(event) => setRuntimeVariant(event.target.value)}
                    />
                  </label>
                  <label>
                    {t(labels.runtimeObservation)}
                    <select
                      value={runtimePreference}
                      onChange={(event) => setRuntimePreference(event.target.value)}
                    >
                      {OBSERVATION_PREFERENCES.map((value) => (
                        <option key={value} value={value}>
                          {value}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label>
                    {t(labels.runtimePlanning)}
                    <select
                      value={runtimeMode}
                      onChange={(event) => setRuntimeMode(event.target.value)}
                    >
                      {PLANNING_MODES.map((value) => (
                        <option key={value} value={value}>
                          {value}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label>
                    {t(labels.runtimeProfile)}
                    <select
                      value={runtimeProfile}
                      onChange={(event) => setRuntimeProfile(event.target.value)}
                    >
                      {INFERENCE_PROFILES.map((value) => (
                        <option key={value} value={value}>
                          {value}
                        </option>
                      ))}
                    </select>
                  </label>
                  <button
                    type="button"
                    disabled={
                      busy ||
                      selected.state === "cancelled" ||
                      !runtimeVariant.trim()
                    }
                    onClick={() => runtimeSwitch.mutate(selected)}
                  >
                    {t(labels.runtimeSwitch)}
                  </button>
                </div>
                <Failure error={runtimeSwitch.error} />
              </section>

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
                    placeholder={t(labels.packagePlaceholder)}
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
              <section className="sessions-live" aria-labelledby="sessions-live-title">
                <div className="row wrap">
                  <h3 id="sessions-live-title" className="grow">
                    {t(labels.followTitle)}
                  </h3>
                  <span
                    className="sessions-pill"
                    data-state={followActive ? "active" : undefined}
                  >
                    {followActive ? t(labels.followLive) : t(labels.followIdle)}
                  </span>
                  <button
                    type="button"
                    disabled={selected.state === "cancelled"}
                    onClick={followActive ? stopFollow : startFollow}
                  >
                    {followActive ? t(labels.stopFollow) : t(labels.follow)}
                  </button>
                </div>
                <p className="muted">{t(labels.followHint)}</p>
                <Failure error={followError} heading={t(labels.errorFollow)} />
                {followEvents.length === 0 ? (
                  <p className="muted">{t(labels.followEmpty)}</p>
                ) : (
                  <div className="sessions-follow-events">
                    {followEvents.map((event, index) => (
                      <ObservationEventRow
                        key={`${event.observed_at}-${event.modality}-${event.kind}-${index}`}
                        event={event}
                      />
                    ))}
                  </div>
                )}
              </section>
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
                    placeholder={t(labels.steeringPlaceholder)}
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

              <section className="sessions-skills" aria-labelledby="sessions-skills-title">
                <div className="row wrap">
                  <h3 id="sessions-skills-title" className="grow">
                    {t(labels.skillsTitle)}
                  </h3>
                  {sessionSkills.data && (
                    <small className="muted">
                      {t(labels.skillsSummary, {
                        applicable: sessionSkills.data.skills.filter((skill) => skill.applicable).length,
                        total: sessionSkills.data.skills.length,
                        version: sessionSkills.data.catalog_version,
                      })}
                    </small>
                  )}
                </div>
                <p className="muted">{t(labels.skillsHint)}</p>
                <Failure
                  error={sessionSkills.error}
                  heading={t(labels.errorSkills)}
                  retry={() => void sessionSkills.refetch()}
                />
                {sessionSkills.isPending ? (
                  <Loading />
                ) : (
                  sessionSkills.data && (
                    <div className="sessions-skill-list">
                      {sessionSkills.data.skills.map((skill) => (
                        <DeviceSkillCard
                          key={`${selected.id}:${skill.id}`}
                          session={selected}
                          skill={skill}
                          busy={busy}
                          onRun={(target, chosen, args) =>
                            skillRun.mutate({ session: target, skill: chosen, arguments: args })
                          }
                        />
                      ))}
                    </div>
                  )
                )}
                <Failure error={skillRun.error} />
              </section>

              <div className="sessions-form">
                <label>
                  {t(labels.actions)}
                  <textarea
                    rows={2}
                    value={actionJSON}
                    onChange={(event) => setActionJSON(event.target.value)}
                    placeholder={t(labels.actionPlaceholder)}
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

              {selected.events && selected.events.length > 0 && (
                <details className="sessions-events">
                  <summary>
                    {t(labels.eventsTitle, { count: selected.events.length })}
                  </summary>
                  <ol>
                    {selected.events.slice(-50).map((event) => (
                      <li key={event.sequence}>
                        <details>
                          <summary>
                            <code>#{event.sequence}</code> <strong>{event.type}</strong>{" "}
                            <small className="muted">{event.at}</small>
                          </summary>
                          {event.detail && <pre>{JSON.stringify(event.detail, null, 2).slice(0, 4000)}</pre>}
                        </details>
                      </li>
                    ))}
                  </ol>
                </details>
              )}

              {selected.runs && selected.runs.length > 0 && (
                <div className="sessions-runs">
                  <h3>{t(labels.runs)}</h3>
                  {selected.runs.map((item) => (
                    <p key={item.id}>
                      <strong>{item.state}</strong> · {item.goal}
                      <small className="muted">
                        {" "}
                        {t(labels.runMeta, {
                          duration: item.duration_ms ?? 0,
                          planner: item.planner_calls,
                          inference: item.inference_calls,
                        })}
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

function ObservationEventRow({ event }: { event: AgentSessionObservationEvent }) {
  const { t } = useTranslation();
  const labels = strings.pages.sessions;
  const dataText = event.data === undefined ? "" : JSON.stringify(event.data, null, 2);
  return (
    <details className="sessions-modality sessions-follow-event">
      <summary>
        <strong>{event.modality}</strong> · {event.kind}
        {event.transport ? <span className="muted"> · {event.transport}</span> : null}
        {event.reason ? <span className="muted"> — {event.reason}</span> : null}
      </summary>
      <small className="muted">{event.observed_at}</small>
      {dataText && <pre>{dataText.slice(0, 4000)}</pre>}
      {event.next_action && (
        <small className="muted">
          {t(labels.nextAction)}: {event.next_action}
        </small>
      )}
    </details>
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
