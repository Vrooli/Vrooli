import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import {
  deviceTimezone, getReminderSettings, listPlannerBlocks, syncPlannerBlocks, updateReminderSettings,
  type PlannerBlock, type TimingWindow,
} from "../../api/timing";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate } from "../../i18n/format";

const copy = strings.mealCalendar.planner;

export const plannerBlocksKey = (workspaceId: string, from: string, to: string) => ["planner-blocks", workspaceId, from, to] as const;

/** The prep and cook blocks Nooch asked Personal Planner for, by date and slot. */
export function usePlannerBlocks(workspaceId: string, from: string, to: string, enabled: boolean) {
  const query = useQuery({
    queryKey: plannerBlocksKey(workspaceId, from, to),
    queryFn: () => listPlannerBlocks(workspaceId, from, to),
    enabled: enabled && Boolean(workspaceId),
    staleTime: 30_000,
    refetchInterval: 120_000,
  });
  const blocks = new Map((query.data?.blocks ?? []).map((block) => [plannerBlockKey(block.date, block.slotName), block]));
  return { ...query, blocks, planner: query.data?.planner };
}

export const plannerBlockKey = (date: string, slotName: string) => `${date}|${slotName}`;

/** Asks the server to reconcile with Personal Planner now, then refreshes. */
export function usePlannerSync(workspaceId: string, from: string, to: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => syncPlannerBlocks(workspaceId, from, to),
    onSuccess: (data) => queryClient.setQueryData(plannerBlocksKey(workspaceId, from, to), data),
    onSettled: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: settingsKey(workspaceId) }),
        queryClient.invalidateQueries({ queryKey: ["planner-blocks", workspaceId] }),
      ]);
    },
  });
}

/**
 * Keeps the server's time zone in step with this device so cooking-session
 * clocks and reminder times are read in the person's local time.
 */
export const settingsKey = (workspaceId: string) => ["reminder-settings", workspaceId] as const;

export function useDeviceTimezoneSync(workspaceId: string) {
  return useQuery({
    queryKey: settingsKey(workspaceId),
    enabled: Boolean(workspaceId),
    queryFn: async ({ signal }) => {
      const settings = await getReminderSettings(workspaceId);
      const timezone = deviceTimezone();
      if (signal.aborted || !timezone || settings.timezone === timezone) return settings;
      return updateReminderSettings({ workspaceId, timezone });
    },
    refetchInterval: 120_000,
  });
}

export function clockLabel(date: Date) {
  return formatDate(date, { weekday: "short", hour: "2-digit", minute: "2-digit" });
}

function minuteLabel(minute: number) {
  const value = new Date(2000, 0, 1, Math.floor(minute / 60), minute % 60);
  return formatDate(value, { hour: "2-digit", minute: "2-digit" });
}

export function placedTime(block: PlannerBlock) {
  if (!block.placedDate) return "";
  const [year, month, day] = block.placedDate.split("-").map(Number);
  if (!year || !month || !day) return "";
  return clockLabel(new Date(year, month - 1, day, Math.floor(block.placedStartMinute / 60), block.placedStartMinute % 60));
}

export function reminderTime(block: PlannerBlock) {
  const at = block.reminderAt ? new Date(block.reminderAt) : undefined;
  return at && !Number.isNaN(at.getTime()) ? clockLabel(at) : "";
}

/** A learned window in words, e.g. "Usually 18:10–18:50 on weekdays, from 9 records". */
export function useWindowExplanation() {
  const { t } = useTranslation();
  return (window: TimingWindow | undefined) => {
    if (!window) return "";
    const values = {
      start: minuteLabel(window.startMinute), end: minuteLabel(window.endMinute), count: window.samples,
      group: t(window.dayGroup === "weekend" ? copy.weekends : copy.weekdays),
    };
    if (window.basis === "learned") return t(copy.window.learned, values);
    if (window.basis === "pooled") return t(copy.window.pooled, values);
    if (window.basis === "derived") return t(copy.window.derived, values);
    return t(copy.window.default, values);
  };
}
