import {
  HostCatalogKind as Kind,
  HostCatalogState as State,
  HostCatalogOperation as Operation,
  type HostCatalogItem,
} from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";
import { t } from "../i18n";
import { capital, size } from "./words";

const SHORT = /\b(cpu|dns|edac|ip|nat|nvidia|tcp|tpm)\b/gi;

export const plainName = (id: string): string => capital(id.replaceAll("_", " ")).replace(SHORT, (word) => word.toUpperCase());

export const kindKey = (kind: Kind): "tool" | "resource" | "safeguard" | "other" => {
  switch (kind) {
    case Kind.TOOL: return "tool";
    case Kind.RESOURCE: return "resource";
    case Kind.SAFEGUARD: return "safeguard";
    default: return "other";
  }
};

export const kindLabel = (kind: Kind): string => t(`advanced.kind.${kind === Kind.RESOURCE ? "part" : kindKey(kind)}`);

export const stateKey = (state: State): string => {
  switch (state) {
    case State.READY: return "ready";
    case State.MISSING: return "missing";
    case State.DEFERRED: return "deferred";
    case State.NOT_APPLICABLE: return "notApplicable";
    case State.UNSUPPORTED: return "unsupported";
    case State.PERMISSION_DENIED: return "permissionDenied";
    case State.CONTENT_MISMATCH: return "contentMismatch";
    case State.NOT_KNOWN: return "notKnown";
    default: return "unspecified";
  }
};

export const stateLabel = (state: State): string => t(`advanced.state.${stateKey(state)}`);

export const portableStatusKey = (status: string): string => {
  switch (status) {
    case "ready": return "ready";
    case "missing": return "missing";
    case "drifted": return "drifted";
    case "unsupported": return "unsupported";
    case "not_applicable": return "notApplicable";
    case "not_known": return "notKnown";
    default: return "notKnown";
  }
};

export const portableStatusLabel = (status: string): string => t(`advanced.media.status.${portableStatusKey(status)}`);

export const accountReasonKey = (reason: string): "occupied" | "unavailable" | "space" | "unsupported" | "changed" | "other" => {
  switch (reason.trim().toLowerCase()) {
    case "occupied": return "occupied";
    case "unavailable": return "unavailable";
    case "space": return "space";
    case "unsupported": return "unsupported";
    case "changed": return "changed";
    default: return "other";
  }
};

export const accountReasonLabel = (reason: string): string => t(`advanced.account.reason.${accountReasonKey(reason)}`);

export const itemName = (item: HostCatalogItem): string => {
  const name = item.plainName.trim();
  if (name) return name;
  if (item.id === "portable_ffmpeg" || item.name === "portable_ffmpeg") return t("advanced.media.heading");
  return plainName(item.name || item.id.split(":").at(-1) || item.id);
};

export const itemLine = (item: HostCatalogItem): string => item.plainLine.trim() || item.description.trim();

export const costText = (item: HostCatalogItem): string => {
  if (!item.costKnown) return item.costNote.trim() || t("advanced.costUnknown");
  const parts: string[] = [];
  if (item.downloadBytes > 0n) parts.push(t("advanced.costDownload", { size: size(item.downloadBytes) }));
  if (item.installBytes > 0n) parts.push(t("advanced.costInstall", { size: size(item.installBytes) }));
  return parts.join(" · ") || item.costNote.trim() || t("advanced.costUnknown");
};

export const hasOperation = (item: HostCatalogItem, operation: Operation): boolean => item.operations.includes(operation);

export const riskLabel = (risk: string): string => {
  const key = risk.trim().toLowerCase();
  return ["low", "medium", "high"].includes(key) ? t(`advanced.risk.${key}`) : key ? capital(key.replaceAll("_", " ")) : "";
};

export const privilegeLabel = (privilege: string): string => {
  const key = privilege.trim().toLowerCase();
  if (!key) return "";
  if (["user", "none", "self"].includes(key)) return t("advanced.privilege.user");
  if (["admin", "administrator", "root", "elevated", "sudo"].some((word) => key.includes(word))) return t("advanced.privilege.admin");
  return capital(key.replaceAll("_", " "));
};

export type KindFilter = "all" | "tool" | "resource" | "safeguard";
export type StatusFilter = "all" | "ready" | "attention" | "unavailable";
export type SortKey = "suggested" | "name" | "attention";

const isAttention = (state: State): boolean =>
  [State.MISSING, State.CONTENT_MISMATCH, State.PERMISSION_DENIED, State.NOT_KNOWN].includes(state);

const isUnavailable = (state: State): boolean =>
  [State.DEFERRED, State.NOT_APPLICABLE, State.UNSUPPORTED].includes(state);

export const matchesKind = (item: HostCatalogItem, filter: KindFilter): boolean =>
  filter === "all" || kindKey(item.kind) === filter;

export const matchesStatus = (item: HostCatalogItem, filter: StatusFilter): boolean => {
  if (filter === "all") return true;
  if (filter === "ready") return item.state === State.READY;
  if (filter === "attention") return isAttention(item.state);
  return isUnavailable(item.state);
};

export const matchesSearch = (item: HostCatalogItem, query: string): boolean => {
  const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (!terms.length) return true;
  const haystack = [
    item.id, item.name, item.plainName, item.plainLine, item.description, item.reason, item.notes,
    item.kind === Kind.RESOURCE ? "resources" : kindKey(item.kind),
    item.actionability, item.costNote, item.stateDetail, item.remediation, kindLabel(item.kind), stateLabel(item.state),
  ].join(" ").toLowerCase();
  return terms.every((term) => haystack.includes(term));
};

const statusRank = (state: State): number => {
  if (isAttention(state)) return 0;
  if (state === State.READY) return 1;
  if (state === State.UNSPECIFIED) return 2;
  return 3;
};

export const sortItems = (items: HostCatalogItem[], sort: SortKey): HostCatalogItem[] => {
  if (sort === "suggested") return items;
  return [...items].sort((a, b) => {
    if (sort === "name") return itemName(a).localeCompare(itemName(b), "en", { sensitivity: "base" }) || a.id.localeCompare(b.id);
    return statusRank(a.state) - statusRank(b.state) || itemName(a).localeCompare(itemName(b), "en", { sensitivity: "base" }) || a.id.localeCompare(b.id);
  });
};

/** Which rows need a person's attention now, for the filters and counts. */
export const attentionCount = (items: HostCatalogItem[]): number => items.filter((item) => isAttention(item.state)).length;
