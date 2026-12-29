import { url, type Corpus } from "./api";
export type Scope = {
  mode?: string;
  sourceKind?: string;
  publication: string;
  origin: string;
  authorId: string;
  from: string;
  through: string;
  deadline: string;
  limit: number;
  pageLimit: number;
};
export type Collection = Scope & {
  id: string;
  corpusId: string;
  revision: number;
  corpusRevision: number;
  status: "reading" | "paused" | "partial" | "review" | "cancelled";
  committed?: boolean;
  reason?: string;
  gaps?: string[];
  accepted: number;
  excluded: number;
  pages: number;
  importId?: string;
  retryAfter?: string;
  lastSourceId?: string;
};
export type AgentCard = { c: Corpus; run: Collection };
export type Access = { available: boolean; reason: string };
export const route = (c: Corpus, id: string) =>
  url(c, "collect") + "?agent=" + encodeURIComponent(id);
export const record = (id: string) => "collections/" + encodeURIComponent(id);
export const stamp = (s: string) => new Date(s).toLocaleString();
export function fieldValue(data: FormData, key: string) {
  const field = data.get(key);
  return typeof field === "string" ? field.trim() : "";
}
