import { createClient } from "@connectrpc/connect";
import { JobsService, type WeeklyDraftSchedule } from "@vrooli/proto-types/nutrition-planner/v1/jobs/jobs_pb";
import { transport } from "./client";

const jobs = createClient(JobsService, transport);
export const weeklyDraftQueryKey = (workspaceId: string) => ["weekly-draft", workspaceId];
export const getWeeklyDraft = (workspaceId: string) => jobs.getWeeklyDraftStatus({ workspaceId });
export const scheduleWeeklyDraft = (workspaceId: string, schedule: Pick<WeeklyDraftSchedule, "enabled" | "weekday" | "localTime" | "timezone">) => jobs.updateWeeklyDraftSchedule({ workspaceId, schedule });
export const dismissWeeklyDraft = (workspaceId: string, period: string) => jobs.dismissWeeklyDraft({ workspaceId, period });
export type { WeeklyDraftProposal, WeeklyDraftSchedule } from "@vrooli/proto-types/nutrition-planner/v1/jobs/jobs_pb";
