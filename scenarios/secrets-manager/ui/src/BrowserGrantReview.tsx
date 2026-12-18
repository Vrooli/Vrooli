import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { SelectControl } from "./components/ui/select-control";
import { createGrant, type VaultItem, type Grant } from "./lib/passwordManagerApi";

export function browserRunId(search: string) {
  const ids = new URLSearchParams(search).getAll("browserRun");
  return ids.length === 1 && ids[0] && /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i.test(ids[0]) ? ids[0].toLowerCase() : "";
}

// Only the run ID comes from the link. The owner chooses the credential and
// its stored HTTPS origin here. A link cannot preselect broader privileges.
function savedOrigin(item: VaultItem) {
  if (item.trashed || item.type !== "login" || !item.username || !item.uri) return "";
  try {
    const url = new URL(item.uri);
    return url.protocol === "https:" && !url.username && !url.password ? url.origin : "";
  } catch {
    return "";
  }
}

export function BrowserGrantReview({ runId, items, unlocked, addLogin, refresh }: {
  runId: string;
  items: VaultItem[];
  unlocked: boolean;
  addLogin: () => void;
  refresh: () => Promise<void>;
}) {
  const [itemId, setItemId] = useState("");
  const [path, setPath] = useState("");
  const validPath = !path || (path.length <= 160 && /^(\/[a-z0-9_-]+)+$/.test(path));
  const [busy, setBusy] = useState(false);
  const [receipt, setReceipt] = useState<Grant | null>(null);
  const [failed, setFailed] = useState(false);
  const choices = items.filter(savedOrigin);
  const selected = choices.find(item => item.id === itemId);
  const origin = selected && savedOrigin(selected);

  async function approve() {
    if (!validPath || !unlocked || !selected || !origin || busy || receipt) return;
    setBusy(true);
    setFailed(false);
    try {
      const grant = await createGrant({
        vault_id: selected.vault_id,
        item_id: selected.id,
        principal_type: "agent",
        principal_id: "agent-run:" + runId,
        selector_mode: "current_snapshot",
        operations: path ? ["inject", "count_records:"+path] : ["inject"],
        target: origin,
        expires_at: new Date(Date.now() + 15 * 60_000).toISOString(),
      });
      setReceipt(grant);
      await refresh();
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }

  return <section className="panel-card browser-grant-review" aria-label="Review browser access">
    <h2>Allow a browser sign-in</h2>
    <p>Check this run ID against the request you expected. The link alone does not verify the requester.</p>
    <code>{runId}</code>
    {receipt ? <div role="status">
      <strong>Access granted until {new Date(receipt.expires_at).toLocaleTimeString()}</strong>
      <p>{receipt.target} · This run can find your approval automatically. Revoke it below.</p>
      <p>Grant ID <code>{receipt.id}</code></p>
      <p>Item ID <code>{receipt.item_id}</code></p>
    </div> : !unlocked ? <p>Sign in and unlock your vault to choose a login.</p> : <>
      <label>Saved login<SelectControl value={itemId} disabled={busy} onChange={event => {
        setItemId(event.target.value);
        setPath("");
      }}>
        <option value="">Select a login</option>
        {choices.map(item => <option key={item.id} value={item.id}>{item.name} · {item.username}</option>)}
      </SelectControl></label>
      <Button type="button" className="button button-quiet" disabled={busy} onClick={addLogin}>Add a login</Button>
      {origin ? <>
        <strong>{origin}</strong>
        <p>This run may sign in as {selected.username} at this site for 15 minutes. It cannot reveal or export your password.</p>
        <label>Optional record count path<Input disabled={busy} value={path} onChange={event => setPath(event.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} /></label>
        {path && (validPath ? <p>Also allow a GET of {origin}{path}. Only the number of records in the JSON array is returned.</p> : <p role="alert">Use a path starting with / and lowercase letters, digits, underscores or hyphens.</p>)}
        <Button type="button" className="button button-primary" disabled={busy || !validPath} onClick={() => void approve()}>{busy ? "Granting…" : "Allow for 15 minutes"}</Button>
      </> : <p>Choose a login with a saved username and HTTPS website.</p>}
      {failed && <p role="alert">Could not confirm access. Check the grants below before trying again.</p>}
    </>}
  </section>;
}
