import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Route, Routes } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { setLocale } from "../../../i18n";
import { emptyReplies, makeRpc, renderWithShell, tx, type Rpc } from "../../testing/rig";
import { HandoffCard } from "./Handoff";

const rpc: Rpc = vi.hoisted(() => Object.create(null) as Rpc);
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const c = strings.observatory.inbox.handoff;
const APP = "Nooch";
const prep = {
  schemaVersion: 1,
  source: { appId: "nutrition-planner", objectType: "meal_prep", objectId: "meal-7", sourceRevision: "plan-1", sequence: 1 },
  title: "Meal preparation", kind: "human_work", attention: "exclusive",
  effort: { basis: "source", remaining: { centralMinutes: 45 } },
  timing: { preferredLocalDate: "2026-12-20" },
  constraints: { version: "plan-1", validatedAt: "2026-12-18T17:00:00Z", validUntil: "2026-12-21T17:00:00Z", allowedActions: ["reserve_prep"] },
};
const removal = { schemaVersion: 1, source: { ...prep.source, sourceRevision: "plan-2", sequence: 2 }, removed: true };
const entry = (intent: object, over: object = {}) => ({ id: "e1", state: "pending", workItemId: "w1", intent, ...over });
const held = { localDate: "2026-12-20", startMinutes: 600, durationMinutes: 45, sourceRevision: "plan-1", constraintVersion: "plan-1" };

/** The source-intake REST API: a list read, and POSTs recorded by path. */
function sourceIntake(list: () => object[], post: (path: string, body: unknown) => object) {
  const command = vi.fn(post);
  vi.stubGlobal("fetch", vi.fn((input: string, init?: RequestInit) => {
    const path = new URL(input, "http://planner.test").pathname.replace("/api/v1/source-intake", "");
    if (init?.method === "POST" && typeof init.body === "string") return Promise.resolve(Response.json(command(path, JSON.parse(init.body))));
    return Promise.resolve(Response.json(list()));
  }));
  return command;
}

function openLink(envelope: unknown, source = "nutrition-planner") {
  const hash = new URLSearchParams({ "source-intent": typeof envelope === "string" ? envelope : JSON.stringify(envelope) });
  return renderWithShell(<Routes><Route path="/inbox" element={<HandoffCard />} /></Routes>, {}, [`/inbox?source=${source}#${hash}`]);
}

beforeEach(async () => {
  await setLocale("en");
  Object.assign(rpc, makeRpc());
  emptyReplies(rpc);
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe("handoff card", () => {
  it("shows Nooch's prep without writing, then delivers it once with Nooch's own key", async () => {
    let saved: object[] = [];
    const command = sourceIntake(() => saved, () => { saved = [entry(prep)]; return saved[0]!; });
    const envelope = { idempotencyKey: "meal-7:plan-1", intent: prep };
    openLink(envelope);
    expect(await screen.findByText(tx(c.wantsToAdd, { app: APP }))).toBeTruthy();
    expect(screen.getByText(prep.title)).toBeTruthy();
    expect(screen.getByText(tx(c.about, { d: "45 min" }))).toBeTruthy();
    expect(command).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole("button", { name: tx(c.accept) }));
    expect(await screen.findByText(tx(c.outcome.waiting, { app: APP }))).toBeTruthy();
    expect(command).toHaveBeenCalledExactlyOnceWith("/intents", envelope);
  });

  it("knows a link it already has and offers nothing to accept", async () => {
    const command = sourceIntake(() => [entry(prep)], () => ({}));
    openLink({ idempotencyKey: "meal-7:plan-1", intent: prep });
    expect(await screen.findByText(tx(c.outcome.waiting, { app: APP }))).toBeTruthy();
    expect(screen.queryByRole("button", { name: tx(c.accept) })).toBeNull();
    expect(command).not.toHaveBeenCalled();
  });

  it("delivers a withdrawal and frees the time it still holds only when asked", async () => {
    let current: object = entry(prep, { state: "scheduled", allocationId: "a1", allocationRevision: 3, appliedSequence: 1, reservation: held });
    const command = sourceIntake(() => [current], (path) => {
      current = path.endsWith("/release")
        ? entry(removal, { state: "withdrawn" })
        : entry(removal, { state: "needs_review", allocationId: "a1", allocationRevision: 3, appliedSequence: 1, reservation: held });
      return current;
    });
    openLink({ idempotencyKey: "meal-7:plan-2", intent: removal });
    expect(await screen.findByText(tx(c.removedBy, { app: APP }))).toBeTruthy();
    expect(await screen.findByText(prep.title)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: tx(c.acceptRemoval) }));
    fireEvent.click(await screen.findByRole("button", { name: tx(c.freeTime) }));
    expect(await screen.findByText(tx(c.outcome.removed, { app: APP }))).toBeTruthy();
    expect(screen.getByText(prep.title)).toBeTruthy();
    await waitFor(() => expect(command).toHaveBeenLastCalledWith("/intents/e1/release", { allocationRevision: 3, idempotencyKey: expect.any(String) }));
  });

  it("explains a damaged link in plain words and writes nothing", async () => {
    const command = sourceIntake(() => [], () => ({}));
    openLink("{");
    expect(await screen.findByRole("alert")).toHaveProperty("textContent", tx(c.problem.unreadable, { app: APP }));
    expect(command).not.toHaveBeenCalled();
  });
});
