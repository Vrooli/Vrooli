import { describe, expect, it } from "vitest";
import { AGENT_SHAPES, CADENCE_MS, FORBIDDEN_COLOURS, PASSERS_BY, mayPass, nextPasserBy } from "./passers";

describe("passers-by", () => {
  // [REQ:SEC-PASSER-001]
  it("are ten, each one plain thing", () => {
    expect(PASSERS_BY).toHaveLength(10);
    expect(new Set(PASSERS_BY.map((passer) => passer.id)).size).toBe(10);
    expect(new Set(PASSERS_BY.map((passer) => passer.shape)).size).toBe(10);
  });

  // [REQ:SEC-PASSER-001]
  it("never look like an agent, a door or a saucer", () => {
    for (const passer of PASSERS_BY) expect(AGENT_SHAPES).not.toContain(passer.shape);
  });

  // [REQ:SEC-PASSER-001]
  it("never wear yellow, orange-red, or the teal of the button that moves things on", () => {
    for (const passer of PASSERS_BY) expect(FORBIDDEN_COLOURS.map((colour) => colour.toLowerCase())).not.toContain(passer.colour.toLowerCase());
  });

  // [REQ:SEC-PASSER-001]
  it("each say plainly what they are, and never mention a secret", () => {
    for (const passer of PASSERS_BY) {
      expect(passer.says.length).toBeGreaterThan(0);
      expect(passer.says.toLowerCase()).not.toContain("secret");
    }
  });

  // [REQ:SEC-PASSER-001]
  it("do not appear with less movement set, or when they are turned off", () => {
    expect(mayPass({ enabled: true, reducedMotion: false })).toBe(true);
    expect(mayPass({ enabled: true, reducedMotion: true })).toBe(false);
    expect(mayPass({ enabled: false, reducedMotion: false })).toBe(false);
  });

  // [REQ:SEC-PASSER-001]
  it("come about once a minute, not sooner", () => {
    expect(nextPasserBy({ since: 0, now: CADENCE_MS - 1, seen: [], turn: 0 }).passer).toBeNull();
    expect(nextPasserBy({ since: 0, now: CADENCE_MS, seen: [], turn: 0 }).passer).not.toBeNull();
    expect(nextPasserBy({ since: 0, now: CADENCE_MS - 1, seen: [], turn: 0 }).dueInMs).toBe(1);
  });

  // [REQ:SEC-PASSER-001]
  it("show the ones you have not met first, then start again", () => {
    const seenNine = PASSERS_BY.slice(0, 9).map((passer) => passer.id);
    expect(nextPasserBy({ since: 0, now: CADENCE_MS, seen: seenNine, turn: 0 }).passer?.id).toBe(PASSERS_BY[9]?.id);
    const allSeen = PASSERS_BY.map((passer) => passer.id);
    expect(nextPasserBy({ since: 0, now: CADENCE_MS, seen: allSeen, turn: 0 }).passer).not.toBeNull();
  });
});
