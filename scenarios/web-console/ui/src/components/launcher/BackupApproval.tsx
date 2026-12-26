import { useState } from "react";
import { approveCodingBackup } from "../../api/monetization";
import { errorReference, logActionFailure } from "../../lib/errors";

const BACKUP_DURATION_HOURS = 24;

/**
 * Explicit launcher consent for one aggregate credit cap. The server owns the
 * expiry, the parent key and its revocation; the plan-limit sheet offers the
 * same consent as part of its one-tap continue.
 */
export function BackupApproval({ harness, account, model, cap, capLabel, onApproved }: { harness: string; account: string; model: string; cap: number; capLabel: string; onApproved: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return <div className="space-y-2 text-xs">
    <p>Use credits when this plan is used up, up to {capLabel} total over the next {BACKUP_DURATION_HOURS} hours. New sessions and resumable runs may switch automatically. Live terminals still ask before restarting.</p>
    <button type="button" disabled={busy || !account || !model} className="min-h-11 rounded border border-wc-default px-3 disabled:opacity-50" onClick={() => {
      setBusy(true); setError("");
      void approveCodingBackup({ harness, business_account_id: account, model, max_credits: cap, expires_at: new Date(Date.now() + BACKUP_DURATION_HOURS * 3_600_000).toISOString(), automatic: true })
        .then(onApproved).catch((e: unknown) => {
          const info = logActionFailure("coding_backup.approve", e);
          const reference = errorReference(info);
          setError([info.message, info.recovery, reference ? `Reference: ${reference}` : ""].filter(Boolean).join(" "));
        }).finally(() => { setBusy(false); });
    }}>{busy ? "Saving…" : `Allow backup for ${String(BACKUP_DURATION_HOURS)} hours`}</button>
    {error && <p role="alert">{error}</p>}
  </div>;
}
