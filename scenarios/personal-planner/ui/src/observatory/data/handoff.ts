import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef } from "react";

import { ApiError } from "../../api/client";
import { getSourceIntents, releaseSourcePlacement, submitSourceIntent, type SourceIntentEntry } from "../../api/sourceIntake";
import type { Delivery, SourceRecord } from "../model/handoff";
import { commandKey } from "./commandKey";
import { refreshPlan } from "./work";

/**
 * Handoffs over the source-intake API: what Planner already holds for an
 * app, delivering the owner-accepted link, and freeing time a withdrawn item
 * still holds. A delivery reuses the app's own key, so a retry or a second
 * visit to the same link changes nothing.
 */

export const handoffKeys = {
  records: (source: string) => ["source-intake", "records", source] as const,
};

export function sourceRecordOf(e: SourceIntentEntry): SourceRecord {
  const s = e.intent.source;
  return {
    id: e.id, state: e.state, sequence: s.sequence, objectType: s.objectType, objectId: s.objectId, occurrenceKey: s.occurrenceKey ?? "",
    title: e.intent.title || undefined, allocationId: e.allocationId, allocationRevision: e.allocationRevision,
    reservation: e.reservation ? { date: e.reservation.localDate, start: e.reservation.startMinutes, minutes: e.reservation.durationMinutes } : undefined,
  };
}

/** What Planner holds from one app. */
export function useSourceRecords(source: string, enabled: boolean) {
  return useQuery({
    queryKey: handoffKeys.records(source),
    queryFn: async ({ signal }) => (await getSourceIntents(source, signal)).map(sourceRecordOf),
    enabled,
  });
}

/** Why a handoff command failed, in the words the card shows. */
export type HandoffFailure = "conflict" | "rejected" | "unknown";
export function failureOf(error: unknown): HandoffFailure {
  if (!(error instanceof ApiError)) return "unknown";
  if (error.status === 409) return "conflict";
  return error.status >= 400 && error.status < 500 ? "rejected" : "unknown";
}

export function useHandoffCommands(source: string) {
  const client = useQueryClient();
  const releaseKey = useRef<string>();
  const settle = async () => {
    await Promise.all([client.invalidateQueries({ queryKey: handoffKeys.records(source) }), refreshPlan(client)]);
  };
  const deliver = useMutation({
    mutationFn: (d: Delivery) => submitSourceIntent(d.intent, d.key),
    onSuccess: settle,
  });
  const release = useMutation({
    mutationFn: ({ id, revision }: { id: string; revision: number }) => {
      releaseKey.current ??= commandKey("handoff-release");
      return releaseSourcePlacement(id, revision, releaseKey.current);
    },
    onSuccess: async () => { releaseKey.current = undefined; await settle(); },
    // A definite refusal ends this attempt; an uncertain one retries with the same key.
    onError: (error) => { if (failureOf(error) !== "unknown") releaseKey.current = undefined; },
  });
  return { deliver, release };
}
