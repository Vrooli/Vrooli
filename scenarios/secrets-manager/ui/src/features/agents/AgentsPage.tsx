import { stopCrew } from "../../lib/passwordManagerApi";
import { crews } from "./crews";
import { AgentRules } from "./AgentRules";
import { listAgentRules, type AgentRule, type VaultItem } from "../../lib/passwordManagerApi";
import { askPlaces } from "../asking/askWords";
import { useCallback, useEffect, useState } from "react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Table2, Users } from "lucide-react";
import {
  listAccessRequests,
  listAgents,
  listGrants,
  nameAgent,
  stopAgent,
  type AccessRequest,
  type Agent,
  type Grant,
} from "../../lib/passwordManagerApi";
import { agentRules, distinctPlaces, groupAgents, whereTheAgentIs } from "./agents";

// Agents: who may open what. The plain picture of the design's Agents, Table
// and Rules views, drawn only from real planets, grants and asks.
export function AgentsPage({
  focusAgent,
  items,
  itemNames,
  onAnswer,
  revision,
}: {
  focusAgent?: string;
  items?: VaultItem[];
  revision?: number;
  onAnswer?: (id: string) => void;
  itemNames: Map<string, string>;
}) {
  const [crew, setCrew] = useState<number>();
  const [rules, setRules] = useState<AgentRule[]>([]);
  const [grants, setGrants] = useState<Grant[]>([]);
  const [requests, setRequests] = useState<AccessRequest[]>([]);
  const [planets, setPlanets] = useState<Agent[]>([]);
  const [view, setView] = useState<"agents" | "table" | "rules">("agents");
  const [draft, setDraft] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");

  const load = useCallback(async () => {
    try {
      const [grantResponse, requestResponse, agentResponse] = await Promise.all([
        listGrants(),
        listAccessRequests(),
        listAgents(),
      ]);

      setGrants(grantResponse.grants || []);
      setRequests(requestResponse.requests || []);
      setPlanets(agentResponse.agents || []);
      setError("");
      if (items) setRules((await listAgentRules()).rules || []);
    } catch (caught) {
      setError(
        caught instanceof Error
          ? caught.message
          : "Agents could not be loaded. Retry when the authority is available.",
      );
    }
  }, [items]);
  useEffect(() => {
    void load();
  }, [load, revision]);

  const agents = groupAgents(grants, requests, itemNames, planets);
  const groups = crews(agents);
  const focusedGroup = groups.findIndex((group) => group.some((a) => a.id === focusAgent));
  const crewNumber = focusAgent?.match(/^crew-(\d+)$/)?.[1];
  const focusIndex = crewNumber === undefined ? focusedGroup : Number(crewNumber);
  useEffect(() => {
    if (focusAgent) setView("agents");
    setCrew(agents.length > 12 && focusIndex >= 0 ? focusIndex : undefined);
  }, [focusIndex, agents.length, focusAgent]);
  const shown = [...(crew === undefined ? agents : (groups[crew] ?? []))].sort(
    (a, b) => Number(b.id === focusAgent) - Number(a.id === focusAgent),
  );
  const activeCrew = shown.flatMap((a) =>
    planets.filter((p) => p.principal_id === a.id && p.status !== "stopped"),
  );
  const endCrew = async () => {
    setBusy("crew");
    try {
      await stopCrew(activeCrew.map((a) => a.id));
      await load();
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "Could not stop this crew.");
    } finally {
      setBusy("");
    }
  };
  const pending = requests.filter((r) => r.status === "pending");
  const asked = pending.flatMap((request) =>
    askPlaces(request).map(({ itemId }) => ({
      agent: request.requested_by,
      place: itemNames.get(itemId) || "a login",
      id: request.id,
    })),
  );
  const places = [...new Set([...distinctPlaces(agents), ...asked.map((q) => q.place)])];

  const confirmName = async (agent: { id: string; name: string }) => {
    const chosen = (draft[agent.id] ?? agent.name).trim();
    if (!chosen) return;
    setBusy(agent.id);
    try {
      await nameAgent(planets.find((p) => p.principal_id === agent.id)?.id ?? agent.id, chosen);
      await load();
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "The name could not be saved.");
    } finally {
      setBusy("");
    }
  };
  const stop = async (agent: { id: string; name: string }) => {
    setBusy(agent.id);
    try {
      await stopAgent(planets.find((p) => p.principal_id === agent.id)?.id ?? agent.id);
      await load();
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "The agent could not be stopped.");
    } finally {
      setBusy("");
    }
  };

  return (
    <section
      className="single-column"
      data-experience-region="agents-workspace"
      data-experience-surface="agents-workspace"
      data-experience-state="ready"
    >
      <div className="section-intro">
        <div>
          <span className="eyebrow">AGENTS</span>
          <h2>Who may open what</h2>
          <p className="muted">Every agent, the logins it may open, and what it is waiting for.</p>
        </div>
        <div className="inline-actions" role="group" aria-label="View">
          <RclButton
            data-testid="agents-view-agents"
            className={view === "agents" ? "button button-primary" : "button button-quiet"}
            onClick={() => setView("agents")}
          >
            Agents
          </RclButton>
          <RclButton
            data-testid="agents-view-table"
            className={view === "table" ? "button button-primary" : "button button-quiet"}
            onClick={() => setView("table")}
          >
            Table
          </RclButton>
          <RclButton
            data-testid="agents-view-rules"
            className={view === "rules" ? "button button-primary" : "button button-quiet"}
            onClick={() => setView("rules")}
          >
            Rules
          </RclButton>
        </div>
      </div>
      {error && (
        <p className="inline-warning" role="alert">
          {error}
        </p>
      )}
      {agents.length === 0 ? (
        <div className="panel-card empty-state compact" data-testid="agents-empty">
          <Users size={24} />
          <h3>No agents yet</h3>
          <p>An agent appears here the first time it asks for a login.</p>
        </div>
      ) : view === "rules" ? (
        <div className="panel-card" data-testid="agents-rules">
          <div className="panel-heading">
            <Table2 size={18} />
            <div>
              <h3>Rules</h3>
              <p>How access works right now.</p>
            </div>
          </div>
          <ul className="agents-rules">
            {agentRules.map((rule) => (
              <li key={rule}>{rule}</li>
            ))}
          </ul>
        </div>
      ) : view === "table" ? (
        <div className="panel-card" data-testid="agents-table">
          <div className="panel-heading">
            <Table2 size={18} />
            <div>
              <h3>Table</h3>
              <p>One row per agent, one column per login.</p>
            </div>
          </div>
          <div className="agents-table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Agent</th>
                  {places.map((place) => (
                    <th key={place}>{place}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {agents.map((agent) => (
                  <tr key={agent.id}>
                    <th scope="row">{agent.name}</th>
                    {places.map((place) => {
                      const entry = agent.mayOpen.find((candidate) => candidate.place === place);
                      const ask = asked.find((q) => q.place === place && q.agent === agent.id);
                      return (
                        <td key={place}>
                          {ask ? (
                            <RclButton className="alarm" onClick={() => onAnswer?.(ask.id)}>
                              Asking
                            </RclButton>
                          ) : entry ? (
                            entry.operations.join(", ")
                          ) : (
                            "—"
                          )}
                        </td>
                      );
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      ) : agents.length > 12 && crew === undefined ? (
        <div className="agent-list">
          {groups.map((members, i) => (
            <RclButton className="crew" key={i} onClick={() => setCrew(i)}>
              <strong>Crew {i + 1}</strong> {members.map((m) => m.name).join(", ")}
              {members.some((m) => m.waiting) && <span className="asking">Needs you</span>}
            </RclButton>
          ))}
        </div>
      ) : (
        <div className="panel-card" data-testid="agents-cards">
          {crew !== undefined && <RclButton onClick={() => setCrew(undefined)}>All crews</RclButton>}
          {crew !== undefined && activeCrew.length > 0 && (
            <details>
              <summary>Stop crew</summary>
              <p>
                End current access for {activeCrew.map((a) => a.name).join(", ")}. Each will stay stopped
                until you restart it.
              </p>
              <RclButton disabled={!!busy} onClick={() => void endCrew()}>
                Stop {activeCrew.length} {activeCrew.length === 1 ? "agent" : "agents"}
              </RclButton>
            </details>
          )}
          <div className="panel-heading">
            <Users size={18} />
            <div>
              <h3>Agents</h3>
              <p>
                {agents.length} {agents.length === 1 ? "agent" : "agents"}.
              </p>
            </div>
          </div>
          <div className="agent-list">
            {shown.map((agent) => (
              <article className="agent-card" data-testid={`agent-${agent.id}`} key={agent.id}>
                <header>
                  <strong>{agent.name}</strong>
                  {planets
                    .find((p) => p.principal_id === agent.id)
                    ?.inside_item_ids?.map((id) => (
                      <span className="inside" key={id}>
                        Inside {itemNames.get(id) ?? "a login"}
                      </span>
                    ))}
                  {agent.waiting > 0 && (
                    <span className="status-chip" data-testid={`agent-waiting-${agent.id}`}>
                      {agent.waiting} waiting
                    </span>
                  )}
                  {agent.status === "new" && (
                    <span className="status-chip" data-testid={`agent-unnamed-${agent.id}`}>
                      Needs a name
                    </span>
                  )}
                  {agent.status === "stopped" && (
                    <span className="status-chip" data-testid={`agent-stopped-${agent.id}`}>
                      Stopped
                    </span>
                  )}
                </header>
                {pending
                  .filter((r) => r.requested_by === agent.id)
                  .map((r) => (
                    <RclButton key={r.id} className="alarm" onClick={() => onAnswer?.(r.id)}>
                      Answer ·{" "}
                      {asked
                        .filter((q) => q.id === r.id)
                        .map((q) => q.place)
                        .join(", ")}
                    </RclButton>
                  ))}
                {whereTheAgentIs(agent) && (
                  <span className="muted" data-testid={`agent-where-${agent.id}`}>
                    {whereTheAgentIs(agent)}
                  </span>
                )}
                {agent.mayOpen.length === 0 ? (
                  <span className="empty-label">May open nothing yet</span>
                ) : (
                  <ul className="agent-places">
                    {agent.mayOpen.map((entry) => (
                      <li key={entry.place}>
                        <span>{entry.place}</span>
                        <em>{entry.operations.join(", ")}</em>
                      </li>
                    ))}
                  </ul>
                )}
                {items &&
                  planets
                    .filter((p) => p.principal_id === agent.id)
                    .map((p) => (
                      <AgentRules key={p.id} agent={p} items={items} rules={rules} reload={load} />
                    ))}
                <div className="inline-actions">
                  <input
                    aria-label={`Name for ${agent.name}`}
                    data-testid={`agent-name-input-${agent.id}`}
                    value={draft[agent.id] ?? agent.name}
                    onChange={(event) =>
                      setDraft((current) => ({ ...current, [agent.id]: event.target.value }))
                    }
                  />
                  <RclButton
                    data-testid={`agent-name-save-${agent.id}`}
                    className="button button-quiet"
                    disabled={busy === agent.id}
                    onClick={() => void confirmName(agent)}
                  >
                    Save name
                  </RclButton>
                  {agent.status !== "stopped" && (
                    <RclButton
                      data-testid={`agent-stop-${agent.id}`}
                      className="button button-quiet"
                      disabled={busy === agent.id}
                      onClick={() => void stop(agent)}
                    >
                      Stop
                    </RclButton>
                  )}
                </div>
              </article>
            ))}
          </div>
        </div>
      )}
    </section>
  );
}
