import { useRef } from "react";
import { strings } from "../../../consts/strings";
import { WorkspaceAccount } from "../../../features/access/WorkspaceAccess";
import { useTranslation } from "../../../i18n";
import { formatDate, formatNumber } from "../../../i18n/format";
import { commandUuid } from "../../../lib/commandUuid";
import { useServiceHealth } from "../../data/health";
import { useAddSampleCalendar, useConnections, useDisconnectConnection } from "../../data/integrations";
import { backgroundExportUrl, isExportRunning, useBackgroundExport, useBackgroundExportCommand } from "../../data/portability";
import { reasonOf } from "../../data/rpcErrors";
import { PortfolioStatusRow } from "../../ui/PortfolioStatus";
import { useToast } from "../../state/toast";
import type { PaneProps } from "./SettingsPage";

const copy = strings.observatory.settings.about;
const exportCopy = strings.pages.portability.nativeExport;

export function AboutPane({ open }: PaneProps) {
  const { t } = useTranslation();
  const health = useServiceHealth();
  const h = health.data;
  const state = health.isPending ? t(copy.checking) : health.isError ? t(copy.unreachable) : t(h?.status === "healthy" ? copy.healthy : copy.degraded, { status: h?.status ?? "" });
  return (
    <>
      <div className="set-row">
        <div className="lab">{h?.version ? t(copy.versionOf, { version: h.version }) : t(copy.version)}<small>{state}</small></div>
      </div>
      <WorkspaceAccount />
      <PortfolioStatusRow />
      <div className="set-row">
        <div className="lab">{t(copy.diagnostics)}<small>{t(copy.diagnosticsHint)}</small></div>
        <button type="button" className="btn sm" onClick={() => open("diagnostics")}>{t(copy.open)}</button>
      </div>
    </>
  );
}

/** API health, a sample calendar for testing, connections, and background jobs. */
export function Diagnostics() {
  const { t } = useTranslation();
  const toast = useToast();
  const health = useServiceHealth();
  const connections = useConnections();
  const sample = useAddSampleCalendar();
  const disconnect = useDisconnectConnection();
  const failed = (error: unknown) => toast(t(copy.failed, { message: reasonOf(error) }));
  return (
    <>
      <div className="label" style={{ marginTop: 10 }}>{t(copy.api)}</div>
      {health.isError ? <p role="alert" className="muted">{t(copy.unreachable)}</p> : null}
      {health.data?.dependencies.map((d) => (
        <div className="set-row" key={d.name}>
          <div className="lab">{d.name}<small>{d.connected ? t(copy.connected, { ms: formatNumber(Math.round(d.latencyMs)) }) : d.error || t(copy.notConnected)}</small></div>
        </div>
      ))}
      <div className="label" style={{ marginTop: 18 }}>{t(copy.connections)}</div>
      {connections.data?.map((c) => (
        <div className="set-row" key={c.id}>
          <div className="lab">{c.name}<small>{c.message || c.status}</small></div>
          <button type="button" className="btn sm ghost" disabled={disconnect.isPending} onClick={() => disconnect.mutate(c, { onSuccess: () => toast(t(copy.disconnected, { name: c.name })), onError: failed })}>{t(copy.disconnect)}</button>
        </div>
      ))}
      <div className="set-row">
        <div className="lab">{t(copy.sample)}<small>{t(copy.sampleHint)}</small></div>
        <button type="button" className="btn sm" disabled={sample.isPending} onClick={() => sample.mutate(undefined, { onSuccess: () => toast(t(copy.sampleAdded)), onError: failed })}>{t(copy.add)}</button>
      </div>
      <div className="label" style={{ marginTop: 18 }}>{t(copy.jobs)}</div>
      <BackgroundExport />
    </>
  );
}

/** A full backup prepared on the server, for workspaces too large to download in one request. */
function BackgroundExport() {
  const { t } = useTranslation();
  const latest = useBackgroundExport();
  const command = useBackgroundExportCommand();
  const key = useRef<string>();
  const job = latest.data ?? null;
  const expired = job?.state === "ready" && Date.parse(job.expires_at) <= Date.now();
  const ready = job?.state === "ready" && !expired;
  const running = isExportRunning(job);
  const records = job ? ` · ${t(exportCopy.records, { records: formatNumber(job.records) })}` : "";
  return (
    <div className="set-row">
      <div className="lab">
        {t(exportCopy.title)}
        <small>
          {job ? t(expired ? exportCopy.expired : exportCopy.state[job.state]) : t(exportCopy.hint)}
          {ready || running ? records : ""}
          {job && ready ? ` · ${t(exportCopy.expires, { time: formatDate(new Date(job.expires_at), { dateStyle: "medium", timeStyle: "short" }) })}` : ""}
        </small>
      </div>
      {job && ready ? <a className="btn sm" href={backgroundExportUrl(job.id)} download>{t(exportCopy.download)}</a> : null}
      {job && (ready || running) ? (
        <button type="button" className="btn sm ghost" disabled={command.isPending} onClick={() => command.mutate({ discard: job.id })}>{t(running ? exportCopy.cancel : exportCopy.discard)}</button>
      ) : (
        <button type="button" className="btn sm" disabled={command.isPending || latest.isPending}
          onClick={() => { key.current ??= commandUuid(); command.mutate({ prepare: key.current }, { onSuccess: () => { key.current = undefined; } }); }}>
          {t(exportCopy.prepare)}
        </button>
      )}
    </div>
  );
}
