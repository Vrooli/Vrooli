import { describe, expect, it } from "vitest";
import type { TerminalTarget } from "../api/targets";
import { sessionsOnMachine } from "./machineSessions";

const target = (id: string, kind: TerminalTarget["kind"], node_id?: string): TerminalTarget => ({
  id, kind, label: id, available: true, ...(node_id ? { node_id } : {}),
});

describe("sessionsOnMachine", () => {
  const sessions = [
    { id: "local-implicit" },
    { id: "local-explicit", target: target("local", "local") },
    { id: "remote-id", target: target("bridge-node:alpha", "bridge-node", "node-alpha") },
    { id: "remote-alias", target: target("other-alias", "ssh", "node-alpha") },
    { id: "other-machine", target: target("bridge-node:beta", "bridge-node", "node-beta") },
  ];

  it("maps targetless and explicit local sessions to the local machine", () => {
    expect(sessionsOnMachine(sessions, target("local", "local")).map(({ id }) => id)).toEqual([
      "local-implicit", "local-explicit",
    ]);
  });

  it("matches remote sessions by stable target ID or node identity", () => {
    expect(sessionsOnMachine(sessions, target("bridge-node:alpha", "bridge-node", "node-alpha")).map(({ id }) => id)).toEqual([
      "remote-id", "remote-alias",
    ]);
    expect(sessionsOnMachine(sessions, target("bridge-node:alpha", "bridge-node")).map(({ id }) => id)).toEqual([
      "remote-id",
    ]);
  });
});
