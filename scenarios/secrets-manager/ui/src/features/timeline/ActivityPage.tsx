import { AskHistory } from "../asking/Answers";
import { TimelineReplay } from "./TimelineReplay";
import { buildReplay, buildReplayForEvent, lastNight } from "./replay";
import { useState } from "react";
import { SelectControl } from "../../components/ui/select-control";
import { Check, Play, Search, ShieldCheck } from "lucide-react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { type AuditEvent } from "../../lib/passwordManagerApi";

export function ActivityPage({
  onAnswer,
  events,
  itemNames,
  integrity: serverIntegrity,
  onExport,
}: {
  onAnswer: (id: string) => void;
  events: AuditEvent[];
  itemNames: Map<string, string>;
  integrity: "verified" | "unknown" | "tampered";
  onExport: () => void;
}) {
  const [query, setQuery] = useState("");
  const [historyView, setHistoryView] = useState("Before");
  const [outcome, setOutcome] = useState("all");
  const [replay, setReplay] = useState<ReturnType<typeof buildReplay> | null>(null);
  const reducedMotion =
    typeof window !== "undefined" &&
    Boolean(window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches);
  const integrity = events.some((event) => event.integrity_status === "tampered")
    ? "tampered"
    : events.some((event) => event.integrity_status === "unknown")
      ? "unknown"
      : serverIntegrity;
  const visible = events
    .filter((event) => outcome === "all" || event.outcome === outcome)
    .filter((event) => {
      const searchable = [
        event.actor_id,
        itemNames.get(event.item_id || ""),
        event.item_id,
        event.request_id,
        event.correlation_id,
        event.destination,
        event.action,
        event.detail,
      ]
        .filter(Boolean)
        .join(" ")
        .toLowerCase();
      return !query.trim() || searchable.includes(query.trim().toLowerCase());
    });
  const night = lastNight(events);
  const playLastNight = () => setReplay(buildReplay(night, itemNames));
  return (
    <section
      className="single-column"
      data-experience-region="activity-timeline"
      data-experience-surface="activity-timeline"
      data-experience-state="ready"
    >
      <div className="section-intro">
        <div>
          <h2>Timeline</h2>
          <p className="muted">Search by agent, login or destination.</p>
        </div>
        <div className="inline-actions">
          <span
            className={integrity === "verified" ? "status-chip online" : "status-chip"}
            data-testid="activity-integrity"
          >
            Evidence {integrity}
          </span>
          <RclButton
            data-testid="play-last-night"
            className="button button-primary"
            onClick={playLastNight}
            disabled={night.length === 0}
            title="Yesterday at 6 pm until 8 am today"
          >
            Play last night
          </RclButton>
          <RclButton className="button button-quiet" onClick={onExport}>
            Export metadata
          </RclButton>
        </div>
      </div>
      <div className="inline-actions">
        {["Before", "Asks", "Tonight"].map((v) => (
          <RclButton key={v} aria-pressed={historyView === v} onClick={() => setHistoryView(v)}>
            {v}
          </RclButton>
        ))}
      </div>
      {historyView !== "Before" ? (
        <AskHistory names={itemNames} onAnswer={onAnswer} tonight={historyView === "Tonight"} />
      ) : (
        <>
          <div className="toolbar">
            <label className="search-box">
              <Search size={16} />
              <RclInput
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="Filter actor, item, request, task, destination"
                aria-label="Filter activity"
              />
            </label>
            <SelectControl
              value={outcome}
              onChange={(event) => setOutcome(event.target.value)}
              aria-label="Filter activity result"
            >
              <option value="all">All results</option>
              <option value="success">Success</option>
              <option value="unknown">Unknown</option>
              <option value="denied">Denied</option>
              <option value="failure">Failure</option>
            </SelectControl>
          </div>
          {events.length === 0 ? (
            <div className="panel-card empty-state compact">
              <ShieldCheck size={24} />
              <h3>No activity yet</h3>
              <p>Your next visit will appear here.</p>
            </div>
          ) : visible.length === 0 ? (
            <div className="panel-card empty-state compact">
              <Search size={24} />
              <h3>No matching activity</h3>
              <p>Try another name or result.</p>
            </div>
          ) : (
            <div className="panel-card activity-list" data-testid="activity-event-list">
              {visible.map((event) => (
                <div className="activity-row" key={event.id}>
                  <span className={event.outcome === "success" ? "activity-icon" : "activity-icon warning"}>
                    <Check size={14} />
                  </span>
                  <div>
                    <strong>{event.action}</strong>
                    <span>
                      {event.detail || "Metadata-only event"} · {event.outcome}
                      {event.actor_id ? " · actor " + event.actor_id : ""}
                      {event.destination ? " · " + event.destination : ""}
                    </span>
                  </div>
                  <time>{new Date(event.created_at).toLocaleString()}</time>
                  <RclButton
                    className="button button-quiet"
                    aria-label={`Play ${event.action}`}
                    data-testid={`play-event-${event.id}`}
                    onClick={() => setReplay(buildReplayForEvent(event, itemNames))}
                  >
                    <Play size={14} />
                  </RclButton>
                </div>
              ))}
            </div>
          )}
        </>
      )}
      {replay && (
        <TimelineReplay replay={replay} onClose={() => setReplay(null)} reducedMotion={reducedMotion} />
      )}
    </section>
  );
}
