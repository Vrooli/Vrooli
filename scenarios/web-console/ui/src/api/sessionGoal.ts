import { authenticatedRestFetch } from "./client";
import { requireSuccessfulResponse } from "../lib/errors";

export class GoalDisplayConflict extends Error {
  constructor(readonly confirmation: string) {
    super(
      "OpenCode is idle but the terminal keeps redrawing. No message was sent.",
    );
  }
}

export type GoalMode = "builtin" | "managed";
export const goalTriggers = {
  conflict: "Conflicting edits",
  tool: "Missing tool",
  service: "Service unavailable",
  verification: "Failed verification",
} as const;

export interface GoalRule {
  id: string;
  trigger: keyof typeof goalTriggers;
  enabled: boolean;
  action: "suggest" | "parallel" | "transfer";
  agent: "opencode" | "codex";
  model: string;
  guidance: string;
}
export interface GoalSettings {
  maxFollowUps?: number;
  compactPercent?: number;
  guidance?: string;
  reference?: string;
  rules?: GoalRule[];
}
export interface GoalItem {
  text: string;
  done: boolean;
}
export interface GoalLink {
  id: string;
  rule: GoalRule;
  summary: string;
  sessionId?: string;
  status: "suggested" | "starting" | "linked" | "failed" | "dismissed";
  at: string;
}
export interface SessionGoal {
  parentId?: string;
  checklist?: GoalItem[];
  settings?: GoalSettings;
  links?: GoalLink[];
  mode: GoalMode;
  status: "running" | "paused" | "stalled" | "completed" | "stopped";
  objective: string;
  turns: number;
  updatedAt: string;
  reason?: string;
  history: { at: string; action: string; detail: string }[] | null;
  checks?: { label: string; detail: string; verified: boolean }[];
}
export interface GoalView {
  progress?: string;
  canTrack?: boolean;
  recent?: NonNullable<SessionGoal["history"]>;
  managed: boolean;
  builtin: boolean;
  reason?: string;
  revision: number;
  goal?: SessionGoal;
}
export type GoalCommand =
  | { action: "edit"; objective: string; checklist: GoalItem[] }
  | { action: "configure"; settings: GoalSettings }
  | { action: "branch" | "dismiss"; linkId: string }
  | { action: "start"; mode: GoalMode; objective: string }
  | { action: "pause" | "resume" | "stop" | "complete" | "recover" | "track" }
  | { action: "guide"; message: string };

async function request(id: string, init: RequestInit): Promise<GoalView> {
  const response = await authenticatedRestFetch(
    `/api/v1/sessions/${encodeURIComponent(id)}/goal`,
    init,
  );
  if (response.status === 409 && init.method === "POST") {
    const body = await response
      .clone()
      .json()
      .catch(() => null);
    if (
      typeof body?.displayConfirmation === "string" &&
      body.displayConfirmation
    )
      throw new GoalDisplayConflict(body.displayConfirmation);
  }
  await requireSuccessfulResponse(response, "Goal request failed");
  return (await response.json()) as GoalView;
}

export const getGoal = (id: string, signal: AbortSignal) =>
  request(id, { signal });
export const updateGoal = (
  id: string,
  revision: number,
  command: GoalCommand & { displayConfirmation?: string },
) =>
  request(id, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ revision, ...command }),
  });
