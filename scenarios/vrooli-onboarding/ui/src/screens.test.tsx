import { Level } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { cleanup, screen, waitFor, expectNoA11yViolations, renderAt } from "./test-utils";
import { SCREENS } from "./screens";

const EXAMPLES: Record<string, string> = {
  "/needs/:id": "/needs/part%3Arecords",
  "/apps/parts/:part": "/apps/parts/local-ai",
  "/app/:id": "/app/aquila",
  "/app/:id/update": "/app/day-plan/update",
  "/app/:id/job": "/app/aquila/job",
  "/jobs/:id": "/jobs/job-0",
  "/jobs/:id/again": "/jobs/job-0/again",
  "/keys/:logicalId+/:field": "/keys/agent/value",
  "/rules/computer/:id": "/rules/computer/host_hardening",
  "/changes/:id": "/changes/change-1",
  "/computers/bring/:id": "/computers/bring/mini",
  "/computers/join/:id": "/computers/join/ask-1",
  "/computers/knock/:id": "/computers/knock/knock-1",
  "/computers/:id": "/computers/book",
  "/computers/:id/gone": "/computers/mini/gone",
  "/moves/:id": "/moves/move-1",
  "/app/:id/move": "/app/pan/move",
};
const ADDRESSES = [...SCREENS.map(({ path }) => EXAMPLES[path] ?? path), "/app/chimesail", "/app/mushroom-log", "/app/song-room", "/app/key-cabinet", "/keys/voices/value", "/computers/rented", "/?target=mini", "/apps?target=office", "/?target=book", "/nowhere"];
const OTHERS = [
  { id: "mini", name: "Mac mini" }, { id: "office", name: "Office PC", level: Level.LOOK_ONLY, limitedThere: true }, { id: "book", name: "MacBook", asleep: 7 },
  { id: "rented", name: "Rented computer", rental: { costPerHour: "$0.60", costSoFar: "$1.80", stillCostsWhenOff: true } },
];

afterEach(cleanup);

describe.each([0, 6, 100, 500])("every screen with %i apps", (apps) => {
  it.each(ADDRESSES)("%s has one title, whole sentences and no barrier", async (address) => {
    const { container } = renderAt(address, { apps, trouble: true, others: OTHERS, knocks: true, nearby: ["Garage PC"] });
    const title = await screen.findByRole("heading", { level: 1 });
    await waitFor(() => { expect(screen.queryByText("Looking.")).toBeNull(); });
    expect(title.textContent).not.toBe("");
    // A key that was never written, or a value that is not there, must not reach a person.
    expect(container.textContent).not.toMatch(/undefined|null|NaN|\{\{|\b[a-z]+\.[a-z]+[A-Z][A-Za-z]+\b/);
    expect(document.title).not.toBe("");
    await expectNoA11yViolations(container);
  });
});
