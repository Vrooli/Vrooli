import { useState, type FormEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Button } from "@vrooli/react-component-library/Button/2";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { manageKey, type KeyAction, type KeyConnector, type ManagedConnection } from "../api/monetization";
import { strings } from "../consts/strings";
import { APIError } from "../lib/errors";

const P = strings.integrationsPanel;
const field = "w-full rounded-md border border-wc-default bg-wc-surface p-2 text-wc-text-primary";

export default function KeyControls({ connection, connectors, initialConnector = "" }: {
  connection?: ManagedConnection;
  connectors?: KeyConnector[];
  initialConnector?: "browserbase" | "";
}) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const [editing, setEditing] = useState(Boolean(initialConnector));
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<"keyError" | "keyConflict" | "keyUpdated">();
  const [selectedConnector, setSelectedConnector] = useState<string>(initialConnector);
  const actions = connection?.supported_actions ?? [];
  const searchAction = actions.includes("disable-search") ? "disable-search" : actions.includes("enable-search") ? "enable-search" : undefined;
  const browserAction = actions.includes("disable-browserbase") ? "disable-browserbase" : actions.includes("enable-browserbase") ? "enable-browserbase" : undefined;
  const label = t(connection ? P.rotateKey : P.addKey);
  const selectedProvider = connectors?.find((item) => item.id === selectedConnector);

  // Keep secret inputs out of React state and the mutation cache.
  async function perform(action: KeyAction, form?: FormData) {
    if (busy) return;
    setResult(undefined);
    setBusy(true);
    try {
      function read(name: string) {
        const value = form?.get(name);
        return typeof value === "string" ? value : "";
      }
      const id = connection?.id ?? read("id").trim();
      const connector = connection?.connector_id ?? read("connector");
      await manageKey(action, connector, id, form ? read("value") : undefined);
      setEditing(false);
      setResult("keyUpdated");
    } catch (error) {
      setResult(error instanceof APIError && error.status === 409 ? "keyConflict" : "keyError");
    } finally {
      // A failed response can leave a pending operation in Hub.
      await client.invalidateQueries({ queryKey: ["integration-connections"] });
      setBusy(false);
      setConfirm(false);
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const input = event.currentTarget.elements.namedItem("value");
    if (input instanceof HTMLInputElement) input.value = "";
    void perform(connection ? "rotate" : "create", data);
  }

  return (
    <div className="my-3 grid gap-2 text-sm">
      {!editing && <div className="flex flex-wrap gap-2">
        {(!connection || actions.includes("rotate")) && (
          <Button size="sm" type="button" disabled={busy} onClick={() => { setResult(undefined); if (!connection) setSelectedConnector(initialConnector); setEditing(true); }}>{label}</Button>
        )}
        {actions.includes("probe") && (
          <Button size="sm" type="button" variant="secondary" disabled={busy} onClick={() => void perform("probe")}>{t(P.probeKey)}</Button>
        )}
        {actions.includes("delete") && (
          <Button size="sm" type="button" variant="ghost" disabled={busy} onClick={() => { setConfirm(true); }}>{t(P.removeConnection)}</Button>
        )}
      </div>}
      {!editing && browserAction && connection && (
        <div className="grid gap-2 border-t border-wc-default pt-3">
          <p>{t(browserAction === "disable-browserbase" ? P.browserConnected : P.browserAccess, { id: connection.id })}</p>
          <Button size="sm" type="button" variant="secondary" disabled={busy} onClick={() => void perform(browserAction)}>
            {t(browserAction === "disable-browserbase" ? P.disableBrowser : P.enableBrowser)}
          </Button>
        </div>
      )}
      {!editing && searchAction && connection && (
        <div className="grid gap-2 border-t border-wc-default pt-3">
          <p>{t(P.searchAccess, { id: connection.id })}</p>
          <Button size="sm" type="button" variant="secondary" disabled={busy} onClick={() => void perform(searchAction)}>
            {t(searchAction === "disable-search" ? P.disableSearch : P.enableSearch)}
          </Button>
        </div>
      )}
      {editing && <form className="grid gap-3" onSubmit={submit}>
        {!connection && <>
          <p>{t(P.keyHelp)}</p>
          <label>{t(P.chooseProvider)}
          <select required name="connector" className={field} value={selectedConnector} onChange={(event) => { setSelectedConnector(event.target.value); }} disabled={busy}>
              <option disabled value="">—</option>
              {connectors?.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
            </select>
          </label>
          {selectedProvider && <div className="grid gap-1 rounded-md border border-wc-default bg-wc-surface-raised p-3 text-xs text-wc-text-muted" aria-live="polite">
            {selectedProvider.purpose && <p className="m-0">{selectedProvider.purpose}</p>}
            {selectedProvider.scope && <p className="m-0">{t(P.keyScope, { scope: selectedProvider.scope })}</p>}
            {selectedProvider.id === "browserbase" ? <>
              <p className="m-0">{t(P.browserKeyHelp)}</p>
              {selectedProvider.key_page === "https://www.browserbase.com/settings" && (
                <a className="underline" href={selectedProvider.key_page} target="_blank" rel="noopener noreferrer">{t(P.browserSettings)}</a>
              )}
            </> : <>
            <p className="m-0">{t(selectedProvider.provider_check ? P.providerCheckSupported : P.providerCheckUnsupported)}</p>
            {!selectedProvider.provider_check && selectedProvider.provider_check_note && <p className="m-0">{selectedProvider.provider_check_note}</p>}
            </>}
          </div>}
          <label>{t(P.connectionId)}<input className={field} name="id" required maxLength={80} pattern={selectedConnector === "browserbase" ? "[a-zA-Z0-9][a-zA-Z0-9._\\-]*" : undefined} autoComplete="off" disabled={busy} /></label>
        </>}
        <label>{t(P.keyValue)}<input className={field} type="password" name="value" required autoComplete="new-password" disabled={busy} /></label>
        <div className="flex gap-2">
          <Button size="sm" type="submit" disabled={busy}>{label}</Button>
          <Button size="sm" type="button" variant="ghost" disabled={busy} onClick={() => { setEditing(false); setResult(undefined); }}>{t(P.keyCancel)}</Button>
        </div>
      </form>}
      {result && <p role={result === "keyUpdated" ? "status" : "alert"}>{t(P[result])}</p>}
      {result === "keyUpdated" && selectedConnector === "browserbase" && !connection && (
        <p>{t(P.browserKeySaved)}</p>
      )}
      <AlertDialog open={confirm} title={t(P.removeConnection)} description={t(P.keyDeleteConfirm, { id: connection?.id })}
        destructive busy={busy} onCancel={() => { setConfirm(false); }} onConfirm={() => void perform("delete")}
        confirmLabel={t(P.removeConnection)} cancelLabel={t(P.keyCancel)} />
    </div>
  );
}
