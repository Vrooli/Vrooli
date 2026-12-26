import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { restoreVaultItem, trashVaultItem, type VaultItem } from "../../lib/passwordManagerApi";

export function Duplicates({ copies: incoming, onChanged }: { copies: VaultItem[]; onChanged: () => void }) {
  const [copies] = useState(incoming);
  const [removed, setRemoved] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const change = async (id: string, restore: boolean) => {
    setBusy(true);
    try {
      if (restore) {
        await restoreVaultItem(id);
        setRemoved((list) => list.filter((value) => value !== id));
      } else {
        await trashVaultItem(id);
        setRemoved((list) => [...list, id]);
      }
      setError("");
      onChanged();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Couldn’t update the bin.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <div>
      {error && <p role="alert">{error}</p>}
      {copies.map((copy) => (
        <div className="request-row" key={copy.id}>
          <strong>{copy.name}</strong>
          <span>
            {copy.username} · {copy.uri}
          </span>
          <time>Changed {new Date(copy.updated_at).toLocaleString()}</time>
          {removed.includes(copy.id) ? (
            <Button disabled={busy} onClick={() => void change(copy.id, true)}>
              Restore {copy.name}
            </Button>
          ) : (
            <Button
              className="button-danger"
              disabled={busy || copies.length - removed.length < 2}
              onClick={() => void change(copy.id, false)}
            >
              Move {copy.name} to the bin
            </Button>
          )}
        </div>
      ))}
    </div>
  );
}
