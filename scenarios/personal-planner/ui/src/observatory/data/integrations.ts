import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createFixtureConnection, disconnectConnection, fetchConnections, syncConnection, type ProviderConnection } from "../../api/integrations";
import { healthKey } from "./health";
import type { SourceGroup, SourceRow } from "./sources";

/** Connected calendar accounts and the Calendars list's sections (Settings → Calendars, the calendar's panel, About). */

const connectionKeys = { all: ["integrations", "connections"] } as const;

export type SourceSection = { key: string; group: SourceGroup; label: string; connection: Connection | null; rows: SourceRow[] };
export type Connection = { id: string; name: string; status: string; message: string; lastSync: Date | null; raw: ProviderConnection };

const GROUP_ORDER: readonly SourceGroup[] = ["planner", "calendar", "app", "machine"];

function connectionOf(c: ProviderConnection): Connection {
  return { id: c.id, name: c.displayName, status: c.status, message: c.healthMessage, lastSync: c.lastSyncAt ? timestampDate(c.lastSyncAt) : null, raw: c };
}

/** Sections in Settings order: Planner, each connected account, Apps, This machine. */
export function sectionsOf(sources: readonly SourceRow[], connections: readonly Connection[]): SourceSection[] {
  const sections: SourceSection[] = [];
  for (const group of GROUP_ORDER) {
    const rows = sources.filter((s) => s.group === group);
    if (group !== "calendar") {
      if (rows.length) sections.push({ key: group, group, label: "", connection: null, rows });
      continue;
    }
    // One section per connection, even before its calendars are listed.
    const ids = [...new Set([...connections.map((c) => c.id), ...rows.map((r) => r.connectionId)])];
    for (const id of ids) {
      const connection = connections.find((c) => c.id === id) ?? null;
      const own = rows.filter((r) => r.connectionId === id);
      sections.push({ key: `calendar:${id}`, group, label: own[0]?.groupLabel || connection?.name || "", connection, rows: own });
    }
  }
  return sections;
}

export function useConnections() {
  return useQuery({ queryKey: connectionKeys.all, queryFn: async () => (await fetchConnections()).map(connectionOf) });
}

function useConnectionCommand(run: (c: ProviderConnection) => Promise<ProviderConnection>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (c: Connection) => run(c.raw).then(connectionOf),
    // A sync changes imported events, so every calendar-derived figure refreshes.
    onSettled: () => client.invalidateQueries({ predicate: (q) => q.queryKey[0] !== healthKey[0] }),
  });
}

export const useSyncConnection = () => useConnectionCommand(syncConnection);
export const useDisconnectConnection = () => useConnectionCommand(disconnectConnection);

export function useAddSampleCalendar() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => createFixtureConnection().then(connectionOf),
    onSettled: () => client.invalidateQueries({ predicate: (q) => q.queryKey[0] !== healthKey[0] }),
  });
}
