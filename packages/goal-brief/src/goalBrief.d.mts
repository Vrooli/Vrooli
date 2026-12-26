export const GOAL_KERNEL_LIMIT: 600;
export const STANCE_MESSAGE_LIMIT: 3500;

export interface GoalBriefInput {
  destination: string;
  stance: string;
  charterPath: string;
}

export interface GoalBriefDraft extends GoalBriefInput {
  stanceMessage: string;
  kernel: string;
  message: string;
}

export function buildGoalBrief(input: GoalBriefInput): GoalBriefDraft;
export function validateGoalBrief(draft: GoalBriefDraft): string[];
export function pinnedStanceError(stance: string, maxBytes: number): string | null;
