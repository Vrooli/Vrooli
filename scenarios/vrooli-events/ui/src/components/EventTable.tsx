// DOC: docs/internal/COHERENCE-NOTES.md
import type { EventEnvelope } from "../lib/api";
import { truncate } from "../lib/utils";
import { Table } from "@vrooli/react-component-library/Table/1";

interface EventTableProps {
  events: EventEnvelope[];
  onSelect?: (event: EventEnvelope) => void;
}

export function EventTable({ events, onSelect }: EventTableProps) {
  if (events.length === 0) {
    return (
      <div className="rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-raised)] p-8 text-center text-sm text-[var(--color-muted-foreground)]">
        No events found. Events will appear here as they are ingested.
      </div>
    );
  }

  return (
    <div className="overflow-hidden rounded-xl border border-[var(--color-border)]">
      <Table mode="semantic" className="w-full text-left text-sm">
        <thead>
          <tr className="border-b border-[var(--color-border)] bg-[var(--color-surface-raised)]">
            <th className="px-4 py-3 font-medium text-[var(--color-muted-foreground)]">Event Type</th>
            <th className="px-4 py-3 font-medium text-[var(--color-muted-foreground)]">Source</th>
            <th className="px-4 py-3 font-medium text-[var(--color-muted-foreground)]">Target</th>
            <th className="px-4 py-3 font-medium text-[var(--color-muted-foreground)]">Correlation</th>
            <th className="px-4 py-3 font-medium text-[var(--color-muted-foreground)]">Event ID</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-[var(--color-border)]">
          {events.map((evt) => (
            <tr
              key={evt.eventId}
              onClick={() => onSelect?.(evt)}
              className="cursor-pointer transition-colors hover:bg-[var(--color-surface-raised)]"
            >
              <td className="px-4 py-2.5 font-mono text-xs text-[var(--color-primary-text)]">
                {truncate(evt.eventType, 40)}
              </td>
              <td className="px-4 py-2.5 text-[var(--color-muted-foreground)]">{evt.sourceScenario}</td>
              <td className="px-4 py-2.5 text-[var(--color-muted-foreground)]">{evt.targetScenario || "—"}</td>
              <td className="px-4 py-2.5 font-mono text-xs text-[var(--color-muted-foreground)]">
                {evt.correlationId ? truncate(evt.correlationId, 16) : "—"}
              </td>
              <td className="px-4 py-2.5 font-mono text-xs text-[var(--color-muted-foreground)]">
                {truncate(evt.eventId, 16)}
              </td>
            </tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
}
