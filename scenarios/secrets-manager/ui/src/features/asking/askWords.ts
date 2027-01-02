import type { AccessRequest } from "../../lib/passwordManagerApi";

// The design keeps a short list of words off the screen: vault, secret,
// credential, grant, scope, token, policy. This surface is where a person
// answers, so it says "login", "place", "asking", "let in", "keep out".

export const operationWords: Record<string, string> = {
  use: "signs in",
  rotate_password: "Change password",
  enable_totp: "Turn on two-step sign-in",
  close_account: "Close the account",
  reveal: "reads the value",
  export: "copies it out",
  inject: "fills a page",
  sign: "signs for it",
};

// The places a job named, falling back to the single item/operation pair so an
// older ask still shows one place.
export function askPlaces(request: AccessRequest): { itemId: string; operation: string }[] {
  const places =
    request.places && request.places.length > 0
      ? request.places
      : [{ item_id: request.item_id, operation: request.operation }];
  return places
    .filter((place) => !!place.item_id)
    .map((place) => ({ itemId: place.item_id, operation: place.operation }));
}

// How long this ask has waited, in plain words.
export function describeWait(createdAt: string, now: Date): string {
  const started = new Date(createdAt).getTime();
  if (!Number.isFinite(started)) {
    return "waiting";
  }
  const minutes = Math.max(0, Math.round((now.getTime() - started) / 60000));
  if (minutes < 1) {
    return "just now";
  }
  if (minutes < 60) {
    return `waiting ${minutes}m`;
  }
  const hours = Math.round(minutes / 60);
  if (hours < 24) {
    return `waiting ${hours}h`;
  }
  return `waiting ${Math.round(hours / 24)}d`;
}

// How long a yes would last. "Always" ends after 30 quiet days; everything else
// is bounded to this job.
export function describeHowLong(request: AccessRequest): string {
  return request.rolling ? "Always · ends after 30 quiet days" : "This job · one visit";
}

export function isAcknowledgement(request: AccessRequest) {
  return ["money", "odd", "hands"].includes(request.kind || "");
}

export function askTitle(request: AccessRequest, names: Map<string, string>) {
  switch (request.kind) {
    case "hands":
      return request.status === "owner_turn" ? "is waiting for you to give back control" : "needs your help";
    case "money":
      return "asks you to handle a payment";
    case "odd":
      return "reports a refused visit";
    case "new_account":
      return "wants an account at " + request.origin;
    case "missing_login":
      return "needs a login for " + request.origin;
    case "tonight":
      return "needs a yes for tonight";
    case "scope_change":
      return "needs more than before";
    default:
      return (
        "needs " +
        askPlaces(request)
          .map((place) => names.get(place.itemId) ?? "a login")
          .join(" and ")
      );
  }
}

export function approveWords(request: AccessRequest) {
  if (request.kind === "odd") return "Reviewed";
  if (request.kind === "money") return "Authorize once";
  if (request.kind === "hands") return "Take over";
  if (isAcknowledgement(request)) return "I’ve taken care of it";
  if (request.kind === "new_account" || request.kind === "missing_login") return "Save and let in";
  return "Let in";
}

// Use the same queue for Home and the full list. The API also returns history.
export function waitingByDeadline(requests: AccessRequest[]) {
  return requests
    .filter((r) => r.status === "pending" || r.status === "owner_turn")
    .sort((a, b) => Date.parse(a.expires_at) - Date.parse(b.expires_at));
}

export function invitationDeadline(value: string, now = new Date()) {
  const end = new Date(value);
  return end.toLocaleString(undefined, {
    dateStyle: end.toDateString() === now.toDateString() ? undefined : "short",
    timeStyle: "short",
  });
}
