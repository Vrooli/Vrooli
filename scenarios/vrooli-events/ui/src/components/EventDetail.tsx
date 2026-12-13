// DOC: docs/internal/EXPERIENCE-AUDIT.md
import { X, ExternalLink } from "lucide-react";
import { useNavigate } from "react-router-dom";
import type { EventEnvelope } from "../lib/api";
import { formatTimestamp, safeStringify } from "../lib/utils";
import { Panel } from "./Panel";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";

interface EventDetailProps {
  event: EventEnvelope;
  onClose: () => void;
}

export function EventDetail({ event, onClose }: EventDetailProps) {
  const navigate = useNavigate();

  return (
    <Panel variant="overlay" className="p-5">
      <div className="mb-4 flex items-center justify-between">
        <h3 className="text-sm font-semibold text-white">Event Detail</h3>
        <RclButton type="submit" onClick={onClose} className="text-[var(--color-muted-foreground)] hover:text-white">
          <X className="h-4 w-4" />
        </RclButton>
      </div>

      <dl className="grid grid-cols-2 gap-x-6 gap-y-3 text-sm">
        <div>
          <dt className="text-xs text-[var(--color-muted-foreground)]">Event ID</dt>
          <dd className="mt-0.5 font-mono text-xs text-[var(--color-muted-foreground)]">{event.eventId}</dd>
        </div>
        <div>
          <dt className="text-xs text-[var(--color-muted-foreground)]">Type</dt>
          <dd className="mt-0.5 font-mono text-xs text-[var(--color-primary-text)]">{event.eventType}</dd>
        </div>
        <div>
          <dt className="text-xs text-[var(--color-muted-foreground)]">Source</dt>
          <dd className="mt-0.5 text-[var(--color-muted-foreground)]">{event.sourceScenario}</dd>
        </div>
        <div>
          <dt className="text-xs text-[var(--color-muted-foreground)]">Target</dt>
          <dd className="mt-0.5 text-[var(--color-muted-foreground)]">{event.targetScenario || "—"}</dd>
        </div>
        <div>
          <dt className="text-xs text-[var(--color-muted-foreground)]">Correlation ID</dt>
          <dd className="mt-0.5 font-mono text-xs text-[var(--color-muted-foreground)]">
            {event.correlationId ? (
              <RclButton type="submit"
                onClick={() => {
                  const correlationId = event.correlationId;
                  if (correlationId) {
                    navigate(`/traces?cid=${encodeURIComponent(correlationId)}`);
                  }
                }}
                className="inline-flex items-center gap-1 text-[var(--color-primary)] hover:underline"
              >
                {event.correlationId}
                <ExternalLink className="h-3 w-3" />
              </RclButton>
            ) : (
              "—"
            )}
          </dd>
        </div>
        <div>
          <dt className="text-xs text-[var(--color-muted-foreground)]">Created</dt>
          <dd className="mt-0.5 text-[var(--color-muted-foreground)]">
            {event.createdAt ? formatTimestamp(event.createdAt) : "—"}
          </dd>
        </div>
      </dl>

      {event.metadata && Object.keys(event.metadata).length > 0 && (
        <div className="mt-4">
          <p className="mb-2 text-xs font-medium text-[var(--color-muted-foreground)]">Metadata</p>
          <pre className="overflow-x-auto rounded-lg bg-[var(--color-surface-muted)] p-3 font-mono text-xs text-[var(--color-muted-foreground)]">
            {safeStringify(event.metadata)}
          </pre>
        </div>
      )}

      {event.payload !== undefined && event.payload !== null && (
        <div className="mt-4">
          <p className="mb-2 text-xs font-medium text-[var(--color-muted-foreground)]">Payload</p>
          <pre className="overflow-x-auto rounded-lg bg-[var(--color-surface-muted)] p-3 font-mono text-xs text-[var(--color-muted-foreground)]">
            {typeof event.payload === "string" ? event.payload : safeStringify(event.payload)}
          </pre>
        </div>
      )}
    </Panel>
  );
}
