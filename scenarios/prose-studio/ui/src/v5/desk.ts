import { buildApiUrl } from "@vrooli/api-base";
import type { AuthorCheck } from "../api/studio";
import { API_BASE, ApiError, decodeApiError } from "../api/client";

// Replaying a missing or forbidden workspace link cannot open the record.
// Preserve the query client's three retries for network and service failures.
export function retryDeskRead(failures: number, error: Error) {
  if (
    error instanceof ApiError &&
    [400, 401, 403, 404, 410].includes(error.status)
  )
    return false;
  return failures < 3;
}

export type Status = "unreviewed" | "changed" | "open" | "pending" | "reviewed";
type Summary = {
  id: string;
  title: string;
  format: string;
  generation: number;
  updatedAt: string;
  words: number;
  openNotes: number;
  status: Status;
};
export type Project = Summary & {
  artwork: string;
  pinned: boolean;
  archived: boolean;
  unfiled: boolean;
  matchedPieceId?: string;
  pieces: PieceSummary[];
};
export type PieceSummary = Summary & {
  reviewed?: boolean;
  projectId: string;
  position: number;
  cut: boolean;
  headId: string;
  runId: string;
  version: number;
};
export type Piece = PieceSummary & {
  text: string;
  notes: Note[];
  brief?: string;
  voice?: string;
  situation?: string;
  source?: string;
  reviewNote?: string;
  currentChecks?: AuthorCheck[];
};
export type Version = Pick<
  Piece,
  | "title"
  | "format"
  | "id"
  | "runId"
  | "version"
  | "text"
  | "brief"
  | "voice"
  | "source"
  | "situation"
> & {
  pieceId: string;
  label: string;
  actor: string;
  createdAt: string;
  parentId: string;
  restoreId: string;
};
export type Note = {
  pieceId?: string;
  id: string;
  text: string;
  quote: string;
  resolved: boolean;
  createdAt: string;
  revisionId: string;
  anchored: boolean;
  reason?: string;
  peerId?: string;
};
export type Projects = {
  projects: Project[];
  formats: string[];
  nextCursor?: string;
  total: number;
};
export const deskKeys = {
  all: ["desk"],
  project: (id: string) => ["desk", "project", id],
  piece: (id: string) => ["desk", "piece", id],
};

export async function desk<T>(
  path: string,
  method = "GET",
  body?: unknown,
  generation?: number,
  key?: string,
): Promise<T> {
  const headers = new Headers();
  if (body !== undefined) headers.set("Content-Type", "application/json");
  if (generation !== undefined) headers.set("If-Match", `"${generation}"`);
  if (key) headers.set("Idempotency-Key", key);
  const result = await fetch(
    buildApiUrl("/api/v1/studio" + path, { baseUrl: API_BASE }),
    {
      method,
      headers,
      body: JSON.stringify(body),
      cache: "no-store",
    },
  );
  if (!result.ok) throw await decodeApiError(result);
  const data = (await result.json()) as T;
  return data;
}
