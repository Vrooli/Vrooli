import { useCallback, useEffect, useRef, useState } from "react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { Select } from "@vrooli/react-component-library/Select/2";
import { approveCodingBackup, getCodingBackup, removeCodingBackup, restartCodingSource, type CodingBackupStatus } from "../api/monetization";
import { modelSelectionClient } from "../api/modelSelection";
import { createFailureSequenceReporter, errorReference, logActionFailure, toQueryErrorInfo } from "../lib/errors";
import { useBusinessAccounts } from "../hooks/useBusinessAccountData";

const BACKUP_DURATION_HOURS: number = 24;
const BACKUP_DURATION_MS = BACKUP_DURATION_HOURS * 60 * 60 * 1000;
const BACKUP_CREDIT_CAPS = [1000, 5000, 10000] as const;

function visibleError(operation: string, cause: unknown): string {
  const info = logActionFailure(operation, cause);
  const reference = errorReference(info);
  return [info.message, info.recovery, reference ? `Reference: ${reference}` : ""].filter(Boolean).join(" ");
}

/** Explicitly grants one aggregate cap; the server owns its expiry and keys. */
export function BackupApproval({ harness, account, model, cap, onApproved }: { harness: string; account: string; model: string; cap: number; onApproved: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return <div className="space-y-2 text-xs">
    <p>Use credits when this plan is used up, up to {cap.toLocaleString()} credits total over the next {BACKUP_DURATION_HOURS} hours. New sessions and resumable runs may switch automatically. Live terminals still ask before restarting.</p>
    <button type="button" disabled={busy || !account || !model} className="min-h-11 rounded border border-wc-default px-3 disabled:opacity-50" onClick={() => {
      setBusy(true); setError("");
      void approveCodingBackup({ harness, business_account_id: account, model, max_credits: cap, expires_at: new Date(Date.now() + BACKUP_DURATION_MS).toISOString(), automatic: true })
        .then(onApproved).catch((e: unknown) => { setError(visibleError("coding_backup.approve", e)); }).finally(() => { setBusy(false); });
    }}>{busy ? "Saving…" : `Allow backup for ${BACKUP_DURATION_HOURS.toLocaleString()} hours`}</button>
    {error && <p role="alert">{error}</p>}
  </div>;
}

export function CodingBackup({ sessionId, onRestarted }: { sessionId: string; onRestarted?: (id: string) => void }) {
  const [status, setStatus] = useState<CodingBackupStatus | null>(null);
  const [statusUnavailable, setStatusUnavailable] = useState(false);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [account, setAccount] = useState("");
  const [models, setModels] = useState<{ value: string; label: string }[]>([]);
  const [model, setModel] = useState("");
  const [cap, setCap] = useState<number>(BACKUP_CREDIT_CAPS[1]);
  const accountsQuery = useBusinessAccounts(open && !status?.consent && !status?.on_credits && !status?.revocation_pending);
  const accounts = accountsQuery.data;
  const accountsError = accountsQuery.error ? toQueryErrorInfo(accountsQuery.error).message : "";
  const statusFailureReporter = useRef(createFailureSequenceReporter("coding_backup.status.load"));
  const harness = status?.limit.harness === "claude" ? "opencode" : status?.limit.harness ?? "";
  const loadStatus = useCallback(async () => {
    try {
      const value = await getCodingBackup("", sessionId);
      statusFailureReporter.current.reset();
      return value;
    } catch (cause) {
      statusFailureReporter.current.report(cause, { session_id: sessionId });
      throw cause;
    }
  }, [sessionId]);
  const refresh = useCallback(() => {
    void loadStatus().then((value) => { setStatus(value); setStatusUnavailable(false); }).catch(() => { setStatus(null); setStatusUnavailable(true); });
  }, [loadStatus]);
  useEffect(() => {
    let active = true;
    statusFailureReporter.current.reset();
    const read = () => { void loadStatus().then((s) => { if (active) { setStatus(s); setStatusUnavailable(false); } }).catch(() => { if (active) { setStatus(null); setStatusUnavailable(true); } }); };
    read(); const timer = window.setInterval(read, 30_000);
    return () => { active = false; window.clearInterval(timer); };
  }, [sessionId, loadStatus]);
  useEffect(() => {
    if (accountsQuery.isSuccess && !accountsQuery.isFetching && !accounts.some((item) => item.id === account)) {
      setAccount(accounts[0]?.id ?? "");
    }
  }, [account, accounts, accountsQuery.isFetching, accountsQuery.isSuccess]);
  useEffect(() => {
    setModels([]); setModel("");
    if (!open || !account || !harness) return;
    let active = true;
    void modelSelectionClient.getRoleModelChoices({ agentId: harness, targetId: "local", launchCommand: harness, businessAccountId: account }).then((r) => {
      if (!active) return;
      const options = r.choices.filter((c) => c.source === "vrooli-credits").map((c) => ({ value: c.model, label: c.displayName }));
      setModels(options); setModel(options[0]?.value ?? "");
      if (!options.length) setError(r.detail || "No model is eligible for this harness.");
    }).catch((e: unknown) => { if (active) setError(visibleError("coding_backup.models.list", e)); });
    return () => { active = false; };
  }, [open, account, harness]);
  if (!status) return statusUnavailable ? <div role="status" className="flex items-center gap-2 text-xs text-wc-warning"><span>Credit backup status is unavailable.</span><button type="button" className="underline" onClick={() => { refresh(); }}>Retry</button></div> : null;
  if (!status.revocation_pending && !status.on_credits && status.decision === "subscription") return null;
  const restart = (source: "credits" | "subscription") => {
    setBusy(true); setError("");
    void restartCodingSource(sessionId, source, harness).then((created) => {
      onRestarted?.(created.id);
      setOpen(false);
    }).catch((e: unknown) => { setError(visibleError("coding_backup.source.restart", e)); }).finally(() => { setBusy(false); });
  };
  return <>
    <button type="button" data-testid="coding-backup-status" className="min-h-7 rounded px-2 text-xs text-wc-warning" onClick={() => { setOpen(true); }}>{status.revocation_pending ? "Key revocation pending" : status.on_credits ? "Vrooli credits" : "Plan limit · options"}</button>
    {open && <ResponsiveDialog open avoidKeyboard onClose={() => { setOpen(false); }} size="sm" title={status.on_credits ? "Using Vrooli credits" : "Plan used up"} closeLabel="Close" testId="coding-backup-dialog">
      <div className="space-y-4 p-4 text-sm">
        <p>{status.limit.harness === "claude" ? "Claude Code cannot use this credit route. You can wait, use your own Anthropic credential, or start OpenCode with a summary." : "Switching starts a new session with a summary of the recent conversation. Your original session remains available."}</p>
        {status.limit.resets_at && !status.limit.resets_at.startsWith("0001-") && <p>Plan resets {new Date(status.limit.resets_at).toLocaleString()}.</p>}
        {status.revocation_pending ? <p>New backup launches are disabled. Existing keys may still work until revocation succeeds or they expire.</p> : status.on_credits ? <button type="button" disabled={busy} onClick={() => { restart("subscription"); }} className="min-h-11 rounded border px-3">Start on my own account</button>
          : status.consent ? <><p>Approved cap: {status.consent.max_credits.toLocaleString()} credits total, until {new Date(status.consent.expires_at).toLocaleString()}.</p><button type="button" disabled={busy} onClick={() => { restart("credits"); }} className="min-h-11 rounded border px-3">{status.limit.harness === "claude" ? "Start OpenCode on credits" : "Continue on credits"}</button></>
            : <><Select aria-label="Billing account" value={account} options={accounts.map((a) => ({ value: a.id, label: a.display_name }))} onValueChange={setAccount} /><Select aria-label="Backup model" value={model} options={models} onValueChange={setModel} /><Select aria-label="Backup credit cap" value={String(cap)} options={BACKUP_CREDIT_CAPS.map((n) => ({ value: String(n), label: `${n.toLocaleString()} credits` }))} onValueChange={(n) => { setCap(Number(n)); }} /><BackupApproval harness={harness} account={account} model={model} cap={cap} onApproved={() => { refresh(); }} /></>}
        {(status.consent || status.revocation_pending) && <button type="button" disabled={busy} onClick={() => { void removeCodingBackup(harness).then(refresh).catch((e: unknown) => { setError(visibleError("coding_backup.revoke", e)); refresh(); }); }} className="min-h-11 px-3">{status.revocation_pending ? "Retry key revocation" : "Turn off backup and revoke its keys"}</button>}
        <button type="button" onClick={() => { setOpen(false); }} className="min-h-11 px-3">Wait / keep this session</button>
        {(error || accountsError) && <p role="alert" className="text-wc-error-text">{error || accountsError}</p>}
      </div>
    </ResponsiveDialog>}
  </>;
}
