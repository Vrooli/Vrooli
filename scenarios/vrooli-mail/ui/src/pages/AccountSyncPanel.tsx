import { useCallback, useEffect, useRef, useState } from "react";
import type { SyncResponse } from "@vrooli/proto-types/vrooli-mail/v1/accounts/accounts_pb";
import { accountsClient } from "../api/drafts";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";

export function AccountSyncPanel({ accountId, label, onUpdated }: { accountId: string; label: string; onUpdated: () => void }) {
  const { t } = useTranslation();
  const [status, setStatus] = useState<SyncResponse>(); const [working, setWorking] = useState(false); const [error, setError] = useState<"status" | "operation" | "">("");
  const active = useRef(true); const inFlight = useRef(false);
  const onUpdatedRef = useRef(onUpdated); onUpdatedRef.current = onUpdated;
  useEffect(() => { active.current = true; return () => { active.current = false; }; }, []);
  const refresh = useCallback(async (refreshMessages = false) => {
    if (inFlight.current) return;
    inFlight.current = true; setWorking(true); setError("");
    try { const value = await accountsClient.getSyncStatus({ accountId }); if (active.current) { setStatus(value); if (refreshMessages) onUpdatedRef.current(); } }
    catch { if (active.current) { setStatus(undefined); setError("status"); } }
    finally { inFlight.current = false; if (active.current) setWorking(false); }
  }, [accountId]);
  useEffect(() => { void refresh(); }, [refresh]);
  const act = async (mode: "full" | "incremental" | "advance") => {
    if (inFlight.current || !status) return;
    inFlight.current = true; setWorking(true); setError("");
    try {
      const value = mode === "advance" ? await accountsClient.advanceSync({ accountId }) : await accountsClient.startSync({ accountId, mode });
      if (active.current) { setStatus(value); onUpdated(); }
    } catch { if (active.current) { setStatus(undefined); setError("operation"); } }
    finally { inFlight.current = false; if (active.current) setWorking(false); }
  };
  const phase = status?.phase === "not_started" ? strings.mailSync.notStarted : status?.phase === "full" ? strings.mailSync.full : status?.phase === "catchup" ? strings.mailSync.catchup : status?.phase === "idle" ? strings.mailSync.idle : strings.mailSync.unknown;
  const updated = status && status.updatedUnixMs > 0n && status.updatedUnixMs <= BigInt(Number.MAX_SAFE_INTEGER) ? new Date(Number(status.updatedUnixMs)) : undefined;
  return <section className="mail-sync" aria-label={`${t(strings.mailSync.title)} · ${label}`}>
    <h3>{label}</h3>
    {working && <p role="status">{status ? t(strings.mailSync.working) : t(strings.mailSync.loading)}</p>}
    {error && <p role="alert">{t(error === "operation" ? strings.mailSync.uncertain : strings.mailSync.unavailable)}</p>}
    {status && <><p>{t(phase)}</p><dl><div><dt>{t(strings.mailSync.count)}</dt><dd>{status.capturedCount.toString()}</dd></div><div><dt>{t(strings.mailSync.lastUpdated)}</dt><dd>{updated && !Number.isNaN(updated.getTime()) ? updated.toLocaleString() : t(strings.mailSync.noTime)}</dd></div></dl>{status.reconcilingFullScan && <p>{t(strings.mailSync.fullNotice)}</p>}</>}
    <div className="mail-sync-actions">
      <RclButton type="button" disabled={working} onClick={() => void refresh(true)}>{t(strings.mailSync.refresh)}</RclButton>
      {(status?.phase === "not_started" || status?.phase === "idle") && <RclButton type="button" disabled={working} onClick={() => void act("full")}>{t(strings.mailSync.startFull)}</RclButton>}
      {status?.phase === "idle" && <RclButton type="button" disabled={working} onClick={() => void act("incremental")}>{t(strings.mailSync.startIncremental)}</RclButton>}
      {(status?.phase === "full" || status?.phase === "catchup") && <RclButton type="button" disabled={working} onClick={() => void act("advance")}>{t(strings.mailSync.advance)}</RclButton>}
    </div>
  </section>;
}
