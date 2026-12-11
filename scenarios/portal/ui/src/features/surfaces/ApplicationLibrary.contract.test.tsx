import { Code, ConnectError } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import {
  ApplicationSchema,
  ListApplicationsResponseSchema,
  ResolveApplicationResponseSchema,
} from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import type { ReactNode } from "react";
import { beforeEach, expect, it, vi } from "vitest";
import { ApplicationLibrary } from "./ApplicationLibrary";
import { ScenarioViewerFrame } from "./ScenarioViewerFrame";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import type { ApplicationTarget } from "../../api/applications";
import { ChatAccountProvider } from "../chat/ChatAccount";

const catalog = vi.hoisted(() => ({
  listApplications: vi.fn(),
  resolveApplication: vi.fn(),
}));
const pinApi = vi.hoisted(() => ({ list: vi.fn(), set: vi.fn() }));
const conversationDraftLabel = "conversation draft";

vi.mock("@connectrpc/connect", async importOriginal => {
  const actual = await importOriginal<typeof import("@connectrpc/connect")>();
  return { ...actual, createClient: () => catalog };
});
vi.mock("../../api/client", () => ({ transport: {} }));
vi.mock("../../api/applicationPins", () => ({ listApplicationPins: pinApi.list, setApplicationPin: pinApi.set }));

function renderStudio(ui: ReactNode) {
  return renderWithProviders(<ChatAccountProvider account={{id:"test-actor",realm:"test",token:"test-token",expires:Date.now()+60_000}}>{ui}</ChatAccountProvider>);
}

function ConversationHarness({ layout }: { layout?: "home" | "gallery" } = {}) {
  const [target, setTarget] = useState<ApplicationTarget>();
  const [draft, setDraft] = useState("Keep the conversation draft");
  return <>
    <ApplicationLibrary onOpenInChat={setTarget} layout={layout} />
    <section aria-label="conversation state">
      {target && <>
        <div data-testid="conversation-widget" aria-label={target.application.label} data-src={target.url} />
        <ScenarioViewerFrame scenario={target.application.scenario} src={target.url} title={target.application.label} variant={target.variant} />
      </>}
      <textarea aria-label={conversationDraftLabel} value={draft} onChange={event => setDraft(event.target.value)} />
    </section>
  </>;
}

beforeEach(() => {
  catalog.listApplications.mockReset();
  catalog.resolveApplication.mockReset();
  pinApi.list.mockReset().mockResolvedValue([]);
  pinApi.set.mockReset().mockImplementation(async (scenario:string,pinned:boolean)=>pinned?[scenario]:[]);
});

it("recovers from an embedded app failure through its standalone route without losing discovery or draft", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  catalog.listApplications.mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [notes, calendar] }));
  catalog.resolveApplication
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: notes, url: "http://localhost:4201/", instanceVariant: "live" }))
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: calendar, url: "http://localhost:4202/", instanceVariant: "live" }));

  renderStudio(<ConversationHarness />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  const notesFrame = await screen.findByTitle(notes.label);
  fireEvent.error(notesFrame);
  const standalone = screen.getByRole("link", { name: strings.appLibrary.openDirect });
  expect(standalone).toHaveAttribute("href", new URL("http://localhost:4201/", window.location.href).href);
  const draft = screen.getByRole("textbox", { name: conversationDraftLabel });
  expect(draft).toHaveValue("Keep the conversation draft");
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("");

  fireEvent.click(screen.getByRole("button", { name: strings.appLibrary.retryViewer }));
  expect(await screen.findByTitle(notes.label)).toBeInTheDocument();
  fireEvent.change(screen.getByTestId(selectors.appLibrary.searchInput), { target: { value: "calendar" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Calendar"));
  expect(new URL((await screen.findByTitle(calendar.label) as HTMLIFrameElement).src).origin).toBe("http://localhost:4202");
  expect(draft).toHaveValue("Keep the conversation draft");
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
});

it("retries a previously failed widget when discovery switches away and selects that target again", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  catalog.listApplications.mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [notes, calendar] }));
  catalog.resolveApplication
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: notes, url: "http://localhost:4201/", instanceVariant: "live" }))
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: calendar, url: "http://localhost:4202/", instanceVariant: "live" }))
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: notes, url: "http://localhost:4201/", instanceVariant: "live" }));

  renderStudio(<ConversationHarness />);
  const draft = screen.getByRole("textbox", { name: conversationDraftLabel });
  const openNotes = await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" }));
  const search = screen.getByTestId(selectors.appLibrary.searchInput);
  fireEvent.click(openNotes);
  fireEvent.error(await screen.findByTitle(notes.label));
  expect(screen.getByTestId("scenario-viewer-unavailable")).toBeInTheDocument();
  expect(draft).toHaveValue("Keep the conversation draft");

  fireEvent.change(search, { target: { value: "calendar" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", calendar.label));
  expect(new URL((await screen.findByTitle(calendar.label) as HTMLIFrameElement).src).origin).toBe("http://localhost:4202");
  expect(draft).toHaveValue("Keep the conversation draft");

  fireEvent.change(search, { target: { value: "notes" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", notes.label));
  expect(new URL((await screen.findByTitle(notes.label) as HTMLIFrameElement).src).origin).toBe("http://localhost:4201");
  expect(screen.queryByTestId("scenario-viewer-unavailable")).not.toBeInTheDocument();
  expect(search).toHaveValue("notes");
  expect(draft).toHaveValue("Keep the conversation draft");
});

it("keeps the selected widget and conversation draft through invalid and unavailable targets, then retries the current selection", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  catalog.listApplications.mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [notes, calendar] }));
  catalog.resolveApplication
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: notes, url: "http://localhost:4201/", instanceVariant: "live" }))
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: notes, url: "http://localhost:4202/", instanceVariant: "live" }))
    .mockRejectedValueOnce(new ConnectError("gateway temporarily unavailable", Code.Unavailable))
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: calendar, url: "http://localhost:4202/", instanceVariant: "live" }));

  renderStudio(<ConversationHarness />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("data-src", "http://localhost:4201/"));
  expect(catalog.listApplications).toHaveBeenCalledWith({}, expect.objectContaining({ signal: expect.any(AbortSignal) }));
  expect(catalog.resolveApplication).toHaveBeenNthCalledWith(1, { scenario: "notes", useGateway: false, instanceVariant: "live" }, expect.objectContaining({ signal: expect.any(AbortSignal) }));
  const draft = screen.getByRole("textbox", { name: "conversation draft" });
  expect(draft).toHaveValue("Keep the conversation draft");

  const search = screen.getByTestId(selectors.appLibrary.searchInput);
  fireEvent.change(search, { target: { value: "calendar" } });
  const openCalendar = await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" }));
  fireEvent.click(openCalendar);
  await waitFor(() => expect(catalog.resolveApplication).toHaveBeenCalledTimes(2));
  expect(await screen.findByRole("alert")).toHaveTextContent(strings.appLibrary.resolveFailed);
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
  expect(screen.getByTestId("conversation-widget")).toHaveAttribute("data-src", "http://localhost:4201/");
  expect(draft).toHaveValue("Keep the conversation draft");

  fireEvent.click(openCalendar);
  await waitFor(() => expect(catalog.resolveApplication).toHaveBeenCalledTimes(3));
  expect(await screen.findByRole("alert")).toHaveTextContent(strings.errors.unavailable);
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
  expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Notes");
  expect(draft).toHaveValue("Keep the conversation draft");

  fireEvent.click(openCalendar);
  await waitFor(() => expect(catalog.resolveApplication).toHaveBeenCalledTimes(4));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Calendar"));
  expect(screen.getByTestId("conversation-widget")).toHaveAttribute("data-src", "http://localhost:4202/");
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
  expect(draft).toHaveValue("Keep the conversation draft");
  expect(catalog.resolveApplication).toHaveBeenNthCalledWith(4, { scenario: "calendar", useGateway: false, instanceVariant: "live" }, expect.objectContaining({ signal: expect.any(AbortSignal) }));
});

it("keeps healthy apps visible when one live resolver fails and refreshes identity before retry", async () => { // [REQ:PORTAL-EVERYWHERE-CAT-02] [REQ:OT-P0-003]
  const gateway = create(ApplicationSchema, { scenario: "ai-gateway", label: "AI Gateway", runtimeState: "running" });
  const hub = create(ApplicationSchema, { scenario: "integration-hub", label: "Integration Hub", runtimeState: "running" });
  const applications = create(ListApplicationsResponseSchema, { applications: [gateway, hub] });
  catalog.listApplications.mockResolvedValue(applications);
  catalog.resolveApplication
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: gateway, url: "http://localhost:4300/", instanceVariant: "live" }))
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: gateway, url: "http://localhost:4300/", instanceVariant: "live" }))
    .mockRejectedValueOnce(new ConnectError("application live instance unavailable", Code.FailedPrecondition))
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: hub, url: "http://localhost:4301/", instanceVariant: "live" }));

  renderStudio(<ConversationHarness layout="gallery" />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "ai-gateway" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "AI Gateway"));

  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "integration-hub" })));
  const unavailable = await screen.findByRole("alert");
  expect(unavailable).toHaveTextContent(strings.appLibrary.targetAvailabilityUnknown);
  expect(screen.getByTestId(selectors.appLibrary.card({ scenario: "ai-gateway" }))).toBeInTheDocument();
  expect(screen.getByTestId(selectors.appLibrary.card({ scenario: "integration-hub" }))).toBeInTheDocument();
  expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "AI Gateway");
  const openHub = screen.getByTestId(selectors.appLibrary.openButton({ scenario: "integration-hub" }));
  expect(openHub).toBeDisabled();
  expect(openHub).toHaveClass("disabled:opacity-50");
  const hubCard = screen.getByTestId(selectors.appLibrary.card({ scenario: "integration-hub" }));
  expect(within(hubCard).getByRole("button", { name: strings.appLibrary.previewApp })).toBeDisabled();
  expect(screen.getByTestId(selectors.appLibrary.routeButton({ scenario: "integration-hub" }))).toBeDisabled();
  expect(screen.getByTestId(selectors.appLibrary.routeButton({ scenario: "ai-gateway" }))).toHaveAttribute("href", "/apps/ai-gateway");

  fireEvent.click(screen.getByRole("button", { name: strings.appLibrary.retry }));
  await waitFor(() => expect(catalog.listApplications).toHaveBeenCalledTimes(2));
  await waitFor(() => expect(catalog.resolveApplication).toHaveBeenCalledTimes(4));
  expect(catalog.listApplications.mock.invocationCallOrder[1]!).toBeLessThan(catalog.resolveApplication.mock.invocationCallOrder[3]!);
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Integration Hub"));
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: strings.appLibrary.retry })).not.toBeInTheDocument();
  expect(catalog.resolveApplication).toHaveBeenNthCalledWith(4, { scenario: "integration-hub", useGateway: false, instanceVariant: "live" }, expect.objectContaining({ signal: expect.any(AbortSignal) }));
});

it("requires a fresh catalog before invoking a scenario reported stopped during target resolution", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  const applications = create(ListApplicationsResponseSchema, { applications: [notes, calendar] });
  catalog.listApplications.mockResolvedValueOnce(applications).mockResolvedValueOnce(applications);
  catalog.resolveApplication
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: notes, url: "http://localhost:4201/", instanceVariant: "live" }))
    .mockRejectedValueOnce(new ConnectError("application is stopped", Code.FailedPrecondition))
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: calendar, url: "http://localhost:4202/", instanceVariant: "live" }));

  renderStudio(<ConversationHarness />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Notes"));
  const draft = screen.getByRole("textbox", { name: conversationDraftLabel });
  fireEvent.change(screen.getByTestId(selectors.appLibrary.searchInput), { target: { value: "calendar" } });
  const calendarButton = await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" }));
  fireEvent.click(calendarButton);

  expect(await screen.findByRole("alert")).toHaveTextContent(strings.appLibrary.targetAvailabilityUnknown);
  expect(calendarButton).toBeDisabled();
  expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Notes");
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
  expect(draft).toHaveValue("Keep the conversation draft");

  fireEvent.click(screen.getByTestId(selectors.appLibrary.refreshButton));
  await waitFor(() => expect(screen.getByTestId(selectors.appLibrary.openButton({ scenario: "calendar" }))).toBeEnabled());
  fireEvent.click(screen.getByTestId(selectors.appLibrary.openButton({ scenario: "calendar" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Calendar"));
  expect(draft).toHaveValue("Keep the conversation draft");
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
});

it("keeps the current widget and draft while a failed catalog refresh disables stale app targets", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  const applications = create(ListApplicationsResponseSchema, { applications: [notes, calendar] });
  catalog.listApplications
    .mockResolvedValueOnce(applications)
    .mockRejectedValueOnce(new ConnectError("catalog temporarily unavailable", Code.Unavailable))
    .mockResolvedValueOnce(applications);
  catalog.resolveApplication
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: notes, url: "http://localhost:4201/", instanceVariant: "live" }))
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: calendar, url: "http://localhost:4202/", instanceVariant: "live" }));

  renderStudio(<ConversationHarness />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Notes"));
  const draft = screen.getByRole("textbox", { name: "conversation draft" });
  const search = screen.getByTestId(selectors.appLibrary.searchInput);
  fireEvent.change(search, { target: { value: "calendar" } });

  fireEvent.click(screen.getByRole("button", { name: strings.appLibrary.refresh }));
  await screen.findByRole("alert");
  expect(screen.getByTestId(selectors.appLibrary.openButton({ scenario: "calendar" }))).toBeDisabled();
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
  expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Notes");
  expect(draft).toHaveValue("Keep the conversation draft");
  expect(catalog.resolveApplication).toHaveBeenCalledTimes(1);

  fireEvent.click(screen.getByRole("button", { name: strings.appLibrary.retry }));
  await waitFor(() => expect(screen.queryByRole("alert")).not.toBeInTheDocument());
  fireEvent.click(screen.getByTestId(selectors.appLibrary.openButton({ scenario: "calendar" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Calendar"));
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
  expect(draft).toHaveValue("Keep the conversation draft");
});

it("recovers a timed-out scenario resolution without losing the current widget or draft", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  catalog.listApplications.mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [notes, calendar] }));
  catalog.resolveApplication
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: notes, url: "http://localhost:4201/", instanceVariant: "live" }))
    .mockRejectedValueOnce(new ConnectError("gateway request exceeded its deadline", Code.DeadlineExceeded))
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: calendar, url: "http://localhost:4202/", instanceVariant: "live" }));

  renderStudio(<ConversationHarness />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Notes"));
  const draft = screen.getByRole("textbox", { name: "conversation draft" });
  const search = screen.getByTestId(selectors.appLibrary.searchInput);
  fireEvent.change(search, { target: { value: "calendar" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" })));

  expect(await screen.findByRole("alert")).toHaveTextContent(strings.errors.deadline_exceeded);
  expect(catalog.resolveApplication).toHaveBeenNthCalledWith(
    2,
    { scenario: "calendar", useGateway: false, instanceVariant: "live" },
    expect.objectContaining({ signal: expect.any(AbortSignal), timeoutMs: 15_000 }),
  );
  expect(search).toHaveValue("calendar");
  expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Notes");
  expect(draft).toHaveValue("Keep the conversation draft");

  fireEvent.click(screen.getByTestId(selectors.appLibrary.openButton({ scenario: "calendar" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Calendar"));
  expect(search).toHaveValue("calendar");
  expect(draft).toHaveValue("Keep the conversation draft");
});

it("cancels a pending invocation when background discovery marks its target stopped", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  const stoppedCalendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "stopped" });
  catalog.listApplications
    .mockResolvedValueOnce(create(ListApplicationsResponseSchema, { applications: [notes, calendar] }))
    .mockResolvedValueOnce(create(ListApplicationsResponseSchema, { applications: [notes, stoppedCalendar] }))
    .mockResolvedValueOnce(create(ListApplicationsResponseSchema, { applications: [notes, calendar] }));

  let settlePendingResolve: (target: { application: typeof calendar; url: string }) => void = () => {};
  const pendingResolve = new Promise<{ application: typeof calendar; url: string }>(resolve => { settlePendingResolve = resolve; });
  let pendingSignal: AbortSignal | undefined;
  catalog.resolveApplication
    .mockResolvedValueOnce({ application: notes, url: "http://localhost:4201/", instanceVariant: "live" })
    .mockImplementationOnce((_request: unknown, options: { signal: AbortSignal }) => {
      pendingSignal = options.signal;
      return pendingResolve;
    })
    .mockResolvedValueOnce({ application: calendar, url: "http://localhost:4202/", instanceVariant: "live" });

  const { queryClient } = renderStudio(<ConversationHarness />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Notes"));
  const draft = screen.getByRole("textbox", { name: "conversation draft" });
  fireEvent.change(screen.getByTestId(selectors.appLibrary.searchInput), { target: { value: "calendar" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" })));
  await waitFor(() => expect(catalog.resolveApplication).toHaveBeenCalledTimes(2));

  await act(async () => {
    await queryClient.invalidateQueries({ queryKey: ["application-library"] });
  });

  expect(pendingSignal?.aborted).toBe(true);
  expect(screen.getByTestId(selectors.appLibrary.openButton({ scenario: "calendar" }))).toBeDisabled();
  await act(async () => {
    settlePendingResolve({ application: calendar, url: "http://localhost:4202/" });
    await pendingResolve;
  });
  expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Notes");
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
  expect(draft).toHaveValue("Keep the conversation draft");

  await act(async () => {
    await queryClient.invalidateQueries({ queryKey: ["application-library"] });
  });
  const retry = screen.getByTestId(selectors.appLibrary.openButton({ scenario: "calendar" }));
  expect(retry).toBeEnabled();
  fireEvent.click(retry);
  await waitFor(() => expect(catalog.resolveApplication).toHaveBeenCalledTimes(3));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Calendar"));
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
  expect(draft).toHaveValue("Keep the conversation draft");
});

it("scopes a failed target to its selection and clears stale feedback when the user changes query", async () => {
  const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  catalog.listApplications.mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [notes, calendar] }));
  catalog.resolveApplication
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: calendar, url: "http://localhost:4202/", instanceVariant: "live" }))
    .mockRejectedValueOnce(new ConnectError("notes gateway unavailable", Code.Unavailable))
    .mockResolvedValueOnce(create(ResolveApplicationResponseSchema, { application: notes, url: "http://localhost:4201/", instanceVariant: "live" }));

  renderStudio(<ConversationHarness />);
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Calendar"));
  const draft = screen.getByRole("textbox", { name: "conversation draft" });
  const search = screen.getByTestId(selectors.appLibrary.searchInput);
  fireEvent.change(search, { target: { value: "notes" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));

  expect(await screen.findByRole("alert")).toHaveTextContent(strings.errors.unavailable);
  expect(screen.getByTestId(selectors.appLibrary.openButton({ scenario: "notes" }))).toBeEnabled();
  expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Calendar");
  expect(draft).toHaveValue("Keep the conversation draft");

  fireEvent.change(search, { target: { value: "calendar" } });
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Calendar");
  expect(draft).toHaveValue("Keep the conversation draft");

  fireEvent.change(search, { target: { value: "notes" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  await waitFor(() => expect(screen.getByTestId("conversation-widget")).toHaveAttribute("aria-label", "Notes"));
  expect(draft).toHaveValue("Keep the conversation draft");
});
