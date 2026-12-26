import { createClient } from "@connectrpc/connect";
import { useQuery } from "@tanstack/react-query";
import { ReviewService } from "@vrooli/proto-types/personal-planner/v1/review/review_pb";

import { transport } from "../../api/client";
import type { DueReminder, SeenReminders } from "../model/reminders";

const reviewClient = createClient(ReviewService, transport);

/** How often the open app asks which reminders are due. */
export const DUE_REMINDER_POLL_MS = 60_000;
const SEEN_KEY = "planner.reminders.seen";

async function readDue(): Promise<DueReminder[]> {
  const { reminders } = await reviewClient.listDueReminders({});
  return reminders.flatMap((r) => {
    const expiresAt = Date.parse(r.expiresAt);
    return Number.isNaN(expiresAt) ? [] : [{ id: r.id, category: r.category, title: r.title, body: r.body, openPath: r.openPath, expiresAt }];
  });
}

/** The reminders due now; the server owns which and when. */
export function useDueReminders() {
  return useQuery({ queryKey: ["review", "due-reminders"], queryFn: readDue, refetchInterval: DUE_REMINDER_POLL_MS, refetchIntervalInBackground: false, retry: false });
}

/** Shown ids survive a reload so a reminder appears once per device. */
export const seenStore = {
  read(): SeenReminders {
    try {
      const value: unknown = JSON.parse(window.localStorage.getItem(SEEN_KEY) ?? "{}");
      return value && typeof value === "object" ? Object.fromEntries(Object.entries(value).filter((e): e is [string, number] => typeof e[1] === "number")) : {};
    } catch {
      return {};
    }
  },
  write(seen: SeenReminders) {
    try {
      window.localStorage.setItem(SEEN_KEY, JSON.stringify(seen));
    } catch {
      // Private browsing without storage shows a reminder again after a reload.
    }
  },
};
