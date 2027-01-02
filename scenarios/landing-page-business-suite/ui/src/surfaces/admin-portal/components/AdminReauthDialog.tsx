import { useState } from "react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";

export function AdminReauthDialog({ onSubmit, onPasskey, onCancel }: {
  onSubmit: (password: string, totp: string, recovery: string) => Promise<void>;
  onPasskey?: (password: string) => Promise<void>;
  onCancel: () => void;
}) {
  const [password, setPassword] = useState("");
  const [totp, setTotp] = useState("");
  const [recovery, setRecovery] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const run = async (action: () => Promise<void>, fallback: string) => {
    setBusy(true); setError("");
    try { await action(); }
    catch (cause) { setError(cause instanceof Error ? cause.message : fallback); }
    finally { setBusy(false); }
  };
  const usePasskey = async () => {
    if (!password) { setError("Enter your password first."); return; }
    await onPasskey?.(password);
  };
  return <ResponsiveDialog open onClose={() => { if (!busy) onCancel(); }}
    title="Confirm administrator access" closeLabel="Close administrator access check" size="sm"
    panelClassName="border border-app-foreground/10 bg-app-surface text-app-foreground shadow-2xl" contentClassName="space-y-3">
    <p className="-mt-3 text-sm text-app-muted-foreground">This action needs a recent password and second-factor check.</p>
    <label className="block text-sm text-app-muted-foreground">Password<input autoFocus type="password" value={password} onChange={e => setPassword(e.target.value)} className="mt-1 w-full rounded border bg-app-surface p-2" /></label>
    <label className="block text-sm text-app-muted-foreground">TOTP code<input inputMode="numeric" value={totp} onChange={e => setTotp(e.target.value)} className="mt-1 w-full rounded border bg-app-surface p-2" /></label>
    <label className="block text-sm text-app-muted-foreground">Recovery code (alternative)<input value={recovery} onChange={e => setRecovery(e.target.value)} className="mt-1 w-full rounded border bg-app-surface p-2" /></label>
    {error && <p role="alert" className="text-sm text-app-danger">{error}</p>}
    <div className="flex flex-wrap justify-end gap-2 pt-2">
      <button type="button" onClick={onCancel} disabled={busy} className="rounded border px-3 py-2 text-app-muted-foreground">Cancel</button>
      {onPasskey && <button type="button" onClick={() => void run(usePasskey, "Passkey verification failed")} disabled={busy} className="rounded border px-3 py-2 text-app-muted-foreground">Use a passkey</button>}
      <button type="button" onClick={() => void run(() => onSubmit(password, totp, recovery), "Reauthentication failed")} disabled={busy || !password || (!totp && !recovery)} className="rounded bg-app-primary px-3 py-2 text-app-foreground">{busy ? "Checking…" : "Confirm"}</button>
    </div>
  </ResponsiveDialog>;
}
