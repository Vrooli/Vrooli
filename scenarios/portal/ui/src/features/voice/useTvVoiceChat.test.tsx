import { create } from "@bufbuild/protobuf";
import { act, renderHook, waitFor } from "@testing-library/react";
import {
  ChatSchema,
} from "@vrooli/proto-types/portal/v1/chat/chat_pb";
import {
  CompletionEventKind,
  CompletionEventSchema,
  MessageRole,
  MessageSchema,
} from "@vrooli/proto-types/portal/v1/message/message_pb";
import { ChatMode } from "@vrooli/proto-types/portal/v1/shared/common_pb";
import { beforeEach, describe, expect, it, vi } from "vitest";

const chatApi = vi.hoisted(() => ({
  listChats: vi.fn(),
  createPortalChat: vi.fn(),
  getMessageTree: vi.fn(),
  sendPortalMessage: vi.fn(),
  streamPortalCompletion: vi.fn(),
}));

vi.mock("../../api/chat", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../api/chat")>();
  return { ...actual, ...chatApi };
});

import { useTvVoiceChat } from "./useTvVoiceChat";

const chat = create(ChatSchema, {
  id: "chat-1",
  title: "TV voice",
  model: "openai/gpt-4.1-mini",
  mode: ChatMode.LLM,
  webSearchEnabled: true,
  activeLeafMessageId: "msg-1",
  createdAt: "2026-12-14T00:00:00Z",
  updatedAt: "2026-12-14T00:00:00Z",
});

const userMessage = create(MessageSchema, {
  id: "msg-1",
  chatId: "chat-1",
  role: MessageRole.USER,
  content: "What's worth watching?",
  createdAt: "2026-12-14T00:00:00Z",
  updatedAt: "2026-12-14T00:00:00Z",
});

const sentMessage = create(MessageSchema, {
  id: "msg-2",
  chatId: "chat-1",
  parentMessageId: "msg-1",
  role: MessageRole.USER,
  content: "Something cozy",
  createdAt: "2026-12-14T00:00:01Z",
  updatedAt: "2026-12-14T00:00:01Z",
});

const assistantMessage = create(MessageSchema, {
  id: "msg-3",
  chatId: "chat-1",
  parentMessageId: "msg-2",
  siblingIndex: 0,
  role: MessageRole.ASSISTANT,
  content: "Try Past Lives.",
  createdAt: "2026-12-14T00:00:02Z",
  updatedAt: "2026-12-14T00:00:02Z",
});

async function* completion() {
  await Promise.resolve();
  yield create(CompletionEventSchema, { kind: CompletionEventKind.TOKEN, text: "Try Past Lives." });
  yield create(CompletionEventSchema, { kind: CompletionEventKind.DONE });
}

describe("useTvVoiceChat", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    chatApi.listChats.mockResolvedValue({ chats: [chat], groups: [] });
    chatApi.getMessageTree
      .mockResolvedValueOnce({ messages: [userMessage], activeLeafMessageId: "msg-1" })
      .mockResolvedValueOnce({ messages: [userMessage, sentMessage, assistantMessage], activeLeafMessageId: "msg-3" });
    chatApi.sendPortalMessage.mockResolvedValue(sentMessage);
    chatApi.streamPortalCompletion.mockImplementation(completion);
  });

  it.each(["Open Web Console.", "launch web-console"])("routes %s to the TV launcher without a chat turn", async command => {
    const launch = vi.fn();
    window.portalOpenTvApp = launch;
    try {
      const { result } = renderHook(() => useTvVoiceChat());
      await waitFor(() => expect(result.current.loading).toBe(false));
      await act(async () => { await result.current.sendMessage(command); });
      expect(launch).toHaveBeenCalledWith("webconsole");
      expect(chatApi.sendPortalMessage).not.toHaveBeenCalled();
    } finally {
      delete window.portalOpenTvApp;
    }
  });

  it.each([false, true])("respects saved web search setting %s for an OpenRouter chat", async webSearchEnabled => {
    chatApi.listChats.mockResolvedValue({ chats: [{ ...chat, webSearchEnabled }], groups: [] });
    const { result } = renderHook(() => useTvVoiceChat());
    await waitFor(() => expect(result.current.loading).toBe(false));
    await act(async () => { await result.current.sendMessage("Something cozy"); });
    expect(chatApi.streamPortalCompletion).toHaveBeenCalledWith(expect.objectContaining({ webSearchEnabled }), undefined);
  });

  it("starts a fresh TV chat locally without search", async () => {
    chatApi.createPortalChat.mockResolvedValue({ id: "new" });
    const { result } = renderHook(() => useTvVoiceChat());
    await waitFor(() => expect(result.current.loading).toBe(false));
    act(() => result.current.newChat());
    await act(async () => { await result.current.sendMessage("Something cozy"); });
    const expected = expect.objectContaining({ model: "gateway/local", webSearchEnabled: false });
    expect(chatApi.createPortalChat).toHaveBeenCalledWith(expected, undefined);
    expect(chatApi.streamPortalCompletion).toHaveBeenCalledWith(expected, undefined);
  });

  it.each(["gateway/local", "gateway/auto", "gateway/cloud"])("resumes %s for TV voice", async model => {
    chatApi.listChats.mockResolvedValue({ chats: [{ ...chat, model }], groups: [] });
    const { result } = renderHook(() => useTvVoiceChat());
    await waitFor(() => expect(result.current.loading).toBe(false));
    await act(async () => { await result.current.sendMessage("Something cozy"); });
    const expected = expect.objectContaining({ model, webSearchEnabled: false });
    expect(chatApi.sendPortalMessage).toHaveBeenCalledWith(expected, undefined);
    expect(chatApi.streamPortalCompletion).toHaveBeenCalledWith(expected, undefined);
  });

  it("loads the latest Portal chat, sends one turn, and exposes the persisted reply", async () => {
    const { result } = renderHook(() => useTvVoiceChat());
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.messages.map((message) => message.id)).toEqual(["msg-1"]);

    await act(async () => { await result.current.sendMessage("  Something cozy  "); });
    await waitFor(() => expect(result.current.sending).toBe(false));

    expect(chatApi.sendPortalMessage).toHaveBeenCalledWith(expect.objectContaining({
      chatId: "chat-1",
      parentMessageId: "msg-1",
      content: "Something cozy",
    }), undefined);
    expect(chatApi.streamPortalCompletion).toHaveBeenCalledWith(expect.objectContaining({
      chatId: "chat-1",
      fromMessageId: "msg-2",
      mode: ChatMode.LLM,
    }), undefined);
    expect(result.current.messages.map((message) => message.id)).toEqual(["msg-1", "msg-2", "msg-3"]);
    expect(chatApi.getMessageTree).toHaveBeenCalledTimes(2);
    expect(result.current.error).toBe("");

    act(() => { result.current.newChat(); });
    expect(result.current.messages).toEqual([]);
    expect(result.current.chatId).toBe("");
  });
});
