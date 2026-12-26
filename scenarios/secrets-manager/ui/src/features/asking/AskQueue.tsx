import { Input } from "@vrooli/react-component-library/Input/1";
import { useState, useId, useEffect, useRef } from "react";
type Narrow = (request: AccessRequest, positions: number[]) => Promise<void>;
export type Duration = "once" | "job" | "always";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Clock, KeyRound, UserRound } from "lucide-react";
import type { AccessRequest } from "../../lib/passwordManagerApi";
import {
  isAcknowledgement,
  approveWords,
  askTitle,
  askPlaces,
  describeWait,
  operationWords,
  waitingByDeadline,
} from "./askWords";

export function AskCard({
  first,
  previous,
  request,
  names,
  now,
  pending,
  onNarrow,
  onDecide,
}: {
  first?: boolean;
  previous?: AccessRequest;
  request: AccessRequest;
  names: Map<string, string>;
  now: Date;
  pending: boolean;
  onNarrow?: Narrow;
  onDecide: (
    request: AccessRequest,
    decision: "approve" | "deny" | "give-back",
    duration?: Duration,
    password?: string,
    createAccount?: boolean,
  ) => void;
}) {
  const description = useId();
  const card = useRef<HTMLElement>(null);
  useEffect(() => {
    // After navigation, read the selected request before its action buttons.
    // Incoming jobs must never steal focus from a form or another card.
    if (first && document.activeElement === document.body) card.current?.focus();
  }, [first]);
  const [duration, setDuration] = useState<Duration>("job");
  const [password, setPassword] = useState("");
  const acknowledgement = isAcknowledgement(request);
  const [signUp, setSignUp] = useState(false);
  const login = request.kind === "missing_login" && !signUp;
  const money = request.proposal;
  const creating = request.kind === "new_account" || signUp;
  const agent = request.displayName || request.requested_by || "an agent";
  const places = askPlaces(request);
  const [omitted, setOmitted] = useState<number[]>([]);
  const canNarrow =
    !!onNarrow && !request.grant_id && places.length > 1 && places.length === request.places?.length;
  const remaining = places.map((_, i) => i).filter((i) => !omitted.includes(i));
  const summary = [
    agent + " " + askTitle(request, names),
    request.reason,
    request.origin,
    request.username,
    request.sensitive_action,
    money &&
      [money.amount, money.currency, "to", money.counterparty, money.purpose, money.reference].join(" "),
    ...places.map(({ itemId, operation }, position) => {
      const verb = operationWords[operation] || operation;
      if (places.length === 1 && !omitted.length) return agent + " " + verb;
      return (names.get(itemId) ?? "a login") + ", " + (omitted.includes(position) ? "left out" : verb);
    }),
    !acknowledgement &&
      "Selected duration, " +
        (duration === "once" ? "One visit" : duration === "always" ? "Always" : "This job"),
  ]
    .filter(Boolean)
    .join(". ");
  return (
    <article
      ref={card}
      tabIndex={-1}
      className="ask-card"
      data-testid={`ask-${request.id}`}
      aria-label={`${agent} is asking`}
      aria-describedby={description}
    >
      <span hidden id={description}>
        {summary}
      </span>
      <header className="ask-head">
        <UserRound size={16} />
        <strong>{agent} is asking</strong>
        <span className="ask-wait" data-testid={`ask-wait-${request.id}`}>
          <Clock size={14} />
          {describeWait(request.created_at, now)}
        </span>
      </header>
      {request.kind && request.kind !== "job" && (
        <p>
          <strong>
            {agent} {askTitle(request, names)}
          </strong>
        </p>
      )}
      {request.origin && (
        <div>
          <bdi>{request.origin}</bdi> {request.username && <bdi>{request.username}</bdi>}
        </div>
      )}
      {request.sensitive_action && (
        <p className="inline-warning">Requested action · {request.sensitive_action.replace(/_/g, " ")}</p>
      )}
      {request.refused_id && <p>Refused visit · {request.refused_id}</p>}
      {request.kind === "money" && money && (
        <section className="panel-card">
          <h3>
            <bdi>
              {money.amount} {money.currency}
            </bdi>{" "}
            to <bdi>{money.counterparty}</bdi>
          </h3>
          <p>{money.purpose}</p>
          <p>
            Reference · <bdi>{money.reference}</bdi>
          </p>
          <p>
            One authorization until {new Date(request.expires_at).toLocaleString()}. Payment happens outside
            this app.
          </p>
        </section>
      )}
      {request.kind === "hands" && (
        <p>
          {request.session_id ? "Session · " + request.session_id : "Manual handoff"}. Continue in your
          browser. Give control back when you finish.
        </p>
      )}
      {request.kind === "missing_login" && (
        <RclButton
          aria-pressed={signUp}
          onClick={() => {
            setPassword("");
            setSignUp(!signUp);
          }}
        >
          {signUp ? "Use existing login" : "Open a new account"}
        </RclButton>
      )}
      {creating && <p>A new password will be saved before {agent} tries to open the account.</p>}
      {login && (
        <label>
          Existing password
          <Input
            type="password"
            required
            value={password}
            autoComplete="off"
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>
      )}
      {request.replaces_id && (
        <p className="inline-warning">
          The old yes no longer counts.{" "}
          {previous && (
            <s>
              {askPlaces(previous)
                .map(
                  (p) =>
                    (names.get(p.itemId) || "a login") + " · " + (operationWords[p.operation] || p.operation),
                )
                .join(", ")}
            </s>
          )}
        </p>
      )}
      {places.length > 0 && (
        <>
          <p className="ask-job">{places.length === 1 ? "One place" : `${places.length} places`}</p>
          <ul className="ask-places">
            {places.map((place, index) => (
              <li key={place.itemId + ":" + place.operation}>
                <KeyRound size={14} />
                <span>{names.get(place.itemId) ?? "a login"}</span>
                {canNarrow && (
                  <RclButton
                    disabled={pending}
                    aria-pressed={omitted.includes(index)}
                    onClick={() =>
                      setOmitted((current) =>
                        current.includes(index) ? current.filter((i) => i !== index) : [...current, index],
                      )
                    }
                  >
                    {omitted.includes(index) ? "Left out · Undo" : "Leave out"}
                  </RclButton>
                )}
                <em>{operationWords[place.operation] ?? place.operation}</em>
              </li>
            ))}
          </ul>
        </>
      )}
      {request.reason && (
        <blockquote className="ask-words">
          {request.reason}
          <footer>In its words</footer>
        </blockquote>
      )}
      {acknowledgement ? (
        <p>No access or money changes hands here.</p>
      ) : (
        <dl className="ask-facts">
          <div>
            <dt>How long</dt>
            <dd className="inline-actions">
              {(["once", "job", "always"] as const)
                .filter(
                  (value) =>
                    (value !== "always" ||
                      (request.always_allowed && !request.sensitive_action && !login && !creating)) &&
                    (value !== "once" || !request.grant_id),
                )
                .map((value, index) => (
                  <RclButton
                    key={value}
                    aria-describedby={index === 0 ? description : undefined}
                    aria-pressed={duration === value}
                    onClick={() => setDuration(value)}
                  >
                    {value === "job" ? "This job" : value === "once" ? "One visit" : "Always"}
                  </RclButton>
                ))}
            </dd>
          </div>
          <div>
            <dt className="sr-only">Ends</dt>
            <dd>
              {duration === "always"
                ? "Walks in without asking. Ends after 30 quiet days."
                : duration === "once"
                  ? "One use per place."
                  : "Until " + new Date(request.expires_at).toLocaleString()}
            </dd>
          </div>
          <div>
            <dt className="sr-only">What we hold it to</dt>
            <dd>Once signed in, {agent} may be able to do anything you can there.</dd>
          </div>
        </dl>
      )}
      {request.status === "owner_turn" ? (
        <RclButton
          aria-describedby={description}
          disabled={pending}
          onClick={() => onDecide(request, "give-back")}
        >
          Give back
        </RclButton>
      ) : (
        <div className="inline-actions">
          {canNarrow && omitted.length > 0 ? (
            <RclButton
              className="button-primary"
              disabled={pending || !remaining.length}
              onClick={() => void onNarrow(request, remaining)}
            >
              Review smaller job
            </RclButton>
          ) : (
            <RclButton
              className="button button-primary"
              aria-describedby={description}
              disabled={pending || (login && !password) || (request.kind === "money" && !money)}
              onClick={() => {
                if (login) {
                  onDecide(request, "approve", duration, password);
                  setPassword("");
                } else if (signUp) onDecide(request, "approve", duration, undefined, true);
                else onDecide(request, "approve", duration);
              }}
            >
              {approveWords(request)}
            </RclButton>
          )}
          <RclButton
            className="button button-danger"
            aria-describedby={description}
            disabled={pending}
            onClick={() => onDecide(request, "deny")}
          >
            {acknowledgement ? "Decline" : "Keep out"}
          </RclButton>
        </div>
      )}
    </article>
  );
}

// AskQueue is the design's plain picture of "at your door": one card for each
// agent waiting, in the order who, what for, which places, what it says, how
// long, what we hold it to, yes and no.
export function AskQueue({
  requests,
  selectedId,
  names,
  now,
  pendingId,
  onNarrow,
  onDecide,
}: {
  requests: AccessRequest[];
  selectedId?: string;
  names: Map<string, string>;
  now: Date;
  pendingId: string | null;
  onNarrow?: Narrow;
  onDecide: (
    request: AccessRequest,
    decision: "approve" | "deny" | "give-back",
    duration?: Duration,
    password?: string,
    createAccount?: boolean,
  ) => void;
}) {
  const waiting = waitingByDeadline(requests);
  const selected = waiting.findIndex((r) => r.id === selectedId);
  if (selected > 0) waiting.unshift(...waiting.splice(selected, 1));
  if (waiting.length === 0) {
    return (
      <div className="panel-card muted-card" data-testid="ask-queue-empty">
        <div className="panel-heading">
          <UserRound size={18} />
          <div>
            <h3>At your door</h3>
            <p>Nobody is waiting. An agent that needs a login will appear here.</p>
          </div>
        </div>
      </div>
    );
  }
  return (
    <div className="panel-card" data-testid="ask-queue">
      <div className="panel-heading">
        <UserRound size={18} />
        <div>
          <h3>At your door</h3>
          <p>{waiting.length === 1 ? "One agent is waiting." : `${waiting.length} agents are waiting.`}</p>
        </div>
      </div>
      {selectedId && selected < 0 && (
        <p role="status">That request is no longer waiting. These are other requests.</p>
      )}
      <div className="ask-queue-list">
        {waiting.map((request, index) => (
          <AskCard
            first={index === 0 && (!selectedId || selected >= 0)}
            onNarrow={onNarrow}
            previous={requests.find((prior) => prior.id === request.replaces_id)}
            key={request.request_digest || request.id}
            request={request}
            names={names}
            now={now}
            pending={pendingId !== null}
            onDecide={onDecide}
          />
        ))}
      </div>
    </div>
  );
}
