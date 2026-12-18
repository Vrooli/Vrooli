import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { SourceCapability, SourceIntentEntry } from "../api/sourceIntake";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { SourceIntentsPage } from "./SourceIntentsPage";

const copy = strings.sourceIntake;
const capability: SourceCapability = {
  id: "agent-work", displayName: "Agent work (fixture)", supportedKinds: ["human_work", "marker"],
  version: 1, validation: "owner-presented observed revision", live: false, allowedActions: ["preview", "accept", "release"],
};
const review: SourceIntentEntry = {
  id: "review-1", state: "pending", workItemId: "work-1", intent: {
    schemaVersion: 1,
    source: { appId: "agent-work", objectType: "run_review", objectId: "run-1", sourceRevision: "original-run-revision", sequence: 1 },
    title: "Review the run", kind: "human_work", attention: "exclusive", effort: { basis: "source", remaining: { centralMinutes: 30 } },
    timing: { zone: "America/New_York", preferredLocalDate: "2026-12-11" },
    constraints: { version: "original-constraints", validatedAt: "2026-12-02T17:00:00Z", validUntil: "2026-12-12T17:00:00Z", allowedActions: ["reserve_review"] },
  },
};
const slot = { localDate: "2026-12-11", startMinutes: 645, durationMinutes: 30, digest: "d".repeat(64) };
const reserved: SourceIntentEntry = {
  ...review, state: "scheduled", allocationId: "allocation-1", allocationRevision: 3, appliedSequence: 1,
  reservation: { ...slot, sourceRevision: "original-run-revision", constraintVersion: "original-constraints", timezone: "America/New_York" },
};

function showPage(id = review.id, source = capability.id, fragment = "") {
  return renderWithProviders(<SourceIntentsPage />, { routerEntries: [`/plan/source-intents?source=${source}&intent=${id}${fragment}`] });
}

function mockSource(getEntries: (source: string | null) => SourceIntentEntry[], post: (path: string, body: unknown) => Response = () => Response.json({}, { status: 404 }), getEntry?: (id: string) => SourceIntentEntry | undefined, sourceCapability = capability) {
  const command = vi.fn(post);
  const list = vi.fn(getEntries);
  vi.stubGlobal("fetch", vi.fn((input: string, init?: RequestInit) => {
    const url = new URL(input, "http://planner.test");
    const path = url.pathname.replace("/api/v1/source-intake", "");
    if (path === "/capabilities") return Promise.resolve(Response.json([sourceCapability]));
    if (init?.method === "POST" && typeof init.body === "string") return Promise.resolve(command(path, JSON.parse(init.body)));
    if (path.startsWith("/intents/")) {
      const entry = getEntry?.(path.slice("/intents/".length));
      return Promise.resolve(entry ? Response.json(entry) : Response.json({ code: "not_found", message: "Unavailable" }, { status: 404 }));
    }
    return Promise.resolve(Response.json(list(url.searchParams.get("source"))));
  }));
  return { command, list };
}

describe("filtered source scheduling", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("requires a current exact preview and retries an uncertain explicit accept with the same command key", async () => {
    let entry = review;
    let attempts = 0;
    const { command, list } = mockSource(() => [entry], (path) => {
      if (path.endsWith("/preview")) return Response.json(slot);
      if (path.endsWith("/apply") && attempts++ === 0) return Response.json({}, { status: 503 });
      entry = reserved;
      return Response.json(entry);
    });
    const user = userEvent.setup();
    showPage();
    expect(await screen.findByRole("link", { name: review.intent.title })).toHaveAttribute("aria-current", "location");
    expect(screen.getByRole("link", { name: copy.back })).toHaveAttribute("href", "/plan");
    expect(list).toHaveBeenCalledWith("agent-work");
    expect(screen.queryByRole("button", { name: copy.accept })).toBeNull();
    fireEvent.change(screen.getByLabelText(copy.time), { target: { value: "10:45" } });
    await user.click(screen.getByRole("button", { name: copy.preview }));
    await screen.findByRole("button", { name: copy.accept });
    expect(command).toHaveBeenCalledExactlyOnceWith("/intents/review-1/preview", { localDate: "2026-12-11", startMinutes: 645 });
    fireEvent.change(screen.getByLabelText(copy.time), { target: { value: "11:00" } });
    expect(screen.queryByRole("button", { name: copy.accept })).toBeNull();
    fireEvent.change(screen.getByLabelText(copy.time), { target: { value: "10:45" } });
    await user.click(screen.getByRole("button", { name: copy.preview }));
    await user.click(await screen.findByRole("button", { name: copy.accept }));
    expect(await screen.findByRole("alert")).toHaveTextContent(copy.uncertain);
    expect(screen.getByLabelText(copy.time)).toBeDisabled();
    const request = command.mock.calls.at(-1);
    expect(request).toEqual(["/intents/review-1/apply", { digest: slot.digest, idempotencyKey: expect.any(String), localDate: slot.localDate, startMinutes: slot.startMinutes }]);
    await user.click(screen.getByRole("button", { name: copy.accept }));
    expect(await screen.findByRole("button", { name: copy.release })).toBeEnabled();
    expect(command.mock.calls.at(-1)).toEqual(request);
    expect(screen.getByText(copy.state.scheduled)).toBeInTheDocument();
  });

  it("keeps Content Desk effort unknown until the owner records a Planner estimate and labels wanted-by separately", async () => {
    const contentCapability: SourceCapability = {
      id: "content-desk", displayName: "Content Desk work intent", supportedKinds: ["human_work"], version: 1,
      validation: "approved owner metadata", live: false, allowedActions: ["preview", "accept", "release"],
    };
    let entry: SourceIntentEntry = {
      id: "content-entry", state: "pending", workItemId: "planner-work-7", intent: {
        schemaVersion: 1,
        source: { appId: "content-desk", objectType: "marketing.work-intent", objectId: "marketing-work-7", sourceRevision: "draft-rev-7", sequence: 2, sourceItemRevision: 2 },
        title: "Review Content Desk work", kind: "human_work", attention: "exclusive",
        effort: { basis: "source", remaining: { centralMinutes: null } },
        timing: { zone: "America/New_York", wantedByDate: "2026-12-12" },
        ownerRoute: "/content?workIntentId=marketing-work-7", observedAt: "2026-12-10T12:00:00Z",
        completionMeaning: "reviewed", ownerStatus: "open",
        constraints: { version: "planner-content-desk-v1", validatedAt: "2026-12-10T12:00:00Z", validUntil: "2027-01-09T12:00:00Z", allowedActions: ["reserve_work"] },
      },
    };
    const { command } = mockSource(() => [entry], (path, body) => {
      if (path === `/intents/${entry.id}/planner-estimate`) {
        entry = { ...entry, state: "ready", intent: { ...entry.intent, plannerEstimateMinutes: (body as { minutes: number }).minutes } };
        return Response.json(entry);
      }
      if (path.endsWith("/preview")) return Response.json({ ...slot, durationMinutes: 45 });
      if (path.endsWith("/apply")) return Response.json({ ...entry, state: "scheduled", allocationId: "planner-allocation-7", allocationRevision: 1 });
      return Response.json({}, { status: 404 });
    }, () => entry, contentCapability);

    showPage(entry.id, "content-desk");
    await screen.findByText("Review Content Desk work");
    expect(await screen.findByText(copy.unknownEffort)).toBeInTheDocument();
    expect(screen.getByText(copy.wantedBy)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.preview })).toBeNull();
    const estimate = screen.getByLabelText(copy.plannerEstimate);
    await userEvent.type(estimate, "45");
    await userEvent.click(screen.getByRole("button", { name: copy.recordPlannerEstimate }));
    await waitFor(() => expect(command).toHaveBeenCalledWith(`/intents/${entry.id}/planner-estimate`, expect.objectContaining({ minutes: 45 })));
    await waitFor(() => expect(screen.getByText(copy.plannerMinutes, { exact: false })).toBeInTheDocument());
    expect(screen.getByLabelText(copy.date)).toHaveValue("");
    expect(screen.getByText("draft-rev-7")).toBeInTheDocument();
    expect(screen.getByText("planner-work-7")).toBeInTheDocument();
  });

  it("shows a cancellation with the existing accepted reservation until its revision is released", async () => {
    const tombstone = { schemaVersion: 1, removed: true, source: { ...review.intent.source, sequence: 2, sourceRevision: "canceled-run-revision" } };
    let entry: SourceIntentEntry = { ...reserved, state: "needs_review", intent: tombstone };
    const { command } = mockSource(() => [entry], () => {
      entry = { id: review.id, state: "withdrawn", workItemId: reserved.workItemId, intent: tombstone };
      return Response.json(entry);
    });
    showPage();
    expect(await screen.findByText(copy.canceledReservation)).toBeInTheDocument();
    expect(screen.getByText(copy.state.needs_review)).toBeInTheDocument();
    expect(screen.getByText(copy.reservedPins)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.preview })).toBeNull();
    await userEvent.setup().click(screen.getByRole("button", { name: copy.release }));
    expect(await screen.findByText(copy.state.withdrawn)).toBeInTheDocument();
    expect(command).toHaveBeenCalledExactlyOnceWith("/intents/review-1/release", { allocationRevision: 3, idempotencyKey: expect.any(String) });
    expect(screen.queryByRole("button", { name: copy.release })).toBeNull();
  });

  it("shows source completion only after an observed terminal revision and keeps the reservation until release", async () => {
    const appId = "agent-manager";
    const pending = { ...review.intent, source: { ...review.intent.source, appId } };
    const completed: SourceIntentEntry["intent"] = {
      schemaVersion: 1, removed: true, outcome: "completed",
      source: { ...pending.source, sequence: 2, sourceRevision: "completed-task-revision" },
    };
    let entry: SourceIntentEntry = { ...reserved, intent: pending };
    const { command } = mockSource(() => [entry], () => {
      entry = { id: review.id, state: "withdrawn", workItemId: reserved.workItemId, intent: completed };
      return Response.json(entry);
    }, undefined, { ...capability, id: appId, supportedKinds: ["human_work"] });
    const user = userEvent.setup();
    showPage(review.id, appId);
    expect(await screen.findByText(copy.state.scheduled)).toBeInTheDocument();
    expect(screen.queryByText(copy.completedDetail)).toBeNull();
    expect(screen.queryByText(copy.completedReservation)).toBeNull();

    entry = { ...reserved, intent: completed, state: "needs_review" };
    await user.click(screen.getByRole("button", { name: copy.refresh }));
    expect(await screen.findByText(copy.completedReservation)).toBeInTheDocument();
    expect(screen.getByText(copy.state.needs_review)).toBeInTheDocument();
    expect(screen.queryByText(copy.canceledReservation)).toBeNull();
    expect(screen.queryByRole("button", { name: copy.preview })).toBeNull();

    await user.click(screen.getByRole("button", { name: copy.release }));
    expect(await screen.findByText(copy.completedState)).toBeInTheDocument();
    expect(screen.getByText(copy.completedDetail)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.release })).toBeNull();
    expect(command).toHaveBeenCalledTimes(1);
  });

  it("prefills Nooch active prep without a write and opens the exact item after explicit import", async () => {
    const appId = "nutrition-planner";
    const intent: SourceIntentEntry["intent"] = {
      ...review.intent, title: "Meal preparation",
      source: { ...review.intent.source, appId, objectType: "meal_prep" },
      effort: { basis: "source", remaining: { centralMinutes: 10 } },
      constraints: {
        version: "plan-1", validatedAt: "2026-12-02T17:00:00Z", validUntil: "2026-12-12T17:00:00Z",
        allowedActions: ["reserve_prep"],
      },
    };
    const envelope = { idempotencyKey: "stable-nooch-delivery", intent };
    let entries: SourceIntentEntry[] = [];
    const { command } = mockSource(() => entries, () => {
      const saved = { ...review, intent };
      entries = [saved];
      return Response.json(saved);
    }, undefined, { ...capability, id: appId, supportedKinds: ["human_work"] });
    const fragment = "#" + new URLSearchParams({ "source-intent": JSON.stringify(envelope) }).toString();
    showPage("", appId, fragment);
    expect(await screen.findByRole("heading", { name: copy.nooch })).toBeVisible();
    expect(await screen.findByLabelText(copy.jsonLabel)).toHaveValue(JSON.stringify(envelope));
    expect(command).not.toHaveBeenCalled();
    await userEvent.setup().click(screen.getByRole("button", { name: copy.importAction }));
    await waitFor(() => expect(screen.getByRole("link", { name: intent.title })).toHaveAttribute("aria-current", "location"));
    expect(screen.getByLabelText(copy.noochDate)).toHaveAttribute("max", intent.timing?.preferredLocalDate);
    expect(screen.getByText(copy.noochMinutes)).toBeInTheDocument();
    expect(command).toHaveBeenCalledExactlyOnceWith("/intents", envelope);
  });

  it("keeps removed Nooch prep in review until the owner explicitly releases its hold", async () => {
    const appId = "nutrition-planner";
    const source = { ...review.intent.source, appId, objectType: "meal_prep", sequence: 2, sourceRevision: "removed-r2" };
    const intent = { schemaVersion: 1, removed: true, source };
    const envelope = { idempotencyKey: "nooch-removed-slot", intent };
    let entry: SourceIntentEntry = { ...reserved, intent: { ...review.intent, source: { ...source, sequence: 1 } } };
    const { command } = mockSource(() => [entry], (path) => {
      entry = path.endsWith("/release") ? { id: review.id, intent, state: "withdrawn", workItemId: reserved.workItemId } : { ...reserved, intent, state: "needs_review" };
      return Response.json(entry);
    }, undefined, { ...capability, id: appId, supportedKinds: ["human_work"] });
    const fragment = "#" + new URLSearchParams({ "source-intent": JSON.stringify(envelope) }).toString();
    showPage("", appId, fragment);
    const user = userEvent.setup();
    expect(await screen.findByLabelText(copy.jsonLabel)).toHaveValue(JSON.stringify(envelope));
    expect(command).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: copy.importAction }));
    expect(await screen.findByText(copy.noochRemovedReservation)).toBeInTheDocument();
    expect(screen.getByText(copy.state.needs_review)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.preview })).toBeNull();
    expect(command).toHaveBeenCalledExactlyOnceWith("/intents", envelope);
    await user.click(screen.getByRole("button", { name: copy.release }));
    expect(await screen.findByText(copy.noochRemovedDetail)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.release })).toBeNull();
  });

  it("records an edited observation from JSON and exposes no slot action for a milestone", async () => {
    const marker: SourceIntentEntry = { ...review, id: "marker-1", state: "marker", intent: {
      ...review.intent, kind: "marker", attention: "none", title: "Run milestone", effort: undefined,
      source: { ...review.intent.source, objectType: "run_marker" },
    } };
    let entries: SourceIntentEntry[] = [{ ...review, state: "stale" }, marker];
    const updated = { ...review.intent, source: { ...review.intent.source, sequence: 2, sourceRevision: "new-run-revision" } };
    const { command } = mockSource(() => entries, () => {
      entries = [{ ...review, intent: updated }, marker];
      return Response.json(entries[0]);
    });
    const user = userEvent.setup();
    showPage();
    expect(await screen.findByText(copy.staleDetail)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.preview })).toBeNull();
    await user.click(screen.getByText(copy.importTitle));
    await user.click(screen.getByRole("button", { name: copy.loadSelected }));
    expect(screen.getByLabelText(copy.jsonLabel)).toHaveValue(JSON.stringify(review.intent, null, 2));
    fireEvent.change(screen.getByLabelText(copy.jsonLabel), { target: { value: JSON.stringify(updated) } });
    await user.click(screen.getByRole("button", { name: copy.importAction }));
    await waitFor(() => expect(command).toHaveBeenCalledWith("/intents", { intent: updated, idempotencyKey: expect.any(String) }));
    expect(await screen.findByRole("button", { name: copy.preview })).toBeInTheDocument();
    await user.click(screen.getByRole("link", { name: marker.intent.title }));
    expect(await screen.findByText(copy.markerDetail)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.preview })).toBeNull();
    expect(screen.queryByRole("button", { name: copy.release })).toBeNull();
  });

  it("shows capability loading and retries discovery after a service failure", async () => {
    vi.stubGlobal("fetch", vi.fn()
      .mockResolvedValueOnce(Response.json({}, { status: 503 }))
      .mockResolvedValueOnce(Response.json([capability]))
      .mockResolvedValueOnce(Response.json([review])));
    showPage();
    expect(screen.getByText(copy.loading)).toBeInTheDocument();
    expect(await screen.findByRole("alert")).toHaveTextContent(copy.unavailable);
    expect(screen.queryByText(copy.importTitle)).toBeNull();
    await userEvent.setup().click(screen.getByRole("button", { name: copy.refresh }));
    expect(await screen.findByRole("heading", { name: copy.fixture })).toBeInTheDocument();
    expect(await screen.findByRole("link", { name: review.intent.title })).toBeInTheDocument();
  });

  it("preserves source filtering and reports a missing deep-linked item", async () => {
    const { list, command } = mockSource(() => [review]);
    const missingSource = showPage(review.id, "unknown-source");
    expect(await screen.findByText(copy.sourceMissing)).toBeInTheDocument();
    expect(list).not.toHaveBeenCalled();
    missingSource.unmount();
    showPage("missing-intent");
    expect(await screen.findByText(copy.intentMissing)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: review.intent.title })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.preview })).toBeNull();
    expect(command).not.toHaveBeenCalled();
  });

  it("opens a linked intent outside the recent source list", async () => {
    const historical = { ...review, id: "historical", intent: { ...review.intent, title: "Historical source item" } };
    const find = vi.fn((id: string) => id === historical.id ? historical : undefined);
    mockSource(() => [review], undefined, find);
    showPage(historical.id);
    expect(await screen.findByRole("link", { name: historical.intent.title })).toHaveAttribute("aria-current", "location");
    expect(find).toHaveBeenCalledWith(historical.id);
  });

  it("removes an invalidated preview after the server reports stale constraints", async () => {
    let entry = review;
    const { command } = mockSource(() => [entry], (path) => {
      if (path.endsWith("/preview")) return Response.json(slot);
      entry = { ...entry, state: "stale" };
      return Response.json({ code: "source_intent_conflict", message: "source constraints expired" }, { status: 409 });
    });
    const user = userEvent.setup();
    showPage();
    fireEvent.change(await screen.findByLabelText(copy.time), { target: { value: "10:45" } });
    await user.click(screen.getByRole("button", { name: copy.preview }));
    await user.click(await screen.findByRole("button", { name: copy.accept }));
    expect(await screen.findByText(copy.staleDetail)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.accept })).toBeNull();
    expect(screen.queryByRole("button", { name: copy.preview })).toBeNull();
    expect(command).toHaveBeenCalledTimes(2);
  });

  it("leaves unknown effort unreserved and validates the source of a JSON draft", async () => {
    const unknown = { ...review, intent: { ...review.intent, effort: { basis: "source", remaining: { centralMinutes: null } } } };
    const { command } = mockSource(() => [unknown]);
    const user = userEvent.setup();
    showPage();
    expect(await screen.findByText(copy.unknownEffort)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: copy.preview })).toBeNull();
    await user.click(screen.getByText(copy.importTitle));
    const json = screen.getByLabelText(copy.jsonLabel);
    const submit = screen.getByRole("button", { name: copy.importAction });
    fireEvent.change(json, { target: { value: "{" } });
    await user.click(submit);
    expect(screen.getByRole("alert")).toHaveTextContent(copy.invalidJson);
    fireEvent.change(json, { target: { value: JSON.stringify({ source: ["agent-work"] }) } });
    await user.click(submit);
    expect(screen.getByRole("alert")).toHaveTextContent(copy.wrongSource);
    fireEvent.change(json, { target: { value: JSON.stringify({ source: { appId: "another-source" } }) } });
    await user.click(submit);
    expect(screen.getByRole("alert")).toHaveTextContent(copy.wrongSource);
    expect(command).not.toHaveBeenCalled();
  });

  it("imports a complete Agent Manager export with its original delivery key", async () => {
    const appId = "agent-manager";
    const observation = { ...review.intent, source: { ...review.intent.source, appId } };
    const exported = { intent: observation, idempotencyKey: "agent-review-original-key" };
    const { command } = mockSource(() => [], () => Response.json({ ...review, intent: observation }), undefined, {
      ...capability, id: appId, supportedKinds: ["human_work"],
    });
    const user = userEvent.setup();
    showPage("", appId);
    expect(await screen.findByRole("heading", { name: copy.agentManager })).toBeVisible();
    await user.click(await screen.findByText(copy.agentImportTitle));
    const json = screen.getByLabelText(copy.jsonLabel);
    const submit = screen.getByRole("button", { name: copy.importAction });
    fireEvent.change(json, { target: { value: JSON.stringify({ intent: observation }) } });
    await user.click(submit);
    expect(screen.getByRole("alert")).toHaveTextContent(copy.agentExportMissingKey);
    expect(command).not.toHaveBeenCalled();
    fireEvent.change(json, { target: { value: JSON.stringify(exported) } });
    await user.click(submit);
    expect(await screen.findByText(copy.recorded)).toBeInTheDocument();
    expect(command).toHaveBeenCalledWith("/intents", exported);
  });
});
