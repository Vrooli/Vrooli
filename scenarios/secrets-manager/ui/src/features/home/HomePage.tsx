import { Walkthrough } from "../setup/Walkthrough";
import { type ReactNode, useCallback, useEffect, useMemo, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  listAccessRequests,
  getAccessSummary,
  listAgents,
  listGrants,
  exitEveryoneOut,
  type AccessRequest,
  type VaultItem,
  type AccessSummary,
  type Agent,
  type Grant,
} from "../../lib/passwordManagerApi";
import { PlanetScene } from "../picture/PlanetScene";
import { buildPicture } from "../picture/picture";
import { askTitle, invitationDeadline, waitingByDeadline } from "../asking/askWords";
import { colourFor } from "../picture/scene";

export function HomePage({
  onFinishTour,
  focusAgent,
  setup,
  items,
  unlocked,
  onOpenPage,
  plain = false,
  onAnswer,
  onAdd,
  revision = 0,
  skyOnly = false,
}: {
  onFinishTour?: () => void;
  focusAgent?: string;
  setup?: ReactNode;
  items: VaultItem[];
  unlocked: boolean;
  onOpenPage: (page: string, id?: string) => void;
  plain?: boolean;
  onAnswer?: (id: string) => void;
  onAdd?: () => void;
  revision?: number;
  skyOnly?: boolean;
}) {
  const [requests, setRequests] = useState<AccessRequest[]>([]);
  const [grants, setGrants] = useState<Grant[]>([]);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [summary, setSummary] = useState<AccessSummary | null>(null);
  const [error, setError] = useState("");
  const names = useMemo(() => new Map(items.map((i) => [i.id, i.name])), [items]);
  const picture = useMemo(() => {
    const result = buildPicture({ items, requests, grants, planets: agents, itemNames: names });
    const joined = new Map(agents.map((a) => [a.principal_id, a.created_at]));
    result.planets.sort(
      (a, b) => (joined.get(a.id) || "").localeCompare(joined.get(b.id) || "") || a.id.localeCompare(b.id),
    );
    return result;
  }, [items, requests, grants, agents, names]);
  const load = useCallback(async () => {
    try {
      if (!unlocked) {
        setSummary(await getAccessSummary());
        return;
      }
      const [s, r, g, a] = await Promise.all([
        getAccessSummary(),
        listAccessRequests(),
        listGrants(),
        listAgents(),
      ]);
      setRequests(r.requests || []);
      setSummary(s);
      setGrants(g.grants || []);
      setAgents(a.agents || []);
      setError("");
    } catch {
      setError("Couldn’t check who’s waiting.");
    }
  }, [unlocked]);
  useEffect(() => {
    void load();
  }, [load, revision]);
  const pending = waitingByDeadline(requests);
  const count = Math.max(summary?.pending_asks ?? 0, pending.length);
  const answer = (id: string) => (onAnswer ? onAnswer(id) : onOpenPage("access"));
  if (!unlocked) return <p data-testid="home-locked">Locked</p>;
  const sky = <PlanetScene focusAgent={focusAgent} model={picture} plain={plain} onOpenPage={onOpenPage} />;
  if (skyOnly) return sky;
  if (onFinishTour && !count && !revision && !error)
    return summary ? <Walkthrough plain={plain} finish={onFinishTour} /> : <h1>Checking your door…</h1>;
  return (
    <section
      className="landing"
      data-experience-region="home-workspace"
      data-experience-surface="home-workspace"
      data-experience-state="ready"
    >
      <div className="welcome">
        {setup}
        {error ? (
          <Button onClick={() => void load()}>{error} Retry</Button>
        ) : (
          <>
            <h1 data-testid="home-headline">
              {count ? (
                <>
                  <span data-testid="home-waiting">{count}</span> at your door.
                </>
              ) : summary ? (
                "No one needs you right now."
              ) : (
                "Checking your door…"
              )}
            </h1>
            {count > 0 ? (
              <div className="inbox">
                {pending.slice(0, 4).map((r, index) => (
                  <button key={r.id} className="invitation" onClick={() => answer(r.id)}>
                    <span
                      className="creature"
                      style={{ background: colourFor(r.requested_by) }}
                      aria-hidden
                    />
                    <span>
                      <strong>
                        {agents.find((a) => a.principal_id === r.requested_by)?.name || r.requested_by}{" "}
                        {askTitle(r, names)}
                      </strong>
                      {!!r.reason && <span className="quote">“{r.reason}”</span>}
                      <small>
                        Waits until <time dateTime={r.expires_at}>{invitationDeadline(r.expires_at)}</time>
                      </small>
                    </span>
                    {!index && <b>Answer</b>}
                  </button>
                ))}
                {pending.length > 4 && <Button onClick={() => onOpenPage("access")}>See all {count}</Button>}
              </div>
            ) : (
              <div data-testid="home-quiet">
                <Button
                  className="main-action"
                  onClick={() => (items.length ? onOpenPage("vault") : onAdd?.())}
                >
                  {items.length ? "See your passwords" : "Add your first login"}
                </Button>
              </div>
            )}
          </>
        )}
        <footer data-testid="home-summary">
          <span>{summary?.inside_agents ?? summary?.open_sessions ?? "—"} inside</span>
          <button onClick={() => onOpenPage("access")}>Your answers</button>
          {!count && (
            <button data-testid="home-go-checkup" onClick={() => onOpenPage("checkup")}>
              Checkup
            </button>
          )}
          <button
            onClick={async () => {
              if (
                window.confirm(
                  "Send everyone out? Always becomes Asks first. Every agent becomes Some agents.",
                )
              ) {
                try {
                  await exitEveryoneOut();
                  await load();
                } catch {
                  setError("Couldn’t send everyone out.");
                }
              }
            }}
          >
            Everyone out
          </button>
        </footer>
      </div>
      {sky}
    </section>
  );
}
