import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { SelectControl } from "../../components/ui/select-control";
import {
  changeAgentRule,
  resumeAgent,
  type Agent,
  type RuleMode,
  type AgentRule,
  type VaultItem,
} from "../../lib/passwordManagerApi";
import { useConfirmation } from "../asking/confirmationContext";
const words: Record<RuleMode, string> = {
  ask_first: "Asks first",
  always: "Walks in",
  never: "Kept out",
  inherit: "Use the login’s setting",
};

export function AgentRules({
  agent,
  items,
  rules,
  reload,
}: {
  agent: Agent;
  items: VaultItem[];
  rules: AgentRule[];
  reload: () => Promise<void>;
}) {
  const [id, setId] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [undo, setUndo] = useState<RuleMode>();
  const confirm = useConfirmation();
  const available = items.filter(
    (i) => i.who && i.who !== "only_me" && !["card", "main_email", "bank", "passkey"].includes(i.type),
  );
  const item = available.find((i) => i.id === id);
  const rule = rules.find((r) => r.agent_id === agent.id && r.item_id === id);
  const current = rule?.mode ?? "inherit";
  const apply = async (mode: RuleMode | "resume") => {
    setBusy(true);
    setError("");
    try {
      if (mode === "resume") await resumeAgent(agent.id, await confirm("Restart " + agent.name));
      else if (item) {
        const pass =
          mode === "always" || mode === "inherit"
            ? await confirm(words[mode] + " · " + item.name)
            : undefined;
        await changeAgentRule(agent.id, item.id, mode, pass);
        setUndo(mode === undo ? undefined : current);
      }
      await reload();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Couldn’t save this rule.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      {error && <p role="alert">{error}</p>}
      {agent.status === "stopped" ? (
        <Button disabled={busy} onClick={() => void apply("resume")}>
          Restart {agent.name}
        </Button>
      ) : (
        <details>
          <summary>What may {agent.name} ask for?</summary>
          {!available.length ? (
            <p>Open a login in Passwords and choose Some agents.</p>
          ) : (
            <label>
              Login or key
              <SelectControl
                value={id}
                onChange={(e) => {
                  setId(e.target.value);
                  setUndo(undefined);
                }}
              >
                <option value="">Choose a place</option>
                {available.map((i) => (
                  <option value={i.id} key={i.id}>
                    {i.name} · {i.username || i.uri || i.id}
                  </option>
                ))}
              </SelectControl>
            </label>
          )}
          {item && (
            <>
              <div className="inline-actions">
                {(["ask_first", "never", "always", "inherit"] as const).map((mode) => {
                  if (
                    mode === "always" &&
                    (item.acts_for_you || !item.uri || !["login", "api_credential"].includes(item.type))
                  )
                    return null;
                  return (
                    <Button
                      key={mode}
                      disabled={busy || mode === current}
                      aria-pressed={mode === current}
                      onClick={() => void apply(mode)}
                    >
                      {words[mode]}
                    </Button>
                  );
                })}
              </div>
              {rule?.expires_at && <p>Ends {new Date(rule.expires_at).toLocaleString()}</p>}
              {undo && (
                <Button disabled={busy} onClick={() => void apply(undo)}>
                  Undo
                </Button>
              )}
            </>
          )}
        </details>
      )}
    </>
  );
}
