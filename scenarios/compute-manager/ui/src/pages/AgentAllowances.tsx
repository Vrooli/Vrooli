import { Button, Note, Stepper, Switch, amountOf, explain, isLocked, useAgents, useCompute, useLimit, useRefresh } from "@vrooli/compute-ui";
import type { AgentAllowance } from "@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb";
import type { Money } from "@vrooli/proto-types/compute-manager/v1/shared/money_pb";
import { Lock } from "lucide-react";
import { useRef, useState } from "react";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const STEP = 5;
/** What someone who switches it on starts from. */
const SUGGESTED = { weekly: 10, above: 5 };

interface Choice { on: boolean; weekly: number; above: number }

const chosen = ({ enabled, weekly, askAbove }: AgentAllowance): Choice => ({ on: enabled, weekly: weekly ? amountOf(weekly) : 0, above: askAbove ? amountOf(askAbove) : 0 });

/** What each agent may spend by itself. Nobody may spend before a person says so. */
export function AgentAllowances() {
  const { t } = useTranslation();
  const { clients, w, open, say } = useCompute();
  const refresh = useRefresh();
  const query = useAgents();
  const money = useLimit().data?.limit;
  const currency = money?.monthly?.currency ?? money?.due?.currency ?? "USD";
  const [draft, setDraft] = useState<Record<string, Choice>>({});
  // Presses are sent one after the other, so the last one is what stays.
  const line = useRef<Promise<unknown>>(Promise.resolve());
  const waiting = useRef(0);
  const allowances = query.data?.allowances ?? [];
  const reason = query.data?.unavailableReason ?? "";

  const save = (agent: AgentAllowance, choice: Choice) => {
    setDraft((old) => ({ ...old, [agent.agentId]: choice }));
    waiting.current += 1;
    const amount = (value: number) => ({ currency: agent.weekly?.currency || currency, micros: BigInt(Math.round(value * 1_000_000)) });
    line.current = line.current
      .then(() => clients.accounts.setAgentAllowance({ agentId: agent.agentId, enabled: choice.on, weekly: amount(choice.weekly), askAbove: amount(choice.above) }))
      .catch((error: unknown) => { say(explain(error, w)); })
      .then(async () => {
        waiting.current -= 1;
        if (waiting.current > 0) return;
        await refresh();
        setDraft({});
      });
  };

  let body;
  if (query.isPending) body = <div className="cm-room" aria-busy="true" />;
  else if (query.data?.signInNeeded || isLocked(query.error)) {
    body = (
      <div className="cm-door">
        <Note icon={Lock}>{t(strings.accounts.agentsSignIn)}</Note>
        <Button onClick={() => { open({ kind: "sign-in", reason: "see" }); }}>{w.door.signIn}</Button>
      </div>
    );
  } else if (reason || query.isError) body = <div role="alert"><Note hot>{t(strings.accounts.agentsUnknown)}</Note></div>;
  else if (!allowances.length) body = <p>{t(strings.accounts.noAgents)}</p>;
  else {
    body = (
      <ul className="cm-agents" data-testid={selectors.accounts.agents}>
        {allowances.map((agent) => (
          <Agent key={agent.agentId} agent={agent} currency={currency} choice={draft[agent.agentId] ?? chosen(agent)} onChange={(choice) => { save(agent, choice); }} />
        ))}
      </ul>
    );
  }
  return <><h2>{t(strings.accounts.agents)}</h2>{body}</>;
}

interface AgentProps { agent: AgentAllowance; currency: string; choice: Choice; onChange: (choice: Choice) => void }

function Agent({ agent, currency, choice, onChange }: AgentProps) {
  const { t } = useTranslation();
  const { f } = useCompute();
  const { on, weekly, above } = choice;
  const { name, spentThisWeek } = agent;
  const money = (value: number) => f.money({ currency: agent.weekly?.currency || currency, micros: BigInt(Math.round(value * 1_000_000)) } as Money);
  const used = spentThisWeek ? amountOf(spentThisWeek) : 0;
  const note = !on ? t(strings.accounts.agentOff)
    : used >= weekly ? t(strings.accounts.usedUp, { limit: money(weekly) })
      : used === 0 ? t(strings.accounts.unused, { limit: money(weekly) }) : t(strings.accounts.used, { money: money(used), limit: money(weekly) });
  const turn = (next: boolean) => {
    // Someone who had chosen amounts before gets those back.
    onChange(next && weekly <= 0 ? { on: true, weekly: SUGGESTED.weekly, above: SUGGESTED.above } : { ...choice, on: next });
  };
  // Asking above more than the whole week would mean never asking.
  const week = (value: number) => { onChange({ on, weekly: value, above: Math.min(above, value) }); };
  const ask = (value: number) => { onChange({ on, weekly, above: value }); };
  return (
    <li>
      <Switch label={name} note={note} on={on} onChange={turn} />
      {on && (
        <>
          <div className="cm-may">
            <span>{t(strings.accounts.eachWeek)}</span>
            <Stepper label={t(strings.accounts.weekly, { name })} value={money(weekly)} onLess={weekly > STEP ? () => { week(Math.max(STEP, weekly - STEP)); } : undefined} onMore={() => { week(weekly + STEP); }} />
          </div>
          <div className="cm-may">
            <span>{t(strings.accounts.askAbove)}</span>
            <Stepper
              label={t(strings.accounts.askAboveFor, { name })}
              value={money(above)}
              onLess={above > 0 ? () => { ask(Math.max(0, above - STEP)); } : undefined}
              onMore={above < weekly ? () => { ask(Math.min(weekly, above + STEP)); } : undefined}
            />
          </div>
        </>
      )}
    </li>
  );
}
