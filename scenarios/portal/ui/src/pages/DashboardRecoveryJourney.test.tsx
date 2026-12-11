import { create } from "@bufbuild/protobuf";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import {
  ChatSchema,
} from "@vrooli/proto-types/portal/v1/chat/chat_pb";
import { ChatMode } from "@vrooli/proto-types/portal/v1/shared/common_pb";
import {
  MessageRole,
  MessageSchema,
} from "@vrooli/proto-types/portal/v1/message/message_pb";
import {
  ApplicationSchema,
  ListApplicationsResponseSchema,
  ResolveApplicationResponseSchema,
} from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { renderWithProviders } from "../test-utils";
import { StudioRouteHarness } from "../test-utils/StudioRouteHarness";

const renderPortal = () => renderWithProviders(<StudioRouteHarness />, { withoutRouter: true });
const clickNavigation = (key: "apps" | "chat") => {
  const link = screen.getAllByTestId(selectors.layout.navLink({ key }))[0];
  if (!link) throw new Error(`Missing ${key} navigation link`);
  fireEvent.click(link);
};
const navigateToApps = () => clickNavigation("apps");
const navigateToChat = () => clickNavigation("chat");

const applicationAPI = vi.hoisted(() => ({ listApplications: vi.fn(), resolveApplication: vi.fn() }));
const chatAPI = vi.hoisted(() => ({
  listChats: vi.fn(), getMessageTree: vi.fn(), sendPortalMessage: vi.fn(),
  listPortalAgentAdmissions: vi.fn(), getPortalAgentRun: vi.fn(), stopPortalAgentRun: vi.fn(),
  createPortalChat: vi.fn(), createPortalGroup: vi.fn(), updatePortalGroupCollapsed: vi.fn(),
  editPortalMessage: vi.fn(), regeneratePortalMessage: vi.fn(), streamPortalCompletion: vi.fn(),
  ChatMode: { UNSPECIFIED: 0, LLM: 1, AGENT: 2 },
  AgentHarness: { UNSPECIFIED: 0, CLAUDE_CODE: 1, CODEX: 2, OPENCODE: 3, GROK: 4 },
}));

vi.mock("../api/applications", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api/applications")>(),
  ...applicationAPI,
}));
vi.mock("../api/chat", () => chatAPI);
vi.mock("../features/integrations/ModeIndicator", () => ({ ModeIndicator: () => <div /> }));
vi.mock("../features/surfaces/SurfaceCatalog", () => ({ SurfaceCatalog: () => <div /> }));
vi.mock("../features/search/EcosystemOmnibox", () => ({ EcosystemOmnibox: () => <div /> }));
vi.mock("../features/brief/BriefInspector", () => ({ BriefInspector: () => <div />, BriefMessage: () => <div /> }));
vi.mock("../features/chat/VoiceComposerButton", () => ({ VoiceComposerButton: () => <div /> }));
vi.mock("../features/chat/MessageSpeechButton", () => ({ MessageSpeechButton: () => <div /> }));

const notes = create(ApplicationSchema, { scenario: "notes", label: "Notes", runtimeState: "running" });
const chat = create(ChatSchema, {
  id: "chat-1", title: "Recovery thread", mode: ChatMode.LLM, model: "openai/gpt-4.1-mini",
  webSearchEnabled: true, createdAt: "2026-11-20T00:00:00Z", updatedAt: "2026-11-20T00:00:00Z",
});
const message = create(MessageSchema, {
  id: "message-1", chatId: "chat-1", role: MessageRole.USER, content: "Earlier work",
  createdAt: "2026-11-20T00:00:00Z", updatedAt: "2026-11-20T00:00:00Z",
});

beforeEach(() => {
  vi.resetAllMocks();
  applicationAPI.listApplications.mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [notes] }));
  applicationAPI.resolveApplication.mockImplementation((scenario: string) => {
    const application = scenario === "calendar" ? create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" }) : notes;
    return Promise.resolve(create(ResolveApplicationResponseSchema, {
      application,
      url: scenario === "calendar" ? "http://localhost:4302/" : "http://localhost:4301/",
    }));
  });
  chatAPI.listChats.mockResolvedValue({ chats: [chat], groups: [] });
  chatAPI.getMessageTree.mockResolvedValue({ messages: [message], activeLeafMessageId: message.id });
  chatAPI.listPortalAgentAdmissions.mockResolvedValue({
    admissions: [{ chatId: "chat-1", messageId: "agent-message-1" }], nextPageToken: "",
  });
});

it("keeps the selected app and unsent draft through catalog loss and recovered agent status", async () => {
  renderPortal();

  navigateToApps();
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  const widget = await screen.findByTestId(selectors.chat.applicationWidget);
  expect(widget).toHaveAttribute("aria-label", "Notes");
  expect(widget.querySelector("iframe")).toHaveAttribute("src", "http://localhost:4301/");

  navigateToApps();
  await screen.findByTestId(selectors.appLibrary.searchInput);
  applicationAPI.listApplications.mockRejectedValueOnce(new Error("catalog unavailable"));
  fireEvent.click(screen.getByRole("button", { name: strings.appLibrary.refresh }));
  expect(await screen.findByTestId(selectors.appLibrary.state({ kind: "error" }))).toHaveTextContent("catalog unavailable");

  navigateToChat();
  expect(screen.getByTestId(selectors.chat.applicationWidget)).toHaveAttribute("aria-label", "Notes");
  const composer = screen.getByTestId(selectors.chat.composerInput);
  fireEvent.change(composer, { target: { value: "Keep this unfinished draft" } });
  expect(screen.getByTestId(selectors.chat.sendButton)).toBeInTheDocument();
  expect(screen.getByTestId(selectors.chat.applicationWidget)).toHaveAttribute("aria-label", "Notes");
  expect(composer).toHaveValue("Keep this unfinished draft");
});

it("cancels an invocation invalidated by refresh while retaining the active widget and draft", async () => {
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  const calendarStopped = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "stopped" });
  const initialCatalog = create(ListApplicationsResponseSchema, { applications: [notes, calendar] });
  const refreshedCatalog = create(ListApplicationsResponseSchema, { applications: [notes, calendarStopped] });
  const notesTarget = create(ResolveApplicationResponseSchema, { application: notes, url: "http://localhost:4301/" });
  const calendarTarget = create(ResolveApplicationResponseSchema, { application: calendar, url: "http://localhost:4302/" });
  let settleCalendarResolution: (value: typeof calendarTarget) => void = () => {};
  const delayedCalendarResolution = new Promise<typeof calendarTarget>(resolve => { settleCalendarResolution = resolve; });
  let settleCatalogRefresh: (value: typeof refreshedCatalog) => void = () => {};
  const delayedCatalogRefresh = new Promise<typeof refreshedCatalog>(resolve => { settleCatalogRefresh = resolve; });
  let refreshingCatalog = false;
  let calendarSignal: AbortSignal | undefined;
  applicationAPI.listApplications.mockReset().mockImplementation(() => refreshingCatalog ? delayedCatalogRefresh : Promise.resolve(initialCatalog));
  applicationAPI.resolveApplication.mockReset()
    .mockImplementation((scenario: string, signal?: AbortSignal) => {
      if (scenario !== "calendar") return Promise.resolve(notesTarget);
      calendarSignal = signal;
      return delayedCalendarResolution;
    });

  renderPortal();

  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  expect(await screen.findByTestId(selectors.chat.applicationWidget)).toHaveAttribute("aria-label", "Notes");
  const composer = await screen.findByTestId(selectors.chat.composerInput);
  fireEvent.change(composer, { target: { value: "Keep this work while refreshing" } });

  navigateToApps();
  fireEvent.change(await screen.findByTestId(selectors.appLibrary.searchInput), { target: { value: "calendar" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" })));
  await waitFor(() => expect(applicationAPI.resolveApplication.mock.calls.filter(([scenario]) => scenario === "calendar")).toHaveLength(1));

  refreshingCatalog = true;
  fireEvent.click(screen.getByTestId(selectors.appLibrary.refreshButton));
  expect(calendarSignal?.aborted).toBe(true);
  await waitFor(() => expect(screen.getByTestId(selectors.appLibrary.openButton({ scenario: "calendar" }))).toBeDisabled());
  await act(async () => { settleCatalogRefresh(refreshedCatalog); await delayedCatalogRefresh; });
  await waitFor(() => expect(screen.getByTestId(selectors.appLibrary.openButton({ scenario: "calendar" }))).toBeDisabled());

  await act(async () => { settleCalendarResolution(calendarTarget); await delayedCalendarResolution; });

  expect(screen.getByTestId(selectors.chat.applicationWidget)).toHaveAttribute("aria-label", "Notes");
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
  navigateToChat();
  expect(screen.getByTestId(selectors.chat.composerInput)).toHaveValue("Keep this work while refreshing");
  expect((await screen.findByTestId(selectors.chat.applicationWidget)).querySelector("iframe")).toHaveAttribute("src", "http://localhost:4301/");
});

it("switches scenario widgets from the App Library while preserving the actual chat draft", async () => {
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  applicationAPI.listApplications.mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [notes, calendar] }));
  applicationAPI.resolveApplication.mockReset().mockImplementation((scenario: string, _signal: AbortSignal) => {
    return Promise.resolve(create(ResolveApplicationResponseSchema, { application: scenario === "notes" ? notes : calendar, url: scenario === "notes" ? "http://localhost:4301/" : "http://localhost:4302/" }));
  });

  renderPortal();

  navigateToApps();
  const composer = await screen.findByTestId(selectors.chat.composerInput);
  fireEvent.change(composer, { target: { value: "Keep this work while switching scenario widgets" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  await waitFor(() => expect(screen.getByTestId(selectors.pages.chat)).toBeInTheDocument());
  expect(screen.getByTestId(selectors.chat.applicationWidget).querySelector("iframe")).toHaveAttribute("src", "http://localhost:4301/");
  expect(composer).toHaveValue("Keep this work while switching scenario widgets");

  navigateToApps();
  const search = await screen.findByTestId(selectors.appLibrary.searchInput);
  fireEvent.change(search, { target: { value: "calendar" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" })));
  await waitFor(() => expect(screen.getByTestId(selectors.chat.applicationWidget)).toHaveAttribute("aria-label", "Calendar"));
  expect(screen.getByTestId(selectors.chat.applicationWidget).querySelector("iframe")).toHaveAttribute("src", "http://localhost:4302/");
  expect(composer).toHaveValue("Keep this work while switching scenario widgets");

  navigateToApps();
  fireEvent.change(search, { target: { value: "notes" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  await waitFor(() => expect(screen.getByTestId(selectors.chat.applicationWidget)).toHaveAttribute("aria-label", "Notes"));
  expect(screen.getByTestId(selectors.chat.applicationWidget).querySelector("iframe")).toHaveAttribute("src", "http://localhost:4301/");
  expect(screen.queryByText(strings.appLibrary.previewUnavailable)).not.toBeInTheDocument();
  expect(search).toHaveValue("notes");
  expect(composer).toHaveValue("Keep this work while switching scenario widgets");
});

it("keeps each selected scenario widget with its conversation while navigating threads", async () => {
  const calendar = create(ApplicationSchema, { scenario: "calendar", label: "Calendar", runtimeState: "running" });
  const otherChat = create(ChatSchema, {
    id: "chat-2", title: "Second thread", mode: ChatMode.LLM, model: "openai/gpt-4.1-mini",
    webSearchEnabled: true, createdAt: "2026-11-20T00:01:00Z", updatedAt: "2026-11-20T00:01:00Z",
  });
  applicationAPI.listApplications.mockResolvedValue(create(ListApplicationsResponseSchema, { applications: [notes, calendar] }));
  applicationAPI.resolveApplication.mockImplementation((scenario: string) => Promise.resolve({
    application: scenario === "notes" ? notes : calendar,
    url: scenario === "notes" ? "http://localhost:4301/" : "http://localhost:4302/",
  }));
  chatAPI.listChats.mockResolvedValue({ chats: [chat, otherChat], groups: [] });

  renderPortal();

  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" })));
  expect(await screen.findByTestId(selectors.chat.applicationWidget)).toHaveAttribute("aria-label", "Notes");
  fireEvent.click(await screen.findByTestId(selectors.chat.chat({ id: "chat-2" })));
  await waitFor(() => expect(screen.queryByTestId(selectors.chat.applicationWidget)).not.toBeInTheDocument());

  navigateToApps();
  fireEvent.change(await screen.findByTestId(selectors.appLibrary.searchInput), { target: { value: "calendar" } });
  fireEvent.click(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" })));
  expect(await screen.findByTestId(selectors.chat.applicationWidget)).toHaveAttribute("aria-label", "Calendar");

  fireEvent.click(await screen.findByTestId(selectors.chat.chat({ id: "chat-1" })));
  await waitFor(() => expect(screen.getByTestId(selectors.chat.applicationWidget)).toHaveAttribute("aria-label", "Notes"));
  expect(screen.getByTestId(selectors.chat.applicationWidget).querySelector("iframe")).toHaveAttribute("src", "http://localhost:4301/");
  fireEvent.click(await screen.findByTestId(selectors.chat.chat({ id: "chat-2" })));
  await waitFor(() => expect(screen.getByTestId(selectors.chat.applicationWidget)).toHaveAttribute("aria-label", "Calendar"));
  expect(screen.getByTestId(selectors.chat.applicationWidget).querySelector("iframe")).toHaveAttribute("src", "http://localhost:4302/");
});
