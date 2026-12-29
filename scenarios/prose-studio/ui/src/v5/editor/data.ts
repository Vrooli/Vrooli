import { useQuery } from "@tanstack/react-query";
import type { CandidateAuthorChecks } from "../../api/studio";
import { desk, deskKeys, type Piece, type Version } from "../desk";

export const instructionalRoute = "instructional";
export type Feedback = {
  newBrief?: boolean;
  route?: string;
  id: string;
  pieceId: string;
  generation: number;
  baseId: string;
  baseText?: string;
  createdAt: string;
  message: string;
  passage?: string;
  count: number;
  status:
    | "saved"
    | "queued"
    | "running"
    | "failed"
    | "interrupted"
    | "available"
    | "applied"
    | "discarded"
    | "cancelled";
  error?: string;
  runId?: string;
  candidates?: string[];
  authorChecks?: CandidateAuthorChecks[];
  resultId?: string;
  selected?: string[];
  version?: number;
  editedCandidate?: string;
  token?: string;
};
export type Comparison = {
  baseText: string;
  currentText: string;
  candidate: string;
  stale: boolean;
  hunks: {
    id: string;
    before: string;
    after: string;
    start: number;
    end: number;
  }[];
  preview: string;
  token: string;
};
export type Draft = Pick<
  Piece,
  "title" | "text" | "format" | "brief" | "voice" | "source" | "situation"
>;
export const path = (id: string, view = "write") =>
  "/pieces/" + encodeURIComponent(id) + "/" + view;
export const piecePath = (id: string) => "/pieces/" + encodeURIComponent(id);
export const fetchPiece = (id: string) => desk<Piece>(piecePath(id));
export function useVersions(id: string) {
  return useQuery({
    queryKey: [...deskKeys.piece(id), "versions"],
    queryFn: () => desk<{ versions: Version[] }>(piecePath(id) + "/versions"),
  });
}
export function active(request: Feedback) {
  return request.status === "running" || request.status === "queued";
}
export function useRequests(id: string) {
  return useQuery({
    queryKey: [...deskKeys.piece(id), "requests"],
    queryFn: () => desk<Feedback[]>(piecePath(id) + "/requests"),
    refetchInterval: (q) => (q.state.data?.some(active) ? 2000 : false),
  });
}
export const words = (text: string) => text.match(/\S+/gu)?.length ?? 0;
export const stamp = (date: string) =>
  new Date(date).toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });
export function download(
  name: string,
  content: string | Blob,
  mime = "text/plain",
) {
  const a = document.createElement("a");
  a.download = name.replace(/[\\/:*?"<>|]/g, "_");
  a.href = URL.createObjectURL(
    typeof content === "string"
      ? new Blob([content], { type: mime + ";charset=utf-8" })
      : content,
  );
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 30000);
}
export function unique(text: string, quote: string) {
  return (
    !!quote &&
    text.indexOf(quote) >= 0 &&
    text.indexOf(quote) === text.lastIndexOf(quote)
  );
}
export const errorMessage = (err: unknown) =>
  err instanceof Error ? err.message : String(err);
export function preview(diff: Comparison, selected: Set<string>) {
  let cursor = 0,
    text = "";
  for (const h of diff.hunks) {
    text +=
      diff.currentText.slice(cursor, h.start) +
      (selected.has(h.id) ? h.after : h.before);
    cursor = h.end;
  }
  return text + diff.currentText.slice(cursor);
}
export function routeState(state: unknown) {
  return {
    receipt:
      state &&
      typeof state === "object" &&
      "receipt" in state &&
      typeof state.receipt === "number"
        ? state.receipt
        : undefined,
    revision:
      state &&
      typeof state === "object" &&
      "revision" in state &&
      typeof state.revision === "string"
        ? state.revision
        : undefined,
  };
}

export function requestPath(id: string) {
  return "/requests/" + encodeURIComponent(id);
}
