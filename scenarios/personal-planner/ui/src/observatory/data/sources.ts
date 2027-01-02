import { createClient } from "@connectrpc/connect";
import { useCallback } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CalendarService, CalendarSourceGroup, CalendarSourceKind, type CalendarSource } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";

import { transport } from "../../api/client";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { SourceRef } from "../model/items";
import { isUnimplemented } from "./rpcErrors";

/**
 * Calendar sources: every calendar, app and Planner's own lists, each with a
 * colour and a kind. Settings edits them; Calendar, Inbox and every row's
 * source chip read them through the same query.
 */

export const sourcesKey = ["calendar-sources"] as const;

export type SourceGroup = "planner" | "calendar" | "app" | "machine";
export type SourceKind = "me" | "fyi";
/** One calendar or app. Planner's own sources carry no name on the wire; see OWN_SOURCE_LABELS. */
export type SourceRow = {
  id: string;
  group: SourceGroup;
  /** Connection name for calendars; empty for fixed groups. */
  groupLabel: string;
  name: string;
  kind: SourceKind;
  /** CSS colour value, e.g. `var(--src-work)`. */
  color: string;
  /** The palette token behind `color` ("work"). */
  colorToken: string;
  locked: boolean;
  muted: boolean;
  readOnly: boolean;
  shared: boolean;
  connectionId: string;
  revision: bigint;
};

const copy = strings.observatory.settings.calendars;
type OwnLabel = typeof copy.tasks | typeof copy.tasksHint | typeof copy.routines | typeof copy.routinesHint;
/** Names and hints for Planner's own sources, which the server leaves unnamed. */
export const OWN_SOURCE_LABELS: Readonly<Partial<Record<string, { name: OwnLabel; hint: OwnLabel }>>> = {
  "planner.tasks": { name: copy.tasks, hint: copy.tasksHint },
  "planner.routines": { name: copy.routines, hint: copy.routinesHint },
};

const GROUPS: Partial<Record<CalendarSourceGroup, SourceGroup>> = {
  [CalendarSourceGroup.UNSPECIFIED]: "app",
  [CalendarSourceGroup.PLANNER]: "planner",
  [CalendarSourceGroup.CONNECTED_CALENDAR]: "calendar",
  [CalendarSourceGroup.APP]: "app",
  [CalendarSourceGroup.MACHINE]: "machine",
};

/** An intake app's calendar source id (the server's AppSourceID), for app ids a link carries. */
export const appSourceId = (appId: string) => `app:${appId}`;

/** A palette token name as a CSS colour; unknown tokens fall back to Planner's own. */
export const sourceColor = (token: string) => `var(--src-${token || "tasks"})`;

const calendarClient = createClient(CalendarService, transport);

function sourceOf(s: CalendarSource): SourceRow {
  return {
    id: s.id, group: GROUPS[s.group] ?? "app", groupLabel: s.groupLabel, name: s.name,
    kind: s.kind === CalendarSourceKind.FYI ? "fyi" : "me",
    color: sourceColor(s.colorToken), colorToken: s.colorToken || "tasks",
    locked: s.locked, muted: s.muted, readOnly: s.readOnly, shared: s.shared, connectionId: s.connectionId, revision: s.revision,
  };
}

export function useCalendarSources() {
  return useQuery({
    queryKey: sourcesKey,
    queryFn: async () => (await calendarClient.listCalendarSources({})).sources.map(sourceOf),
    // Before the sources service is deployed, callers show what they can without it.
    retry: (count, error) => !isUnimplemented(error) && count < 2,
    staleTime: 60_000,
  });
}

/** A source as a row's chip. `name` is the display name (Planner's own are labelled by the caller). */
export function sourceRefOf(row: SourceRow, name = row.name): SourceRef {
  return { id: row.id, name, color: row.color, kind: row.kind };
}

/**
 * Resolves a source id to the chip a row shows, with Planner's own sources
 * named in the current language. Unknown ids resolve to undefined.
 */
export function useSourceRefs(): (id: string) => SourceRef | undefined {
  const { t } = useTranslation();
  const { data } = useCalendarSources();
  return useCallback((id: string) => {
    const row = data?.find((r) => r.id === id);
    if (!row) return undefined;
    const own = OWN_SOURCE_LABELS[row.id];
    return sourceRefOf(row, own ? t(own.name) : row.name);
  }, [data, t]);
}

export function useUpdateSource() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ source, kind, muted, colorToken }: { source: SourceRow; kind?: SourceKind; muted?: boolean; colorToken?: string }) => {
      const response = await calendarClient.updateCalendarSource({
        id: source.id, expectedRevision: source.revision,
        kind: kind === undefined ? undefined : kind === "fyi" ? CalendarSourceKind.FYI : CalendarSourceKind.ME,
        muted, colorToken,
      });
      if (!response.source) throw new Error("The server returned no source");
      return sourceOf(response.source);
    },
    onMutate: async ({ source, kind, muted, colorToken }) => {
      await client.cancelQueries({ queryKey: sourcesKey });
      client.setQueryData<SourceRow[]>(sourcesKey, (rows) => rows?.map((r) => (r.id === source.id ? {
        ...r, kind: kind ?? r.kind, muted: muted ?? r.muted,
        ...(colorToken ? { colorToken, color: sourceColor(colorToken) } : {}),
      } : r)));
    },
    onSuccess: (saved) => client.setQueryData<SourceRow[]>(sourcesKey, (rows) => rows?.map((r) => (r.id === saved.id ? saved : r))),
    onError: () => client.invalidateQueries({ queryKey: sourcesKey }),
    // Kinds decide what counts against the day: every capacity figure moves.
    onSettled: () => client.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "health" }),
  });
}

/** Colour tokens a source may use, in palette order (the swatch row). */
export function useSourcePalette(enabled = true) {
  return useQuery({
    queryKey: [...sourcesKey, "palette"],
    enabled,
    queryFn: async () => (await calendarClient.listCalendarSources({})).colorTokens,
    staleTime: Infinity,
  });
}
