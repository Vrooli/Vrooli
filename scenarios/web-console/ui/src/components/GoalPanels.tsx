import { newRequestId } from "../lib/requestId";
import { useState, type ReactNode } from "react";
import { Plus, Trash2, GitBranch, ChevronRight, Pencil } from "lucide-react";
import {
  goalTriggers,
  type SessionGoal,
  type GoalView,
  type GoalRule,
  type GoalSettings,
  type GoalCommand,
} from "../api/sessionGoal";
import {
  useModelPolicy,
  VROOLI_CREDITS_SOURCE,
  choiceBlocked,
} from "./launcher/useModelPolicy";
import "./goalPanels.css";

type Props = {
  page: "objective" | "sessions" | "settings";
  goal: SessionGoal;
  view: GoalView;
  revision: number;
  sessionId: string;
  pending: boolean;
  markdown: (content: string) => ReactNode;
  commit: (command: GoalCommand, revision: number) => Promise<void>;
  openSession: (id: string) => void;
  onBack: () => void;
  onRules?: () => void;
};
type Changes = Extract<GoalCommand, { action: "configure" | "edit" }>;
type Draft = {
  baseline: string;
  revision: number;
  command: Changes;
  ruleId?: string;
};
const actions = {
  suggest: "Suggest a separate session",
  parallel: "Start a separate session",
  transfer: "Hand off remaining work",
};
const agents = { opencode: "OpenCode", codex: "Codex" };
const triggers = Object.keys(goalTriggers) as GoalRule["trigger"][];

function RuleEditor({
  rule,
  update,
}: {
  rule: GoalRule;
  update: (patch: Partial<GoalRule>) => void;
}) {
  const policy = useModelPolicy(true, rule.agent, "local", rule.agent);
  const models = new Map(
    policy.choices
      .filter(
        (c) =>
          !c.metered && c.source !== VROOLI_CREDITS_SOURCE && !choiceBlocked(c),
      )
      .map((c) => [c.model, c.displayName || c.model]),
  );
  return (
    <>
      <label>
        When the agent reports
        <select
          value={rule.trigger}
          onChange={(e) => {
            update({ trigger: e.target.value as GoalRule["trigger"] });
          }}
        >
          {triggers.map((t) => (
            <option key={t} value={t}>
              {goalTriggers[t]}
            </option>
          ))}
        </select>
      </label>
      <label>
        Then
        <select
          value={rule.action}
          onChange={(e) => {
            update({ action: e.target.value as GoalRule["action"] });
          }}
        >
          {Object.entries(actions).map(([k, v]) => (
            <option key={k} value={k}>
              {v}
            </option>
          ))}
        </select>
      </label>
      <p>
        {rule.action === "transfer"
          ? "Pause the main goal and automatically send all remaining work to the new session."
          : rule.action === "parallel"
            ? "Automatically send only the blocked task. The main goal can continue independent work."
            : "Review the blocked task before starting a new session."}
      </p>
      <label>
        Coding agent
        <select
          value={rule.agent}
          onChange={(e) => {
            update({ agent: e.target.value as GoalRule["agent"], model: "" });
          }}
        >
          {Object.entries(agents).map(([k, v]) => (
            <option key={k} value={k}>
              {v}
            </option>
          ))}
        </select>
      </label>
      <label>
        Model
        <select
          value={rule.model || ""}
          onChange={(e) => {
            update({ model: e.target.value });
          }}
        >
          <option value="">Harness default</option>
          {rule.model && !models.has(rule.model) && (
            <option value={rule.model}>{rule.model}</option>
          )}
          {Array.from(models, ([k, v]) => (
            <option key={k} value={k}>
              {v}
            </option>
          ))}
        </select>
      </label>
      {policy.failed && (
        <small>
          Model list unavailable.{" "}
          <button type="button" onClick={policy.reload}>
            Retry
          </button>
        </small>
      )}
      <label>
        Task brief
        <textarea
          value={rule.guidance}
          maxLength={2048}
          placeholder="What should the new session do and report back?"
          onChange={(e) => {
            update({ guidance: e.target.value });
          }}
        />
      </label>
      <label className="gp-row">
        <input
          type="checkbox"
          checked={rule.enabled}
          onChange={(e) => {
            update({ enabled: e.target.checked });
          }}
        />
        Enabled
      </label>
    </>
  );
}
function Settings({
  settings,
  change,
  used,
}: {
  settings: GoalSettings;
  change: (patch: GoalSettings) => void;
  used: number;
}) {
  const max = settings.maxFollowUps ?? 40;
  return (
    <>
      <h3>Automatic follow-ups</h3>
      <p>Changes apply after the current turn finishes.</p>
      <label className="gp-row">
        Maximum per goal
        <input
          type="number"
          min={1}
          max={1000}
          required
          value={max || ""}
          onChange={(e) => {
            change({ maxFollowUps: Number(e.target.value) });
          }}
        />
      </label>
      <small>
        {used} used · {Math.max(0, max - used)} remaining
      </small>
      <label className="gp-row">
        Compact at % context
        <input
          type="number"
          min={1}
          max={100}
          required
          value={(settings.compactPercent ?? 35) || ""}
          onChange={(e) => {
            change({ compactPercent: Number(e.target.value) });
          }}
        />
      </label>
      <small>Only before a follow-up, while idle.</small>
      <hr />
      <label>
        Standing guidance
        <textarea
          rows={4}
          maxLength={4096}
          value={settings.guidance ?? ""}
          onChange={(e) => {
            change({ guidance: e.target.value });
          }}
          placeholder="What should the agent keep in mind on every turn?"
        />
      </label>
      <label>
        Reference chat
        <input
          type="url"
          pattern="https?://.+"
          placeholder="https://…"
          maxLength={2048}
          value={settings.reference ?? ""}
          onChange={(e) => {
            change({ reference: e.target.value });
          }}
        />
      </label>
    </>
  );
}

export function GoalPanels(props: Props) {
  return <Panel key={props.sessionId + props.page} {...props} />;
}
function Panel({
  page,
  goal,
  revision,
  pending,
  commit,
  onBack,
  onRules,
  markdown,
  openSession,
}: Props) {
  const [draft, setDraft] = useState<Draft>();
  const [error, setError] = useState("");
  const editable =
    goal.mode === "managed" &&
    goal.status !== "completed" &&
    goal.status !== "stopped";
  const command = draft?.command;
  const settings =
    (command?.action === "configure" ? command.settings : goal.settings) ?? {};
  const rules = settings.rules ?? [];
  const links = goal.links ?? [];
  const editing = command?.action === "edit" ? command : undefined;
  const items = editing?.checklist ?? goal.checklist ?? [];
  // A receipt or timeline update shouldn't discard an unrelated edit.
  const baseline = JSON.stringify([
    goal.objective,
    goal.checklist,
    goal.settings,
    goal.parentId,
  ]);
  const stale =
    !!draft && revision !== draft.revision && draft.baseline !== baseline;
  const reset = () => {
    setDraft(undefined);
    setError("");
  };
  function edit(change: Partial<Pick<SessionGoal, "objective" | "checklist">>) {
    setDraft({
      baseline: draft?.baseline ?? baseline,
      revision: draft?.revision ?? revision,
      command: {
        action: "edit",
        objective: editing?.objective ?? goal.objective,
        checklist: items,
        ...change,
      },
    });
  }
  function configure(patch: GoalSettings, ruleId = draft?.ruleId) {
    setDraft({
      baseline: draft?.baseline ?? baseline,
      revision: draft?.revision ?? revision,
      ruleId,
      command: { action: "configure", settings: { ...settings, ...patch } },
    });
  }
  async function apply(next: GoalCommand) {
    setError("");
    try {
      await commit(next, revision);
      reset();
      if (page === "settings") onBack();
    } catch (e) {
      setError(
        e instanceof Error ? e.message : "Could not save changes. Try again.",
      );
    }
  }
  const duplicate = rules.some(
    (r) =>
      r.enabled &&
      rules.some((s) => s.id !== r.id && s.enabled && s.trigger === r.trigger),
  );
  const invalid = editing
    ? !editing.objective.trim() || items.some((i) => !i.text.trim())
    : duplicate;
  const controls = draft && (
    <>
      <div role="alert">
        {stale
          ? "The goal changed while you were editing. Your draft is still here. Copy any changes you need before reloading."
          : !editable
            ? "This goal can no longer be edited."
            : duplicate
              ? "Enable only one rule per condition."
              : error}
      </div>
      <div className="gp-row gp-actions">
        <button type="button" onClick={reset}>
          {stale ? "Reload latest" : "Cancel"}
        </button>
        <button
          className="gp-save"
          disabled={stale || invalid || !editable}
          type="submit"
        >
          {page === "settings"
            ? "Save settings"
            : page === "sessions"
              ? "Save rules"
              : "Save objective"}
        </button>
      </div>
    </>
  );
  return (
    <form
      className="goal-panel"
      onSubmit={(e) => {
        e.preventDefault();
        if (draft && !pending && !invalid && !stale && editable)
          void apply(draft.command);
      }}
    >
      <fieldset disabled={pending}>
        {page === "objective" ? (
          <>
            {editing ? (
              <label>
                Objective message
                <textarea
                  required
                  rows={6}
                  maxLength={65536}
                  value={editing.objective}
                  onChange={(e) => {
                    edit({ objective: e.target.value });
                  }}
                />
              </label>
            ) : (
              <>
                {markdown(goal.objective)}
                {editable && (
                  <button
                    type="button"
                    onClick={() => {
                      edit({});
                    }}
                  >
                    <Pencil />
                    Edit objective
                  </button>
                )}
              </>
            )}
            <hr />
            <h3>Review before completion</h3>
            {editable && <p>Changes reach the agent on its next follow-up.</p>}
            {!items.length && <p>No checklist items yet.</p>}
            {items.map((item, i) => (
              <div className="gp-row" key={i}>
                <input
                  type="checkbox"
                  aria-label={item.text || "Check item " + String(i + 1)}
                  checked={item.done}
                  disabled={!editable}
                  onChange={(e) => {
                    edit({
                      checklist: items.map((v, j) =>
                        j === i ? { ...v, done: e.target.checked } : v,
                      ),
                    });
                  }}
                />
                {editing ? (
                  <>
                    <input
                      aria-label={"Checklist item " + String(i + 1)}
                      required
                      maxLength={512}
                      value={item.text}
                      onChange={(e) => {
                        edit({
                          checklist: items.map((v, j) =>
                            j === i ? { ...v, text: e.target.value } : v,
                          ),
                        });
                      }}
                    />
                    <button
                      aria-label={"Remove item " + String(i + 1)}
                      type="button"
                      onClick={() => {
                        edit({ checklist: items.filter((_, j) => i !== j) });
                      }}
                    >
                      <Trash2 />
                    </button>
                  </>
                ) : (
                  <span>{item.text}</span>
                )}
              </div>
            ))}
            {editable && items.length < 32 && (
              <button
                type="button"
                onClick={() => {
                  edit({ checklist: [...items, { text: "", done: false }] });
                }}
              >
                <Plus />
                Add item
              </button>
            )}
            {controls}
          </>
        ) : page === "settings" ? (
          <>
            <fieldset disabled={!editable}>
              <Settings
                settings={settings}
                change={configure}
                used={Math.max(0, goal.turns - 1)}
              />
            </fieldset>
            {controls}
            {!draft && onRules && (
              <>
                <hr />
                <button type="button" onClick={onRules}>
                  <GitBranch />
                  Manage branching rules ({rules.length}) <ChevronRight />
                </button>
              </>
            )}
          </>
        ) : (
          <>
            <h3>Linked sessions</h3>
            {goal.parentId && (
              <button
                type="button"
                onClick={() => {
                  if (goal.parentId) openSession(goal.parentId);
                }}
              >
                Original session <ChevronRight />
              </button>
            )}
            <div className="gp-row">
              <GitBranch />
              Main session · {goal.status}
            </div>
            {!links.length && !rules.length && editable && (
              <p>
                No branches yet. Add a rule below to decide when to open another
                session.
              </p>
            )}
            {links.map((link) => (
              <section key={link.id}>
                <strong>{goalTriggers[link.rule.trigger]}</strong>
                <p>{link.summary}</p>
                <small>
                  {agents[link.rule.agent]} ·{" "}
                  {link.rule.model || "Harness default"} · {link.status}
                </small>
                {link.sessionId && (
                  <div>
                    <button
                      type="button"
                      onClick={() => {
                        if (link.sessionId) openSession(link.sessionId);
                      }}
                    >
                      Open session
                      <ChevronRight />
                    </button>
                  </div>
                )}
                {link.status === "suggested" && editable && (
                  <>
                    {link.rule.guidance && <p>{link.rule.guidance}</p>}
                    <div className="gp-row">
                      <button
                        type="button"
                        disabled={!!draft}
                        onClick={() =>
                          void apply({ action: "dismiss", linkId: link.id })
                        }
                      >
                        Dismiss
                      </button>
                      <button
                        type="button"
                        className="gp-save"
                        disabled={!!draft}
                        onClick={() =>
                          void apply({ action: "branch", linkId: link.id })
                        }
                      >
                        {link.rule.action === "transfer"
                          ? "Hand off goal"
                          : "Start session"}
                      </button>
                    </div>
                  </>
                )}
              </section>
            ))}
            {!draft && error && <div role="alert">{error}</div>}
            <hr />
            <h3>Branching rules</h3>
            <p>
              Each rule runs once. Automatic launches require a continuing turn.
              Permission, payment and secret requests still require approval.
            </p>
            {rules.map((rule) => {
              const fired = links.some((l) => l.rule.id === rule.id);
              const selected = draft?.ruleId === rule.id;
              return (
                <section key={rule.id}>
                  {selected ? (
                    <RuleEditor
                      rule={rule}
                      update={(patch) => {
                        configure({
                          rules: rules.map((r) =>
                            r.id === rule.id ? { ...r, ...patch } : r,
                          ),
                        });
                      }}
                    />
                  ) : (
                    <>
                      <strong>{goalTriggers[rule.trigger]}</strong>
                      <p>{actions[rule.action]}</p>
                      <small>
                        {agents[rule.agent]} · {rule.model || "Harness default"}{" "}
                        ·{" "}
                        {fired ? "Used" : rule.enabled ? "Enabled" : "Disabled"}
                      </small>
                    </>
                  )}
                  {editable && (
                    <div className="gp-row">
                      {!selected && (
                        <button
                          type="button"
                          disabled={!!draft}
                          onClick={() => {
                            configure({}, rule.id);
                          }}
                        >
                          <Pencil />
                          Edit rule
                        </button>
                      )}
                      <button
                        type="button"
                        disabled={!!draft && !selected}
                        onClick={() => {
                          configure(
                            { rules: rules.filter((r) => r.id !== rule.id) },
                            rule.id,
                          );
                        }}
                      >
                        <Trash2 />
                        Remove
                      </button>
                    </div>
                  )}
                  {selected && fired && (
                    <p>
                      This rule has already run. Saving changes dismisses any
                      pending suggestion. Add a new rule to run it again.
                    </p>
                  )}
                  {selected && controls}
                </section>
              );
            })}
            {draft && !rules.some((r) => r.id === draft.ruleId) && controls}
            {editable && !draft && rules.length < 16 && (
              <button
                type="button"
                onClick={() => {
                  const trigger = triggers.find(
                    (t) => !rules.some((r) => r.enabled && r.trigger === t),
                  );
                  const rule: GoalRule = {
                    id: newRequestId(),
                    trigger: trigger ?? "conflict",
                    enabled: !!trigger,
                    action: "suggest",
                    agent: "opencode",
                    model: "",
                    guidance: "",
                  };
                  configure({ rules: [...rules, rule] }, rule.id);
                }}
              >
                <Plus />
                Add rule
              </button>
            )}
          </>
        )}
      </fieldset>
    </form>
  );
}
