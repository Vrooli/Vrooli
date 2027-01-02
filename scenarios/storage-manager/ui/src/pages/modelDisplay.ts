import { strings } from "../consts/strings";
import { formatDate, formatNumber } from "../i18n/format";

const binaryUnits = ["B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"];

export function displayBytes(value: number | string | undefined, { signed = false }: { signed?: boolean } = {}) {
  if (value === undefined || value === "") return undefined;
  let bytes = Number(value);
  if (!Number.isFinite(bytes)) return undefined;
  let unit = 0;
  while (Math.abs(bytes) >= 1024 && unit < binaryUnits.length - 1) {
    bytes /= 1024;
    unit += 1;
  }
  return `${formatNumber(bytes, { maximumFractionDigits: unit === 0 ? 0 : 1, signDisplay: signed ? "exceptZero" : "auto" })} ${binaryUnits[unit]}`;
}

export function displayTime(value: string | undefined) {
  if (!value || value.startsWith("0001-01-01")) return undefined;
  const milliseconds = Date.parse(value);
  if (Number.isNaN(milliseconds)) return undefined;
  return formatDate(milliseconds, { dateStyle: "medium", timeStyle: "short" });
}

export function displayPercent(value: number) {
  return formatNumber(value / 100, { style: "percent", maximumFractionDigits: 1 });
}

export function displayDuration(seconds: number) {
  const [divisor, unit]: [number, string] = seconds >= 86400 ? [86400, "day"]
    : seconds >= 3600 ? [3600, "hour"]
    : seconds >= 60 ? [60, "minute"]
    : [1, "second"];
  return formatNumber(seconds / divisor, { style: "unit", unit, maximumFractionDigits: 1 });
}

export const modelRootKindKeys = {
  declared: strings.models.rootKind.declared,
  known_path: strings.models.rootKind.known_path,
  owner_reported: strings.models.rootKind.owner_reported,
};

export const modelPolicyKeys = {
  automatic: strings.models.policy.automatic,
  approval_required: strings.models.policy.approval_required,
  alarm_only: strings.models.policy.alarm_only,
  protected: strings.models.policy.protected,
  uncovered: strings.models.policy.uncovered,
  unknown: strings.models.policy.unknown,
};

export const modelStatusKeys = {
  absent: strings.models.status.absent,
  evicting: strings.models.status.evicting,
  failed: strings.models.status.failed,
  measured: strings.models.status.measured,
  observed: strings.models.status.observed,
  partial: strings.models.status.partial,
  removed: strings.models.status.removed,
  skipped: strings.models.status.skipped,
  unknown: strings.models.status.unknown,
};

export const modelBandKeys = {
  ok: strings.models.band.ok,
  notify: strings.models.band.notify,
  evict: strings.models.band.evict,
};
