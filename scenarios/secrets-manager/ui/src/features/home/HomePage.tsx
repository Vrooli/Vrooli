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
  type ProjectCredential,
} from "../../lib/passwordManagerApi";
import {
  credentialConfigured,
  credentialNeedsAttention,
} from "../../lib/credentialStatus";
import { useCredentialInventory } from "../../lib/useCredentialInventory";
import { PlanetScene } from "../picture/PlanetScene";
import { buildPicture, starDoors } from "../picture/picture";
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
  credentials: suppliedCredentials,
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
  credentials?: ProjectCredential[];
}) {
  const [requests, setRequests] = useState<AccessRequest[]>([]);
  const [grants, setGrants] = useState<Grant[]>([]);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [summary, setSummary] = useState<AccessSummary | null>(null);
  // The host credential authority. It is readable while the personal vault is
  // locked, so the world shows the real credential set even before the operator
  // adds any logins of their own. The page owner may already hold the inventory
  // (PasswordManagerApp), in which case it is passed down and not fetched twice.
  const { rows: fetchedCredentials } = useCredentialInventory(
    revision,
    suppliedCredentials === undefined,
  );
  const credentials = suppliedCredentials ?? fetchedCredentials;
  const projectKeys = useMemo(() => {
    const rows = credentials ?? [];
    return {
      configured: rows.filter(credentialConfigured).length,
      total: rows.length,
      attention: rows.filter(credentialNeedsAttention).length,
    };
  }, [credentials]);
  const [error, setError] = useState("");
  const names = useMemo(() => new Map(items.map((i) => [i.id, i.name])), [items]);
  const picture = useMemo(() => {
    const result = buildPicture({
      items,
      requests,
      grants,
      planets: agents,
      itemNames: names,
      credentials,
    });
    const joined = new Map(agents.map((a) => [a.principal_id, a.created_at]));
    result.planets.sort(
      (a, b) => (joined.get(a.id) || "").localeCompare(joined.get(b.id) || "") || a.id.localeCompare(b.id),
    );
    return result;
  }, [items, requests, grants, agents, names, credentials]);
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
  // Every door on the star: your own logins plus the project credentials. The
  // "See your passwords" action is offered whenever there is anything to see,
  // so an empty personal vault no longer hides the project's credentials.
  const starTotal = starDoors(picture).length;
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
                  onClick={() => (starTotal ? onOpenPage("vault") : onAdd?.())}
                >
                  {starTotal ? "See your passwords" : "Add your first login"}
                </Button>
                {projectKeys.total > 0 && (
                  <Button
                    className="button-quiet"
                    data-testid="home-project-keys"
                    onClick={() => onOpenPage("vault")}
                  >
                    Your project credentials ({projectKeys.configured})
                    {projectKeys.attention > 0 && ` · ${projectKeys.attention} need attention`}
                  </Button>
                )}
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
