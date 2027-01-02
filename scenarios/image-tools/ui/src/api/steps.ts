import { decodeApiError, restApiUrl, uploadFile } from "./client";

export interface StepResult {
  cover?: boolean;
  ref: string;
  recipe: string;
  job_id?: string;
  model?: string;
  seed?: number;
}
export interface Step {
  generation_only?: boolean;
  cover?: boolean;
  id: string;
  tool: string;
  params?: Record<string, unknown>;
  off?: boolean;
  /** Previous enabled step by default. An earlier id or "original" makes a branch. */
  from?: string;
  input_ref?: string;
  reference_step?: string;
  reference_ref?: string;
  mask_ref?: string;
  plates?: { ref: string; x: number; y: number; width: number; height: number }[];
  model?: string;
  seed?: number;
  /** An explicit choice to keep a result when a previous step changed. */
  use_ref?: string;
  state?: "off" | "quick" | "waiting" | "good" | "old";
  recipe?: string;
  result_ref?: string;
  job_id?: string;
  error?: string;
  results?: StepResult[];
  slow?: boolean;
}
export type PictureKind = "picture" | "draft" | "tool";
export interface StepInput {
  photo_id?: string;
  input_ref?: string;
  title?: string;
  kind?: PictureKind;
  asks?: string[];
  steps: Step[];
  base_revision?: string;
}
export interface Picture extends StepInput {
  review_stage?: string;
  active_job?: {
    id?: string;
    state: "queued" | "admitting" | "running" | "canceling";
    progress: number;
    stage?: string;
    started_at?: string;
    start_after?: string;
    capacity_wait?: boolean;
    waiting_since?: string;
    shortfall?: {pool:"cpu"|"ram"|"vram";available:number;requested:number};
    retrying?: boolean;
  };
  builtin?: boolean;
  cover?: boolean;
  input_cover?: boolean;
  id: string;
  revision: string;
  title: string;
  kind: PictureKind;
  created_at: string;
  versions: { cover?: boolean; revision: string; created_at: string; result_ref?: string }[];
  status: "draft" | "running" | "completed" | "failed" | "stale";
  result_ref?: string;
  error?: string;
}
export interface StepAsset {
  ref: string;
  width: number;
  height: number;
  mime: string;
}

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isPicture(value: unknown): value is Picture {
  const covered = (v: unknown) => record(v) && (v.cover === undefined || typeof v.cover === "boolean");
  const active = (v: unknown) => v === undefined || record(v) &&
    typeof v.id === "string" && !!v.id && typeof v.state === "string" &&
    ["queued", "admitting", "running", "canceling"].includes(v.state) &&
    typeof v.progress === "number" && v.progress >= 0 && v.progress <= 100 &&
    (v.stage === undefined || typeof v.stage === "string") &&
    (v.started_at === undefined || typeof v.started_at === "string" && Number.isFinite(Date.parse(v.started_at))) &&
    (v.capacity_wait === undefined || typeof v.capacity_wait === "boolean") &&
    (v.waiting_since===undefined || typeof v.waiting_since==="string" && Number.isFinite(Date.parse(v.waiting_since))) &&
    (v.shortfall===undefined || record(v.shortfall) && typeof v.shortfall.pool==="string" &&
      ["cpu","ram","vram"].includes(v.shortfall.pool) && typeof v.shortfall.available==="number" &&
      Number.isSafeInteger(v.shortfall.available) && v.shortfall.available>=0 && typeof v.shortfall.requested==="number" &&
      Number.isSafeInteger(v.shortfall.requested) && v.shortfall.requested>v.shortfall.available) &&
    (v.retrying === undefined || typeof v.retrying === "boolean") &&
    (v.start_after === undefined || typeof v.start_after === "string");
  return record(value) && covered(value) && (value.input_cover === undefined || typeof value.input_cover === "boolean") && typeof value.id === "string" && typeof value.title === "string" &&
    typeof value.created_at === "string" && typeof value.revision === "string" &&
    typeof value.kind === "string" && ["picture", "draft", "tool"].includes(value.kind) &&
    typeof value.status === "string" && ["draft", "running", "completed", "failed", "stale"].includes(value.status) && (value.review_stage===undefined || typeof value.review_stage==="string") && active(value.active_job) &&
    Array.isArray(value.steps) && value.steps.every((s: unknown) =>
      record(s) && covered(s) && typeof s.id === "string" && typeof s.tool === "string" &&
      (s.results === undefined || Array.isArray(s.results) && s.results.every((r: unknown) =>
        record(r) && covered(r) && typeof r.ref === "string" && typeof r.recipe === "string"))) &&
    Array.isArray(value.versions) && value.versions.every((v: unknown) =>
      record(v) && covered(v) && typeof v.revision === "string" && typeof v.created_at === "string");
}

async function read(path: string, method = "GET", input?: unknown, signal?: AbortSignal): Promise<unknown> {
  const response = await fetch(restApiUrl(`/steps${path}`), {
    method, cache: "no-store", signal,
    headers: input ? { "Content-Type": "application/json" } : {},
    body: input ? JSON.stringify(input) : undefined,
  });
  if (!response.ok) throw await decodeApiError(response);
  return response.json();
}

async function request(path: string, method = "GET", input?: unknown, signal?: AbortSignal): Promise<Picture> {
  const body = await read(path, method, input, signal);
  if (!isPicture(body)) throw new Error("Could not read the saved picture.");
  return body;
}

// Only user choices cross back to the server. History and state are server-owned.
function editBody({ photo_id, input_ref, title, kind, asks, steps, base_revision }: StepInput) {
  return { photo_id, input_ref, title, kind, asks, base_revision, steps: steps.map(s => ({
    id: s.id, tool: s.tool, generation_only: s.generation_only, params: s.params, from: s.from, input_ref: s.input_ref, off: s.off,
    mask_ref: s.mask_ref, plates: s.plates, reference_ref: s.reference_ref, reference_step: s.reference_step,
    model: s.model, seed: s.seed, use_ref: s.use_ref,
  })) };
}
const item = (id: string) => `/${encodeURIComponent(id)}`;
export const stepsApi = {
  async list(filters: { photo_id?: string; kind?: PictureKind | "creations"; job_id?: string } = {}): Promise<Picture[]> {
    const query = new URLSearchParams();
    if (filters.kind) query.set("kind", filters.kind);
    if (filters.photo_id) query.set("photo_id", filters.photo_id);
    if (filters.job_id) query.set("job_id", filters.job_id);
    const body = await read(`?${query}`);
    if (!record(body) || !Array.isArray(body.items) || !body.items.every(isPicture)) {
      throw new Error("Could not read the saved pictures.");
    }
    return body.items;
  },
  async batch(photo_id: string, steps: Step[]) {
    const body = await read("/batch", "POST", editBody({ photo_id, steps }));
    if (!record(body) || typeof body.before !== "string" || !isPicture(body.picture)) {
      throw new Error("Could not read the changed photo.");
    }
    return { before: body.before, picture: body.picture };
  },
  load: (id: string, revision?: string, signal?: AbortSignal) =>
    request(item(id) + (revision ? `?revision=${encodeURIComponent(revision)}` : ""), "GET", undefined, signal),
  create: (input: StepInput) => request("", "POST", editBody(input)),
  update: (id: string, input: StepInput) => request(item(id), "PUT", editBody(input)),
  restore: (id: string, revision: string, base_revision?: string) => request(`${item(id)}/restore`, "POST", { revision, base_revision }),
  render: (id: string, revision: string, remake = false, consent_step?:string) =>
    request(`${item(id)}/render`, "POST", { revision, remake, consent_step }),
  async preview(input_ref: string, step: Step, max_edge = 256, signal?: AbortSignal): Promise<Blob> {
    const response = await fetch(restApiUrl("/steps/preview"), {
      method: "POST", headers: { "Content-Type": "application/json" }, cache: "no-store",
      signal, body: JSON.stringify({ input_ref, step: editBody({ steps: [step] }).steps[0], max_edge }),
    });
    if (!response.ok) throw await decodeApiError(response);
    return response.blob();
  },
  async keep(ref: string) {
    const body = await read("/keep", "POST", { ref });
    if (!record(body) || body.ref !== ref) throw new Error("Could not confirm the saved result.");
    return { ref };
  },
  async upload(file: Blob, signal?: AbortSignal): Promise<StepAsset> {
    const data = new FormData();
    data.append("file", file);
    const response = await uploadFile("/steps/assets", data, {signal});
    if (!response.ok) throw await decodeApiError(response);
    const body: unknown = await response.json();
    if (!record(body) || typeof body.ref !== "string" || typeof body.mime !== "string" ||
      typeof body.width !== "number" || typeof body.height !== "number") {
      throw new Error("Could not read the uploaded file.");
    }
    return { ref: body.ref, mime: body.mime, width: body.width, height: body.height };
  },
};
