import { create } from "@bufbuild/protobuf";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { ChatSchema } from "@vrooli/proto-types/portal/v1/chat/chat_pb";
import { ChatMode } from "@vrooli/proto-types/portal/v1/shared/common_pb";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { renderWithProviders } from "../test-utils";
import { StudioRouteHarness } from "../test-utils/StudioRouteHarness";

const renderPortal = () => renderWithProviders(<StudioRouteHarness initialEntries={["/apps"]} />, { withoutRouter: true });
const clickNavigation = (key: "apps" | "chat") => {
  const link = screen.getAllByTestId(selectors.layout.navLink({ key }))[0];
  if (!link) throw new Error(`Missing ${key} navigation link`);
  fireEvent.click(link);
};

const chatAPI = vi.hoisted(() => ({
  listChats: vi.fn(), getMessageTree: vi.fn(), sendPortalMessage: vi.fn(),
  listPortalAgentAdmissions: vi.fn(), getPortalAgentRun: vi.fn(), stopPortalAgentRun: vi.fn(),
  createPortalChat: vi.fn(), createPortalGroup: vi.fn(), updatePortalGroupCollapsed: vi.fn(),
  editPortalMessage: vi.fn(), regeneratePortalMessage: vi.fn(), streamPortalCompletion: vi.fn(),
  ChatMode: { UNSPECIFIED: 0, LLM: 1, AGENT: 2 },
  AgentHarness: { UNSPECIFIED: 0, CLAUDE_CODE: 1, CODEX: 2, OPENCODE: 3, GROK: 4 },
}));
const transportHarness = vi.hoisted(() => ({ fetch: null as unknown as typeof fetch }));

vi.mock("../api/chat", () => chatAPI);
vi.mock("../api/client", async () => {
  const { createScenarioConnectTransport } = await import("@vrooli/api-base");
  return {
    transport: createScenarioConnectTransport({
      baseUrl: "http://portal.test/api/v1",
      fetch: (input, init) => transportHarness.fetch(input, init),
    }),
  };
});
vi.mock("../features/integrations/ModeIndicator", () => ({ ModeIndicator: () => <div /> }));
vi.mock("../features/surfaces/SurfaceCatalog", () => ({ SurfaceCatalog: () => <div /> }));
vi.mock("../features/search/EcosystemOmnibox", () => ({ EcosystemOmnibox: () => <div /> }));
vi.mock("../features/brief/BriefInspector", () => ({ BriefInspector: () => <div />, BriefMessage: () => <div /> }));
vi.mock("../features/chat/VoiceComposerButton", () => ({ VoiceComposerButton: () => <div /> }));
vi.mock("../features/chat/MessageSpeechButton", () => ({ MessageSpeechButton: () => <div /> }));

const chat = create(ChatSchema, {
  id: "chat-recovery", title: "Recovery thread", mode: ChatMode.LLM, model: "openai/gpt-4.1-mini",
  webSearchEnabled: true, createdAt: "2026-11-20T00:00:00Z", updatedAt: "2026-11-20T00:00:00Z",
});

const applicationRequests: Array<{ path: string; body: Record<string, unknown> }> = [];
let catalogReads = 0;

async function applicationTransportFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const url = new URL(typeof input === "string" || input instanceof URL ? input : input.url);
  const requestText = typeof init?.body === "string" ? init.body : await new Response(init?.body as BodyInit).text();
  const body = JSON.parse(requestText) as Record<string, unknown>;
  applicationRequests.push({ path: url.pathname, body });

  if (url.pathname.endsWith("/ListApplications")) {
    catalogReads += 1;
    if (catalogReads === 3) {
      return new Response(JSON.stringify({ code: "unavailable", message: "application inventory unavailable" }), {
        status: 503,
        headers: { "Content-Type": "application/json" },
      });
    }
    return new Response(JSON.stringify({ applications: [
      { scenario: "notes", label: "Notes", description: "Notes app", runtimeState: "running" },
      { scenario: "calendar", label: "Calendar", description: "Calendar app", runtimeState: "running" },
    ] }), { status: 200, headers: { "Content-Type": "application/json" } });
  }

  if (url.pathname.endsWith("/ResolveApplication")) {
    const scenario = typeof body.scenario === "string" ? body.scenario : "";
    const label = scenario === "calendar" ? "Calendar" : "Notes";
    return new Response(JSON.stringify({
      application: { scenario, label, runtimeState: "running" },
      url: scenario === "calendar" ? "http://localhost:4302/" : "http://localhost:4301/",
      instanceVariant: "live",
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  }

  throw new Error(`Unexpected Portal application request: ${url.pathname}`);
}

beforeEach(() => {
  applicationRequests.length = 0;
  catalogReads = 0;
  vi.resetAllMocks();
  transportHarness.fetch = applicationTransportFetch;
  chatAPI.listChats.mockResolvedValue({ chats: [chat], groups: [] });
  chatAPI.getMessageTree.mockResolvedValue({ messages: [], activeLeafMessageId: "" });
  chatAPI.listPortalAgentAdmissions.mockResolvedValue({ admissions: [], nextPageToken: "" });
});

it("keeps discovery and the conversation widget through a catalog 503, then retries and invokes the recovered selection", async () => {
  renderPortal();

  const notesButton = await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "notes" }));
  fireEvent.click(notesButton);
  const notesWidget = await screen.findByTestId(selectors.chat.applicationWidget);
  expect(notesWidget.querySelector("iframe")).toHaveAttribute("src", "http://localhost:4301/");

  const composer = await screen.findByTestId(selectors.chat.composerInput);
  fireEvent.change(composer, { target: { value: "Keep this draft during the outage" } });
  const openWindow = vi.spyOn(window, "open").mockImplementation(() => null);
  fireEvent.click(screen.getByRole("button", { name: strings.appLibrary.widgetOpen }));
  expect(openWindow).toHaveBeenCalledWith("http://localhost:4301/", "_blank", "noopener,noreferrer");
  expect(composer).toHaveValue("Keep this draft during the outage");
  openWindow.mockRestore();
  clickNavigation("apps");
  await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" }));
  const search = screen.getByTestId(selectors.appLibrary.searchInput);
  fireEvent.change(search, { target: { value: "calendar" } });
  fireEvent.click(screen.getByRole("button", { name: strings.appLibrary.refresh }));

  expect(await screen.findByRole("alert")).toHaveTextContent(strings.errors.unavailable);
  expect(screen.getByTestId(selectors.appLibrary.searchInput)).toHaveValue("calendar");
  expect(await screen.findByTestId(selectors.appLibrary.openButton({ scenario: "calendar" }))).toBeDisabled();
  expect(screen.getByTestId(selectors.chat.applicationWidget).querySelector("iframe")).toHaveAttribute("src", "http://localhost:4301/");
  expect(composer).toHaveValue("Keep this draft during the outage");

  fireEvent.click(screen.getByRole("button", { name: strings.appLibrary.retry }));
  await waitFor(() => expect(screen.queryByRole("alert")).not.toBeInTheDocument());
  expect(search).toHaveValue("calendar");
  const calendarButton = screen.getByTestId(selectors.appLibrary.openButton({ scenario: "calendar" }));
  expect(calendarButton).toBeEnabled();
  fireEvent.click(calendarButton);

  await waitFor(() => expect(screen.getByTestId(selectors.chat.applicationWidget)).toHaveAttribute("aria-label", "Calendar"));
  expect(screen.getByTestId(selectors.chat.applicationWidget).querySelector("iframe")).toHaveAttribute("src", "http://localhost:4302/");
  expect(search).toHaveValue("calendar");
  expect(composer).toHaveValue("Keep this draft during the outage");
  expect(applicationRequests.filter(request => request.path.endsWith("/ListApplications"))).toHaveLength(4);
  const resolvedTargets = applicationRequests.filter(request => request.path.endsWith("/ResolveApplication"));
  expect(resolvedTargets.length).toBeGreaterThanOrEqual(2);
  expect(resolvedTargets.every(request => request.body.useGateway !== true && request.body.instanceVariant === "live")).toBe(true);
  expect(resolvedTargets.map(request => request.body.scenario)).toContain("notes");
  expect(resolvedTargets.map(request => request.body.scenario)).toContain("calendar");
});
