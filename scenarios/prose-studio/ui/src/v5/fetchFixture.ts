import { vi } from "vitest";

export function requestURL(input: RequestInfo | URL) {
  if (typeof input === "string") return input;
  return input instanceof Request ? input.url : input.href;
}

export function respondToRequests(
  respond: (url: string, init?: RequestInit) => Response,
) {
  return vi
    .spyOn(globalThis, "fetch")
    .mockImplementation((input, init) =>
      Promise.resolve(respond(requestURL(input), init)),
    );
}

export function requestPayload(body: RequestInit["body"]): unknown {
  if (typeof body !== "string") throw new Error("Expected a JSON request body");
  return JSON.parse(body);
}
