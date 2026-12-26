import { readStoredChoice, writeStoredChoice, type Tuning } from "./useModelPolicy";

const key = "wc-launcher-model-return:v1";
const lifetime = 5 * 60_000;

export interface ModelDraft {
  choice: string;
  tuning?: Tuning;
}

type Checkpoint = {
  workspace: string;
  context: string;
  target: string;
  expires: number;
  draft: ModelDraft;
  options: boolean;
};

// This binds a UI hint to the original launcher. Access is always rechecked
// by the server. Never persist a command, path, search query or payment consent.
export async function fingerprint(value: string) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, "0")).join("");
}

export function clearReturn(record: string) {
  if (readStoredChoice(key) === record) writeStoredChoice(key, null);
}

export async function saveReturn(workspace: string, context: string, target: string, draft: ModelDraft, options: boolean) {
  const saved: Checkpoint = {
    workspace: await fingerprint(workspace), context: await fingerprint(context),
    target, draft, options, expires: Date.now() + lifetime,
  };
  const record = JSON.stringify(saved);
  writeStoredChoice(key, record);
  return record;
}

export async function loadReturn(workspace: string) {
  const record = readStoredChoice(key);
  if (!record) return;
  try {
    const saved: Checkpoint = JSON.parse(record);
    const tuning = saved.draft.tuning;
    const route: unknown = JSON.parse(saved.draft.choice);
    const now = Date.now();
    if (record.length > 4096 || !Number.isSafeInteger(saved.expires) || saved.expires <= now ||
        saved.expires > now + lifetime || typeof saved.target !== "string" || typeof saved.options !== "boolean" ||
        !Array.isArray(route) || route.length !== 2 || !route.every(part => typeof part === "string") ||
        (tuning !== undefined && (typeof tuning.effort !== "string" ||
          (tuning.contextLimit !== null && !Number.isSafeInteger(tuning.contextLimit))))) {
      clearReturn(record);
      return;
    }
    if (saved.workspace === await fingerprint(workspace) && readStoredChoice(key) === record) return { saved, record };
  } catch {
    clearReturn(record);
  }
}
