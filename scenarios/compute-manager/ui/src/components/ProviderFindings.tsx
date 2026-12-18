import { useQuery } from "@tanstack/react-query";
import { FindingKind, type Finding } from "@vrooli/proto-types/compute-manager/v1/reconcile/reconcile_pb";
import { Link } from "react-router-dom";
import { fetchOpenFindings } from "../api/compute";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const copy = strings.pages.findings;

export function useOpenFindings(enabled = true) {
  return useQuery({ queryKey: ["openFindings"], queryFn: fetchOpenFindings, enabled, retry: false, gcTime: 0 });
}

export function findingLabel(kind: FindingKind) {
  switch (kind) {
    case FindingKind.UNACCOUNTED_AT_PROVIDER: return copy.unaccounted;
    case FindingKind.DESTROYED_OUT_OF_BAND: return copy.absent;
    case FindingKind.STATE_DIVERGENCE: return copy.stateConflict;
    case FindingKind.COST_DIVERGENCE: return copy.usageConflict;
    default: return copy.unknown;
  }
}

export function FindingTarget({ row }: { row: Finding }) {
  const label = <bdi>{row.provider} · {row.providerInstanceId || "—"}</bdi>;
  return row.instanceId && ![".", ".."].includes(row.instanceId)
    ? <Link className="underline underline-offset-2" to={`/instances/${encodeURIComponent(row.instanceId)}`}>{label}</Link>
    : label;
}

function usage(detail: string) {
  try {
    const { metered_minutes: local, provider_minutes: billed, from, to } = JSON.parse(detail);
    const start = Date.parse(from);
    const end = Date.parse(to);
    if (Number.isSafeInteger(local) && Number.isSafeInteger(billed) && local >= 0 && billed >= 0 && end > start) {
      return { local, billed, start, end };
    }
  } catch { /* Older records can lack structured evidence. */ }
}

export function FindingDetail({ row }: { row: Finding }) {
  const { t, i18n } = useTranslation();
  const minutes = row.kind === FindingKind.COST_DIVERGENCE && usage(row.detail);
  if (!minutes) return t(row.kind === FindingKind.COST_DIVERGENCE ? copy.invoice : copy.checkProvider);
  const dates = new Intl.DateTimeFormat(i18n.language, { dateStyle: "medium", timeStyle: "short", timeZone: "UTC" });
  return <div className="grid gap-1">
    <span>{t(copy.minutes, minutes)}</span>
    <bdi className="text-sm text-muted">{dates.formatRange(minutes.start, minutes.end)} UTC</bdi>
    <span>{t(copy.invoice)}</span>
  </div>;
}
