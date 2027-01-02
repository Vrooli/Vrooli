import { deviceApps } from "../../api/deviceApps";
import { ChatAccountProvider } from "./ChatAccount";
import { LaunchAppResponseSchema, ListDevicesResponseSchema } from "@vrooli/proto-types/device-control/v1/devices/devices_pb";
import { desktopClient } from "../../api/desktop";
import * as surfaces from "../../api/surfaces";
import { OwnerListAdmissionsResponseSchema, OwnerOpenResponseSchema, StopResponseSchema } from "@vrooli/proto-types/device-control/v1/desktop/desktop_pb";
import { ListResponseSchema } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import * as desktopCommands from "../surfaces/useDesktopCommands";
import { DesktopSessionsProvider, useDesktopSession } from "../surfaces/useDesktopSession";
import { AgentTasksProvider } from "./useAgentTask";
import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {
  ChatGroupSchema,
  ChatSchema,
} from "@vrooli/proto-types/portal/v1/chat/chat_pb";
import {
  CompletionEventKind,
  CompletionEventSchema,
  MessageRole,
  MessageSchema,
} from "@vrooli/proto-types/portal/v1/message/message_pb";
import { AgentHarness, ChatMode } from "@vrooli/proto-types/portal/v1/shared/common_pb";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { CompanionPresentation, CompanionToolbar } from "../companion/CompanionPresentation";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { renderWithProviders } from "../../test-utils";
import { ChatWorkspace } from "./ChatWorkspace";

const capture = vi.hoisted(() => ({ final: (_text: string) => {} }));
vi.mock("@vrooli/react-component-library/useVoiceInput/3", () => ({
  useVoiceInput: (options: { onTurnStart?: () => void; onTranscript: (text: string) => void }) => {
    capture.final = options.onTranscript;
    return { supported: true, startRecording: async () => options.onTurnStart?.() };
  },
}));

const chatApiMock = vi.hoisted(() => {
  return {
    listPortalAgentAdmissions: vi.fn(),
    getPortalAgentRun: vi.fn(),
    stopPortalAgentRun: vi.fn(),
    listChats: vi.fn(),
    createPortalChat: vi.fn(),
    updatePortalChatModel: vi.fn(),
    createPortalGroup: vi.fn(),
    updatePortalGroupCollapsed: vi.fn(),
    getMessageTree: vi.fn(),
    sendPortalMessage: vi.fn(),
    editPortalMessage: vi.fn(),
    regeneratePortalMessage: vi.fn(),
    streamPortalCompletion: vi.fn(),
    AgentHarness: {
      UNSPECIFIED: 0,
      CLAUDE_CODE: 1,
      CODEX: 2,
      OPENCODE: 3,
      GROK: 4,
    },
    ChatMode: {
      UNSPECIFIED: 0,
      LLM: 1,
      AGENT: 2,
    },
  };
});

vi.mock("../../api/chat", () => chatApiMock);

vi.mock("../../api/brief", () => ({
  BriefConsumer: { UNSPECIFIED: 0 },
  BriefUseKind: { OPENED: 1, COPIED: 2 },
  listPortalBriefs: vi.fn().mockResolvedValue([]),
  getPortalBrief: vi.fn(),
  recordPortalBriefUse: vi.fn().mockResolvedValue(true),
}));

vi.mock("../search/EcosystemOmnibox", () => ({
  EcosystemOmnibox: () => <div data-testid={selectors.search.omnibox} />,
}));

const group = create(ChatGroupSchema, {
  id: "grp-1",
  name: "Core",
  color: "var(--color-primary)",
  sortOrder: 1,
});

const chat = create(ChatSchema, {
  id: "chat-1",
  title: "Operator thread",
  groupId: "grp-1",
  model: "openai/gpt-4.1-mini",
  mode: ChatMode.LLM,
  agentHarness: AgentHarness.CLAUDE_CODE,
  webSearchEnabled: true,
  activeLeafMessageId: "msg-1",
  createdAt: "2026-07-06T00:00:00Z",
  updatedAt: "2026-07-06T00:00:00Z",
});

const userMessage = create(MessageSchema, {
  id: "msg-1",
  chatId: "chat-1",
  role: MessageRole.USER,
  content: "Hello Portal",
  createdAt: "2026-07-06T00:00:00Z",
  updatedAt: "2026-07-06T00:00:00Z",
});

const assistantMessage = create(MessageSchema, {
  id: "msg-assistant",
  chatId: "chat-1",
  parentMessageId: "msg-1",
  siblingIndex: 0,
  role: MessageRole.ASSISTANT,
  content: "Assistant answer",
  createdAt: "2026-07-06T00:00:02Z",
  updatedAt: "2026-07-06T00:00:02Z",
});

const alternateAssistantMessage = create(MessageSchema, {
  id: "msg-alt",
  chatId: "chat-1",
  parentMessageId: "msg-1",
  siblingIndex: 1,
  role: MessageRole.ASSISTANT,
  content: "Alternate answer",
  createdAt: "2026-07-06T00:00:03Z",
  updatedAt: "2026-07-06T00:00:03Z",
});

const sentMessage = create(MessageSchema, {
  id: "msg-2",
  chatId: "chat-1",
  parentMessageId: "msg-1",
  role: MessageRole.USER,
  content: "Next turn",
  createdAt: "2026-07-06T00:00:01Z",
  updatedAt: "2026-07-06T00:00:01Z",
});

async function* streamPortalCompletion() {
  await Promise.resolve();
  yield create(CompletionEventSchema, {
    kind: CompletionEventKind.STATUS,
    text: "started",
  });
  yield create(CompletionEventSchema, {
    kind: CompletionEventKind.TOKEN,
    text: "done",
  });
  yield create(CompletionEventSchema, {
    kind: CompletionEventKind.DONE,
  });
}

describe("ChatWorkspace", () => {
  beforeEach(() => {
    chatApiMock.listPortalAgentAdmissions.mockResolvedValue({admissions:[],nextPageToken:""});
    vi.clearAllMocks();
    chatApiMock.listChats.mockResolvedValue({ chats: [chat], groups: [group] });
    chatApiMock.createPortalChat.mockResolvedValue(chat);
    chatApiMock.createPortalGroup.mockResolvedValue(group);
    chatApiMock.updatePortalGroupCollapsed.mockResolvedValue(group);
    chatApiMock.getMessageTree.mockResolvedValue({
      messages: [userMessage],
      activeLeafMessageId: userMessage.id,
    });
    chatApiMock.sendPortalMessage.mockResolvedValue(sentMessage);
    chatApiMock.editPortalMessage.mockResolvedValue(userMessage);
    chatApiMock.regeneratePortalMessage.mockResolvedValue(userMessage);
    chatApiMock.streamPortalCompletion.mockImplementation(streamPortalCompletion);
  });

  afterEach(() => {
    cleanup();
    delete window.desktopPresentation;
  });

  it("dictates once at the original selection with undo and no command dispatch", async () => {
    renderWithProviders(<DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider>);
    await screen.findByTestId(selectors.chat.message({ id: userMessage.id }));
    const input = screen.getByTestId<HTMLTextAreaElement>(selectors.chat.composerInput);
    fireEvent.change(input, { target: { value: "Keep old text." } });
    input.setSelectionRange(5, 8);
    const dictate = screen.getByLabelText(strings.chat.composer.voiceStart);
    fireEvent.click(dictate);
    act(() => { capture.final("Send message"); capture.final("Send message"); });
    expect(input.value).toBe("Keep Send message text.");
    expect(input.selectionStart).toBe(17);
    fireEvent.click(screen.getByText(strings.dictationDelivery.undo));
    expect(input.value).toBe("Keep old text.");
    expect([input.selectionStart, input.selectionEnd]).toEqual([5, 8]);
    fireEvent.click(dictate);
    fireEvent.change(input, { target: { value: "Keep this." } });
    act(() => capture.final("Wait."));
    expect(input.value).toBe("Keep this.");
    expect(screen.getByText("Wait.")).toBeInTheDocument();
    expect(chatApiMock.sendPortalMessage).not.toHaveBeenCalled();
  });

  it("routes a typed TV launch through the selected inventory identity without sending chat", async () => {
    const list = vi.spyOn(deviceApps, "listDevices").mockResolvedValue(create(ListDevicesResponseSchema, {
      devices: [{ id: "tv-id", name: "SmartTV 4K" }],
    }));
    const launch = vi.spyOn(deviceApps, "launchApp").mockResolvedValue(create(LaunchAppResponseSchema, {
      deviceId: "tv-id", package: "com.player", foregroundPackage: "com.player", status: "foreground_verified",
    }));
    try {
      const user = userEvent.setup();
      const account = { id: "user", realm: "local", token: "account", expires: Date.now() + 60000 };
      renderWithProviders(<DesktopSessionsProvider><ChatAccountProvider account={account}><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></ChatAccountProvider></DesktopSessionsProvider>);
      await screen.findByTestId(selectors.chat.message({ id: userMessage.id }));
      const input = screen.getByTestId(selectors.chat.composerInput);
      const submit = async (value: string) => {
        fireEvent.change(input, { target: { value } });
        await user.click(screen.getByTestId(selectors.chat.sendButton));
      };
      await submit("Open YouTube on Smart TV 4K");
      await screen.findByText(strings.chat.composer.deviceConfirmTyped);
      expect(launch).not.toHaveBeenCalled();
      await submit("Confirm app launch");
      await screen.findByText(strings.chat.composer.deviceOpened);
      expect(launch).toHaveBeenCalledWith({ device: "id:tv-id", app: "YouTube" }, expect.anything());
      expect(chatApiMock.sendPortalMessage).not.toHaveBeenCalled();
    } finally {
      list.mockRestore();
      launch.mockRestore();
    }
  });

  it("routes signed-in desktop confirmation and stop through the panel owner without sending chat", async () => {
    const ref = { ownerScenario: "device-control", surfaceId: "desktop", target: {
      ownerScenario: "vrooli-bridge", resourceId: "host", hostNodeId: "host",
    } };
    const list = vi.spyOn(surfaces, "listSurfaces").mockResolvedValue(create(ListResponseSchema, {
      surfaces: [{ ref, desktopSessionId: "2", displayLabel: "Office", kind: surfaces.SurfaceKind.DESKTOP }],
    }));
    const recover = vi.spyOn(desktopClient, "listAdmissions").mockResolvedValue(create(OwnerListAdmissionsResponseSchema));
    const open = vi.spyOn(desktopClient, "open").mockResolvedValue(create(OwnerOpenResponseSchema, {
      session: { surface: ref, sessionId: "lease", desktopSessionId: "2" }, control: true,
      expiresAt: { seconds: BigInt(Math.floor(Date.now() / 1000) + 120) },
    }));
    const stop = vi.spyOn(desktopClient, "stop").mockResolvedValue(create(StopResponseSchema));
    let store!: ReturnType<typeof useDesktopSession>["store"];
    function Session() {
      store = useDesktopSession().store;
      return <ChatWorkspace />;
    }
    try {
      const user = userEvent.setup();
      renderWithProviders(<DesktopSessionsProvider><AgentTasksProvider><Session /></AgentTasksProvider></DesktopSessionsProvider>);
      await screen.findByTestId(selectors.chat.message({ id: userMessage.id }));
      const input = screen.getByTestId(selectors.chat.composerInput);
      const submit = async (value: string) => {
        fireEvent.change(input, { target: { value } });
        await user.click(screen.getByTestId(selectors.chat.sendButton));
      };
      list.mockResolvedValueOnce(create(ListResponseSchema));
      await submit("Start desktop control");
      await screen.findByText(strings.chat.composer.desktopUnavailable);
      expect(input).toHaveValue("Start desktop control");
      await submit("Start desktop control");
      await screen.findByText(strings.chat.composer.desktopSignIn);
      expect(open).not.toHaveBeenCalled();
      await act(async () => {
        store.setAccount({ id: "owner", realm: "local", token: "account", email: "", refresh: "", expires: Date.now() + 120000 });
        await store.recover();
      });
      await submit("Start desktop control");
      await screen.findByText(strings.chat.composer.desktopConfirmTyped);
      expect(open).not.toHaveBeenCalled();
      await submit("Confirm desktop control");
      await screen.findByText(strings.chat.composer.desktopStop);
      expect(open).toHaveBeenCalledOnce();
      await submit("Stop desktop control");
      expect(stop).toHaveBeenCalledOnce();
      expect(chatApiMock.sendPortalMessage).not.toHaveBeenCalled();
    } finally {
      for (const spy of [list, recover, open, stop]) spy.mockRestore();
    }
  });

  it("keeps plain typed text local while a desktop editor is selected", async () => {
    const route = vi.fn().mockResolvedValue("applied");
    const selection = vi.spyOn(desktopCommands, "useDesktopCommands").mockReturnValue({
      focused: true, route, spokenTarget: undefined, cancelSpoken: vi.fn(),
    });
    try {
      const user = userEvent.setup();
      renderWithProviders(<DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider>);
      await screen.findByTestId(selectors.chat.message({ id: userMessage.id }));
      const input = screen.getByTestId(selectors.chat.composerInput);
      await user.type(input, "Draft for the editor");
      await user.click(screen.getByTestId(selectors.chat.sendButton));
      expect(input).toHaveValue("Draft for the editor");
      expect(route).not.toHaveBeenCalled();
      expect(chatApiMock.sendPortalMessage).not.toHaveBeenCalled();
      await user.clear(input);
      await user.type(input, "Dictate at start Draft for the editor");
      await user.click(screen.getByTestId(selectors.chat.sendButton));
      expect(route).toHaveBeenCalledWith("Dictate at start Draft for the editor", "typed");
      expect(chatApiMock.sendPortalMessage).not.toHaveBeenCalled();
    } finally {
      selection.mockRestore();
    }
  });

  it("saves local routing and uses it for the message and completion without web search", async () => {
    const user = userEvent.setup();
    chatApiMock.listChats.mockResolvedValue({ chats: [chat, { ...chat, id: "second", model: "gateway/cloud" }], groups: [group] });
    const providerError = "Local provider unavailable";
    chatApiMock.streamPortalCompletion.mockImplementationOnce(async function* () {
      yield await Promise.resolve(create(CompletionEventSchema, { kind: CompletionEventKind.ERROR, errorMessage: providerError }));
    });
    renderWithProviders(<DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider>);
    await screen.findByTestId(selectors.chat.message({ id: userMessage.id }));
    const model = screen.getByTestId(selectors.chat.modelSelect).closest("label")!.querySelector("select")!;
    fireEvent.change(model, { target: { value: "gateway/local" } });
    expect(chatApiMock.updatePortalChatModel).toHaveBeenCalledWith(chat.id, "gateway/local", undefined);
    await user.click(screen.getByTestId(selectors.chat.chat({ id: "second" })));
    expect(model.value).toBe("gateway/cloud");
    await user.click(screen.getByTestId(selectors.chat.chat({ id: chat.id })));
    expect(model.value).toBe("gateway/local");
    await user.type(screen.getByTestId(selectors.chat.composerInput), "Next turn");
    await user.click(screen.getByTestId(selectors.chat.sendButton));
    const expected = expect.objectContaining({ model: "gateway/local", webSearchEnabled: false });
    await waitFor(() => expect(chatApiMock.streamPortalCompletion).toHaveBeenCalledWith(expected, undefined));
    expect(chatApiMock.sendPortalMessage).toHaveBeenCalledWith(expected, undefined);
    await screen.findByText(providerError);
    expect(chatApiMock.streamPortalCompletion).toHaveBeenCalledOnce();
  });

  it("keeps the selected branch and unsent draft across companion views", async () => {
    const user = userEvent.setup();
    window.desktopPresentation = {
      get: () => Promise.resolve({ version: 1, mode: "expanded" }),
      set: mode => Promise.resolve({ version: 1, mode }),
    };
    chatApiMock.getMessageTree.mockResolvedValue({
      messages: [userMessage, assistantMessage, alternateAssistantMessage],
      activeLeafMessageId: assistantMessage.id,
    });
    renderWithProviders(<CompanionPresentation><CompanionToolbar /><DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider></CompanionPresentation>);
    await screen.findByTestId(selectors.chat.message({ id: "msg-assistant" }));
    await user.click(screen.getByTestId(selectors.chat.branchNext));
    const branch = await screen.findByTestId(selectors.chat.message({ id: "msg-alt" }));
    const input = screen.getByTestId(selectors.chat.composerInput);
    await user.type(input, "Preserve this draft");
    const treeReads = chatApiMock.getMessageTree.mock.calls.length;
    for (const mode of ["palette", "pill", "expanded"]) {
      fireEvent.change(screen.getByLabelText(strings.companion.presentation, { selector: "select" }), { target: { value: mode } });
      await waitFor(() => expect(screen.getByLabelText(strings.companion.presentation)).toHaveValue(mode));
      expect(screen.getByTestId(selectors.chat.composerInput)).toBe(input);
      expect(input).toHaveValue("Preserve this draft");
      expect(screen.getByTestId(selectors.chat.message({ id: "msg-alt" }))).toBe(branch);
      expect(chatApiMock.getMessageTree).toHaveBeenCalledTimes(treeReads);
    }
    expect(chatApiMock.sendPortalMessage).not.toHaveBeenCalled();
  });

  it("renders grouped chats and the active message tree", async () => {
    renderWithProviders(<DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider>);

    await waitFor(() => {
      expect(screen.getByTestId(selectors.chat.chat({ id: "chat-1" }))).toBeInTheDocument();
    });
    expect(screen.getByTestId(selectors.chat.group({ id: "grp-1" }))).toBeInTheDocument();
    expect(await screen.findByTestId(selectors.chat.message({ id: "msg-1" }))).toBeInTheDocument();
    expect(screen.getByTestId(selectors.chat.composer)).toBeInTheDocument();
  });

  it("registers Stop during message admission and never starts completion after cancellation", async () => {
    window.desktopPresentation = { get: () => Promise.resolve({ version: 1, mode: "expanded" }), set: mode => Promise.resolve({ version: 1, mode }) };
    let resolveMessage!: (message: typeof sentMessage) => void;
    chatApiMock.sendPortalMessage.mockImplementation(() => new Promise(resolve => { resolveMessage = resolve; }));
    const user = userEvent.setup();
    renderWithProviders(<CompanionPresentation><CompanionToolbar /><DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider></CompanionPresentation>);
    const input = await screen.findByTestId(selectors.chat.composerInput);
    await user.type(input, "Cancel before generation");
    await user.click(screen.getByTestId(selectors.chat.sendButton));
    await waitFor(() => expect(chatApiMock.sendPortalMessage).toHaveBeenCalledOnce());
    await user.click(await screen.findByText(strings.companion.stopChat));
    expect(chatApiMock.sendPortalMessage.mock.calls[0]?.[0]?.signal.aborted).toBe(true);
    act(() => { resolveMessage(sentMessage); });
    await waitFor(() => expect(screen.queryByTestId(selectors.chat.stopButton)).not.toBeInTheDocument());
    expect(chatApiMock.streamPortalCompletion).not.toHaveBeenCalled();
  });

  it("keeps LLM generation and Stop independent of unresolved agent work", async () => {
    chatApiMock.listPortalAgentAdmissions.mockResolvedValue({
      admissions: [{ chatId: "other", messageId: "pending" }], nextPageToken: "",
    });
    chatApiMock.getPortalAgentRun.mockRejectedValue(new Error("Unavailable"));
    const token = "Generating";
    chatApiMock.streamPortalCompletion.mockImplementation(async function* ({ signal }: { signal: AbortSignal }) {
      yield create(CompletionEventSchema, { kind: CompletionEventKind.TOKEN, text: token });
      await new Promise<void>(resolve => signal.addEventListener("abort", () => resolve(), { once: true }));
    });
    const user = userEvent.setup();
    renderWithProviders(<DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider>);
    await user.type(await screen.findByTestId(selectors.chat.composerInput), "LLM request");
    await waitFor(() => expect(chatApiMock.getPortalAgentRun).toHaveBeenCalledOnce());
    await user.click(screen.getByTestId(selectors.chat.sendButton));
    await screen.findByText(token);
    await user.click(screen.getByTestId(selectors.chat.stopButton));
    await screen.findByTestId(selectors.chat.sendButton);
    expect(chatApiMock.streamPortalCompletion.mock.calls[0]?.[0].signal.aborted).toBe(true);
    expect(chatApiMock.stopPortalAgentRun).not.toHaveBeenCalled();
    expect(chatApiMock.getPortalAgentRun).toHaveBeenCalledOnce();
  });

  it("keeps Agent mode blocked while owner status is unknown", async () => {
    chatApiMock.listChats.mockResolvedValue({ chats: [{ ...chat, mode: ChatMode.AGENT }], groups: [group] });
    chatApiMock.listPortalAgentAdmissions.mockResolvedValue({
      admissions: [{ chatId: "other", messageId: "pending" }], nextPageToken: "",
    });
    chatApiMock.getPortalAgentRun.mockRejectedValue(new Error("Unavailable"));
    renderWithProviders(<DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider>);
    await screen.findByTestId(selectors.chat.stopButton);
    expect(screen.getByTestId(selectors.chat.stopButton)).toHaveTextContent(strings.companion.checkStatus);
    expect(screen.queryByTestId(selectors.chat.sendButton)).toBeNull();
  });

  it("allows the active task to be stopped from the keyboard", async () => { // UI-08
    window.desktopPresentation = { get: () => Promise.resolve({ version: 1, mode: "expanded" }), set: mode => Promise.resolve({ version: 1, mode }) };
    const user = userEvent.setup();
    chatApiMock.streamPortalCompletion.mockImplementation(async function* (input: { signal: AbortSignal }) {
      yield create(CompletionEventSchema, { kind: CompletionEventKind.AGENT_ACTIVITY, text: "Running fixture" });
      await new Promise<void>(resolve => { if (input.signal.aborted) resolve(); else input.signal.addEventListener("abort", () => resolve(), { once: true }); });
    });
    renderWithProviders(<CompanionPresentation><CompanionToolbar /><DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider></CompanionPresentation>);
    const input = await screen.findByTestId(selectors.chat.composerInput);
    await user.type(input, "Keyboard stop");
    await user.click(screen.getByTestId(selectors.chat.sendButton));
    const stop = await screen.findByTestId(selectors.chat.stopButton);
    stop.focus();
    await user.keyboard("{Enter}");
    await waitFor(() => expect(screen.queryByTestId(selectors.chat.stopButton)).not.toBeInTheDocument());
  });

  it("does not start generation when stopped during the admitted message tree refresh", async () => {
    const tree = { messages: [userMessage], activeLeafMessageId: userMessage.id };
    let resolveTree!: (value: typeof tree) => void;
    chatApiMock.getMessageTree.mockResolvedValueOnce(tree).mockImplementationOnce(() => new Promise(resolve => { resolveTree = resolve; }));
    const user = userEvent.setup();
    renderWithProviders(<DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider>);
    await user.type(await screen.findByTestId(selectors.chat.composerInput), "Stop during refresh");
    await user.click(screen.getByTestId(selectors.chat.sendButton));
    await waitFor(() => expect(chatApiMock.getMessageTree).toHaveBeenCalledTimes(2));
    await user.click(await screen.findByTestId(selectors.chat.stopButton));
    act(() => { resolveTree(tree); });
    await waitFor(() => expect(screen.queryByTestId(selectors.chat.stopButton)).not.toBeInTheDocument());
    expect(chatApiMock.streamPortalCompletion).not.toHaveBeenCalled();
  });

  it("retains an uncertain agent task through pill mode and checks status without repeating Stop", async () => {
    window.desktopPresentation = { get: () => Promise.resolve({version:1,mode:"expanded"}), set: mode => Promise.resolve({version:1,mode}) };
    chatApiMock.stopPortalAgentRun.mockRejectedValueOnce(new Error("lost reply"));
    chatApiMock.getPortalAgentRun.mockResolvedValue({runId:"owned-run",status:"cancelled",terminal:true});
    chatApiMock.streamPortalCompletion.mockImplementation(async function* (input: {signal:AbortSignal}) {
      yield create(CompletionEventSchema,{kind:CompletionEventKind.AGENT_ACTIVITY,text:"Running fixture"});
      await new Promise<void>(resolve => { if(input.signal.aborted)resolve();else input.signal.addEventListener("abort",()=>resolve(),{once:true}); });
    });
    const user=userEvent.setup();
    const {container}=renderWithProviders(<CompanionPresentation><CompanionToolbar /><DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider></CompanionPresentation>);
    await user.type(await screen.findByTestId(selectors.chat.composerInput),"Run fixture");
    const mode = screen.getByTestId(selectors.chat.modeSelect).closest("label")!.querySelector("select")!;
    fireEvent.change(mode, { target: { value: String(ChatMode.AGENT) } });
    await user.click(screen.getByTestId(selectors.chat.sendButton));
    await waitFor(()=>expect(chatApiMock.streamPortalCompletion).toHaveBeenCalledOnce());
    await user.click(screen.getByTestId(selectors.chat.stopButton));
    await waitFor(()=>expect(screen.getByTestId(selectors.chat.stopButton)).toHaveTextContent(strings.companion.checkStatus));
    fireEvent.change(screen.getByLabelText(strings.companion.presentation, { selector: "select" }), { target: { value: "pill" } });
    const toolbar=container.querySelector<HTMLElement>(".companion-toolbar");
    if (!toolbar) throw new Error("expected companion toolbar");
    await user.click(within(toolbar).getByRole("button",{name:strings.companion.checkStatus}));
    await waitFor(()=>expect(screen.queryByTestId(selectors.chat.stopButton)).not.toBeInTheDocument());
    expect(chatApiMock.stopPortalAgentRun).toHaveBeenCalledTimes(1);
    expect(chatApiMock.stopPortalAgentRun).toHaveBeenCalledWith("chat-1",sentMessage.id);
    expect(chatApiMock.getPortalAgentRun).toHaveBeenCalledWith("chat-1",sentMessage.id);
  });

  it("sends a message and consumes streamed completion events", async () => {
    renderWithProviders(<DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider>);

    await waitFor(() => {
      expect(screen.getByTestId(selectors.chat.composerInput)).toBeInTheDocument();
    });
    expect(screen.getByTestId(selectors.chat.sendButton)).toHaveAttribute("type", "submit");
    fireEvent.change(screen.getByTestId(selectors.chat.composerInput), { target: { value: "Next turn" } });
    fireEvent.change(screen.getByTestId(selectors.chat.skillInput), { target: { value: "skill-one, skill-two" } });
    fireEvent.submit(screen.getByTestId(selectors.chat.composer));

    await waitFor(() => {
      expect(chatApiMock.sendPortalMessage).toHaveBeenCalledWith(
        expect.objectContaining({
          chatId: "chat-1",
          content: "Next turn",
          selectedSkillIds: ["skill-one", "skill-two"],
        }),
        undefined,
      );
    });
    expect(chatApiMock.streamPortalCompletion).toHaveBeenCalledWith(
      expect.objectContaining({
        chatId: "chat-1",
        fromMessageId: "msg-2",
      }),
      undefined,
    );
  });

  it("creates chats, agent chats, groups, and toggles group collapse", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider>);

    await screen.findByTestId(selectors.chat.chat({ id: "chat-1" }));
    await user.click(screen.getByTestId(selectors.chat.newChatButton));
    await user.click(screen.getByTestId(selectors.chat.newAgentChatButton));
    await user.click(screen.getByTestId(selectors.chat.newGroupButton));
    const groupButtons = within(screen.getByTestId(selectors.chat.group({ id: "grp-1" }))).getAllByRole("button");
    const groupHeader = groupButtons[0];
    if (!groupHeader) {
      throw new Error("expected group header button");
    }
    await user.click(groupHeader);

    expect(chatApiMock.createPortalChat).toHaveBeenNthCalledWith(
      1,
      expect.objectContaining({ mode: ChatMode.LLM }),
      undefined,
    );
    expect(chatApiMock.createPortalChat).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({ mode: ChatMode.AGENT }),
      undefined,
    );
    expect(chatApiMock.createPortalGroup).toHaveBeenCalledWith(expect.any(String), "var(--color-success)", undefined);
    expect(chatApiMock.updatePortalGroupCollapsed).toHaveBeenCalledWith("grp-1", true, undefined);
  });

  it("edits user messages and regenerates assistant branches", async () => {
    const user = userEvent.setup();
    const scroll = vi.spyOn(window, "scrollTo").mockImplementation(() => {});
    chatApiMock.getMessageTree.mockResolvedValue({
      messages: [userMessage, assistantMessage, alternateAssistantMessage],
      activeLeafMessageId: assistantMessage.id,
    });
    renderWithProviders(<DesktopSessionsProvider><AgentTasksProvider><ChatWorkspace /></AgentTasksProvider></DesktopSessionsProvider>);

    await screen.findByTestId(selectors.chat.message({ id: "msg-assistant" }));
    await user.click(screen.getByTestId(selectors.chat.editButton));
    const edit = await screen.findByDisplayValue(userMessage.content);
    fireEvent.change(edit, { target: { value: "Edited text" } });
    await user.click(screen.getByLabelText(strings.chat.composer.saveEdit));
    await user.click(screen.getByTestId(selectors.chat.regenerateButton));
    await user.click(screen.getByTestId(selectors.chat.branchNext));

    scroll.mockRestore();
    expect(chatApiMock.editPortalMessage).toHaveBeenCalledWith("msg-1", "Edited text", undefined);
    expect(chatApiMock.regeneratePortalMessage).toHaveBeenCalledWith("msg-assistant", "openai/gpt-4.1-mini", undefined);
    expect(await screen.findByTestId(selectors.chat.message({ id: "msg-alt" }))).toBeInTheDocument();
  });
});
