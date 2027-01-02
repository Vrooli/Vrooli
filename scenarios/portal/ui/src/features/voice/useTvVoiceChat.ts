import { useCallback, useEffect, useRef, useState } from "react";
import {
  ChatMode,
  createPortalChat,
  getMessageTree,
  listChats,
  sendPortalMessage,
  streamPortalCompletion,
  type Message,
} from "../../api/chat";
import { CompletionEventKind } from "@vrooli/proto-types/portal/v1/message/message_pb";
import { useChatAccess } from "../chat/ChatAccount";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { errorMessage } from "../../lib/errorMessage";

import { defaultModel, supportsWebSearch } from "../chat/chatModels";
import { applicationRequest } from "./openApplication";

declare global {
  interface Window {
    portalOpenTvApp?: (key: string) => void;
  }
}


export interface TvVoiceChat {
  chatId: string;
  messages: Message[];
  streamText: string;
  loading: boolean;
  sending: boolean;
  error: string;
  sendMessage: (text: string) => Promise<void>;
  newChat: () => void;
}

/**
 * Small, focused Portal conversation client for the TV overlay. It reuses the
 * same Portal chat RPCs and account access as ChatWorkspace; the full workspace
 * remains the place for branching, groups, briefs and agent-run management.
 */
export function useTvVoiceChat(): TvVoiceChat {
  const access = useChatAccess();
  const { t } = useTranslation();
  const [chatId, setChatId] = useState("");
  const [messages, setMessages] = useState<Message[]>([]);
  const [leafId, setLeafId] = useState("");
  const [streamText, setStreamText] = useState("");
  const [loading, setLoading] = useState(true);
  const [sending, setSending] = useState(false);
  const [error, setError] = useState("");
  const [chatMode, setChatMode] = useState<ChatMode>(ChatMode.LLM);
  const [model, setModel] = useState(defaultModel);
  const abortRef = useRef<AbortController | null>(null);
  const [searchRequested, setSearchRequested] = useState(false);
  const webSearchEnabled = searchRequested && supportsWebSearch(model);
  const chatIdRef = useRef(chatId);
  chatIdRef.current = chatId;
  const leafIdRef = useRef(leafId);
  leafIdRef.current = leafId;
  const sendingRef = useRef(sending);
  sendingRef.current = sending;

  const applyTree = useCallback((next: { messages: Message[]; activeLeafMessageId: string }) => {
    setMessages(next.messages);
    const activeLeaf = next.activeLeafMessageId || next.messages.at(-1)?.id || "";
    setLeafId(activeLeaf);
    leafIdRef.current = activeLeaf;
  }, []);

  useEffect(() => {
    let canceled = false;
    const controller = new AbortController();
    setLoading(true);
    void listChats(access)
      .then((response) => {
        if (canceled) return;
        const latest = response.chats.at(0);
        if (!latest) {
          setSearchRequested(false);
          setModel(defaultModel);
          setChatMode(ChatMode.LLM);
          setChatId("");
          setMessages([]);
          setLeafId("");
          leafIdRef.current = "";
          return;
        }
        setChatId(latest.id);
        chatIdRef.current = latest.id;
        setChatMode(latest.mode === ChatMode.AGENT ? ChatMode.AGENT : ChatMode.LLM);
        setSearchRequested(latest.webSearchEnabled);
        setModel(latest.model || defaultModel);
        return getMessageTree(latest.id, access).then((tree) => {
          if (!canceled) applyTree(tree);
        });
      })
      .catch((cause: unknown) => {
        if (!canceled && !controller.signal.aborted) setError(errorMessage(cause, t));
      })
      .finally(() => {
        if (!canceled) setLoading(false);
      });
    return () => {
      canceled = true;
      controller.abort();
    };
  }, [access, applyTree, t]);

  const newChat = useCallback(() => {
    abortRef.current?.abort();
    abortRef.current = null;
    setChatId("");
    chatIdRef.current = "";
    setMessages([]);
    setLeafId("");
    leafIdRef.current = "";
    setStreamText("");
    setError("");
    setSending(false);
    setChatMode(ChatMode.LLM);
    setSearchRequested(false);
    setModel(defaultModel);
  }, []);

  const sendMessage = useCallback(async (raw: string) => {
    const content = raw.trim();
    if (!content || loading || sendingRef.current) return;
    const controller = new AbortController();
    abortRef.current = controller;
    sendingRef.current = true;
    setSending(true);
    setError("");
    setStreamText("");
    try {
      const key = applicationRequest(content);
      if (key && window.portalOpenTvApp) {
        window.portalOpenTvApp(key);
        return;
      }
      let targetChatId = chatIdRef.current;
      if (!targetChatId) {
        const created = await createPortalChat({
          title: t(strings.tvVoice.chatTitle),
          mode: chatMode,
          model,
          webSearchEnabled,
        }, access);
        if (controller.signal.aborted) return;
        targetChatId = created.id;
        setChatId(targetChatId);
        chatIdRef.current = targetChatId;
        setMessages([]);
        setLeafId("");
        leafIdRef.current = "";
      }
      const userMessage = await sendPortalMessage({
        chatId: targetChatId,
        parentMessageId: leafIdRef.current,
        content,
        model,
        webSearchEnabled,
        selectedSkillIds: [],
        contextDocumentIds: [],
        signal: controller.signal,
      }, access);
      controller.signal.throwIfAborted();
      // Show the accepted user turn immediately; one final tree refresh after
      // the completion stream reconciles canonical server ordering/persistence.
      setMessages(previous => [...previous, userMessage]);
      setLeafId(userMessage.id);
      leafIdRef.current = userMessage.id;

      let assistantText = "";
      for await (const event of streamPortalCompletion({
        chatId: targetChatId,
        fromMessageId: userMessage.id,
        model,
        webSearchEnabled,
        selectedSkillIds: [],
        mode: chatMode,
        signal: controller.signal,
      }, access)) {
        if (event.kind === CompletionEventKind.TOKEN) {
          assistantText += event.text;
          setStreamText(assistantText);
        } else if (event.kind === CompletionEventKind.ERROR) {
          setError(event.errorMessage || event.errorCode || t(strings.tvVoice.completionFailed));
        }
      }
      const afterStream = await getMessageTree(targetChatId, access);
      if (abortRef.current === controller) applyTree(afterStream);
    } catch (cause: unknown) {
      if (!controller.signal.aborted && !(cause instanceof DOMException && cause.name === "AbortError")) {
        setError(errorMessage(cause, t));
      }
    } finally {
      if (abortRef.current === controller) {
        abortRef.current = null;
        sendingRef.current = false;
        setSending(false);
        setStreamText("");
      }
    }
  }, [access, applyTree, chatMode, loading, model, t, webSearchEnabled]);

  useEffect(() => {
    newChat();
    return () => { abortRef.current?.abort(); };
  }, [access?.actor, newChat]);

  return { chatId, messages, streamText, loading, sending, error, sendMessage, newChat };
}
