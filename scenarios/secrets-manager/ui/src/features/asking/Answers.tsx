import { useEffect, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { namedRequests } from "./namedRequests";
import { type AccessRequest } from "../../lib/passwordManagerApi";
import { TimelineReplay } from "../timeline/TimelineReplay";
import { askPlaces, askTitle } from "./askWords";

const answer: Record<string, string> = {
  authorized: "Authorized once",
  consumed: "Authorization used",
  owner_turn: "Your turn",
  returned: "Given back",
  approved: "You said yes",
  acknowledged: "Reviewed",
  denied: "You said no",
  expired: "Nobody answered",
  superseded: "The job changed",
  revoked: "Sent out",
};

export function Answers({
  requests,
  names,
  onAnswer,
}: {
  requests: AccessRequest[];
  names: Map<string, string>;
  onAnswer?: (id: string) => void;
}) {
  const [watch, setWatch] = useState<AccessRequest>();
  const actor = watch?.displayName || watch?.requested_by || "An agent";
  const place = watch
    ? askPlaces(watch)
        .map((p) => names.get(p.itemId) || "a login")
        .join(", ") ||
      watch.origin ||
      "your help"
    : "";
  return (
    <div className="answers">
      {watch && (
        <TimelineReplay
          unanswered
          reducedMotion
          onClose={() => setWatch(undefined)}
          replay={{
            visits: 0,
            refusals: 0,
            steps: [
              {
                id: watch.id,
                actor,
                place,
                placeId: watch.item_id,
                verb: "Nobody answered",
                refused: false,
                at: watch.created_at,
                joined: 1,
                says: watch.reason || "",
              },
            ],
          }}
        />
      )}
      {requests.map((r) => (
        <article key={r.id} className="request-row">
          <b>
            {r.displayName || r.requested_by} {askTitle(r, names)}
          </b>
          {r.result && <p>{r.result}</p>}
          {r.proposal && (
            <p>
              {r.proposal.amount} {r.proposal.currency} · {r.proposal.counterparty}
            </p>
          )}
          {r.reason && <p>“{r.reason}”</p>}
          {r.status === "expired" && (
            <Button
              onClick={() => setWatch(r)}
              aria-label={"Play ask from " + (r.displayName || r.requested_by)}
            >
              Play this ask
            </Button>
          )}
          <time>{new Date(r.decided_at || r.created_at).toLocaleString()}</time>
          {r.status === "pending" || r.status === "owner_turn" ? (
            <Button className="button-primary" onClick={() => onAnswer?.(r.id)}>
              Answer
            </Button>
          ) : (
            <strong>{answer[r.status] || r.status}</strong>
          )}
        </article>
      ))}
      {!requests.length && <p>Nothing here yet.</p>}
    </div>
  );
}

export function AskHistory({
  names,
  onAnswer,
  tonight,
}: {
  names: Map<string, string>;
  onAnswer: (id: string) => void;
  tonight: boolean;
}) {
  const [requests, setRequests] = useState<AccessRequest[]>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let active = true;
    void namedRequests()
      .then((r) => {
        if (active) setRequests(r.requests || []);
      })
      .catch(() => {
        if (active) setFailed(true);
      });
    return () => {
      active = false;
    };
  }, []);
  if (failed) return <p role="alert">Couldn’t load your answers.</p>;
  if (!requests) return <p>Checking…</p>;
  const shown = tonight ? requests.filter((r) => r.kind === "tonight" && r.status === "pending") : requests;
  return <Answers names={names} requests={shown} onAnswer={onAnswer} />;
}
