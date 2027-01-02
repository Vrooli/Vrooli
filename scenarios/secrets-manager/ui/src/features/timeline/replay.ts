import type { AuditEvent } from "../../lib/passwordManagerApi";

// "Last night, played" is a story, not a clock: it goes from one thing that
// happened to the next. This turns the audit trail into that story. It is a
// pure function so the rules can be tested without the picture.

// With more than this many events, visits by the same agent to the same place
// are joined into one step.
export const JOIN_THRESHOLD = 20;

export type ReplayStep = {
  id: string;
  actor: string;
  placeId: string;
  place: string;
  verb: string;
  refused: boolean;
  at: string;
  // How many visits were joined into this step (1 unless joining applies).
  joined: number;
  says: string;
};

export type Replay = {
  steps: ReplayStep[];
  visits: number;
  refusals: number;
};

// Actions in the design's plain words. Anything unlisted falls back to the
// action name with its punctuation opened up.
const verbs: Record<string, string> = {
  "item.reveal": "read a value",
  "item.create": "added a login",
  "item.update": "changed a login",
  "item.delete": "put a login away",
  "item.trash": "put a login away",
  "item.sharing": "changed who may use a login",
  "grant.create": "was let in",
  "grant.revoke": "was sent out",
  "access.request": "asked",
  "access.exit_all": "was sent out",
  "credential.use": "signed in",
  "broker.session": "signed in",
};

export function verbForAction(action: string): string {
  return verbs[action] ?? (action || "did something").replace(/[._]/g, " ");
}

// A refusal is a denied or failed outcome: the ship arrives and is turned away.
export function isRefused(event: AuditEvent): boolean {
  const outcome = (event.outcome || "").toLowerCase();
  return outcome === "denied" || outcome === "failure";
}

function placeName(event: AuditEvent, names: Map<string, string>): string {
  if (event.item_id) {
    return names.get(event.item_id) || "a login";
  }
  return event.destination || "somewhere";
}

function placeId(event: AuditEvent): string {
  return event.item_id || event.destination || "";
}

// buildReplay orders the events, turns each into a step, joins visits by the
// same agent to the same place once the night is long, and counts visits and
// refusals for "That was the night".
export function buildReplay(events: AuditEvent[], names: Map<string, string>): Replay {
  const ordered = [...events].sort((left, right) => left.created_at.localeCompare(right.created_at));
  const join = ordered.length > JOIN_THRESHOLD;
  const steps: ReplayStep[] = [];
  for (const event of ordered) {
    const step: ReplayStep = {
      id: event.id,
      actor: event.actor_id || "someone",
      placeId: placeId(event),
      place: placeName(event, names),
      verb: verbForAction(event.action),
      refused: isRefused(event),
      at: event.created_at,
      joined: 1,
      says: event.detail || "",
    };
    const prior =
      join && step.placeId
        ? steps.find((existing) => existing.actor === step.actor && existing.placeId === step.placeId)
        : undefined;
    if (prior) {
      prior.joined += 1;
      if (step.refused) {
        prior.refused = true;
      }
      if (step.says) {
        prior.says = step.says;
      }
      continue;
    }
    steps.push(step);
  }
  const visits = steps.filter((step) => !step.refused).reduce((sum, step) => sum + step.joined, 0);
  const refusals = steps.filter((step) => step.refused).reduce((sum, step) => sum + step.joined, 0);
  return { steps, visits, refusals };
}

// Any line in the Timeline has a play button that shows only that event.
export function buildReplayForEvent(event: AuditEvent, names: Map<string, string>): Replay {
  return buildReplay([event], names);
}

// Local calendar boundaries keep the window correct on daylight saving days.
export function lastNight(events: AuditEvent[], now = new Date()) {
  const start = new Date(now),
    end = new Date(now);
  start.setDate(start.getDate() - 1);
  start.setHours(18, 0, 0, 0);
  end.setHours(8, 0, 0, 0);
  return events.filter((event) => {
    const time = Date.parse(event.created_at);
    return time >= start.getTime() && time < end.getTime() && time <= now.getTime();
  });
}
