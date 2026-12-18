import { expect, it } from "vitest";

import { editionId, makeFinding } from "../../test-utils/studioFixtures";
import { scorecard } from "./scorecard";

const edition = editionId("a");
const closed = new Set(["fixed"]);
const flagClosed = new Set(["resolved"]);

it("reports the newest rating per aspect and counts a message under every facet it is filed under", () => {
  const older = makeFinding("1".repeat(32), edition, { created_at: "2026-12-01T00:00:00Z", facets: ["illustration"], ratings: { overall: 3, illustration: 2 } });
  const newer = makeFinding("2".repeat(32), edition, { created_at: "2026-12-10T00:00:00Z", facets: ["illustration", "cover"], ratings: { overall: 6 } });
  const settled = makeFinding("3".repeat(32), edition, { created_at: "2026-12-05T00:00:00Z", status: "fixed", facets: ["prose"], ratings: {} });
  expect(scorecard([newer, older, settled], [], closed, flagClosed)).toEqual([
    { id: "overall", rating: 6, assessor: "operator", open: 0, flagged: 0 },
    { id: "illustration", rating: 2, assessor: "operator", open: 2, flagged: 0 },
    { id: "cover", rating: null, assessor: null, open: 1, flagged: 0 },
  ]);
});

it("counts open flags from other books and leaves out aspects with nothing to say", () => {
  const flag = { id: "f".repeat(32), finding_id: "9".repeat(32), finding_facets: ["cover", "prose"], edition_id: edition, status: "open" };
  const done = { ...flag, id: "e".repeat(32), status: "resolved" };
  expect(scorecard([], [flag, done], closed, flagClosed)).toEqual([
    { id: "cover", rating: null, assessor: null, open: 0, flagged: 1 },
    { id: "prose", rating: null, assessor: null, open: 0, flagged: 1 },
  ]);
});

it("does not count a facet as open work when the message itself rated it well", () => {
  const mixed = makeFinding("4".repeat(32), edition, { facets: ["cover", "illustration"], ratings: { cover: 4, illustration: 9 } });
  expect(scorecard([mixed], [], closed, flagClosed, 7)).toEqual([
    { id: "cover", rating: 4, assessor: "operator", open: 1, flagged: 0 },
    { id: "illustration", rating: 9, assessor: "operator", open: 0, flagged: 0 },
  ]);
});

it("keeps the operator's rating over a later AI one, and says when the only rating is an AI's", () => {
  const mine = makeFinding("1".repeat(32), edition, { created_at: "2026-12-01T00:00:00Z", status: "fixed", assessor: "operator", facets: ["cover"], ratings: { overall: 3 } });
  const critic = makeFinding("2".repeat(32), edition, { created_at: "2026-12-10T00:00:00Z", status: "fixed", assessor: "ai", facets: ["cover"], ratings: { overall: 8, cover: 6 } });
  expect(scorecard([critic, mine], [], closed, flagClosed)).toEqual([
    { id: "overall", rating: 3, assessor: "operator", open: 0, flagged: 0 },
    { id: "cover", rating: 6, assessor: "ai", open: 0, flagged: 0 },
  ]);
});
