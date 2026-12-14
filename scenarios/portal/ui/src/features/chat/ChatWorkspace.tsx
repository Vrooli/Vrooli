import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { useChatAccess } from "./ChatAccount";
import { useContextRetention } from "../companion/ContextRetention";
import { useAgentTask } from "./useAgentTask";
import { useCompanionStop } from "../companion/CompanionPresentation";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Bot,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  FolderPlus,
  GitBranch,
  Pencil,
  Play,
  Plus,
  RefreshCcw,
  Send,
  Square,
  User,
} from "lucide-react";
import { CompletionEventKind, MessageRole } from "@vrooli/proto-types/portal/v1/message/message_pb";

import {
  ChatMode,
  createPortalChat,
  createPortalGroup,
  editPortalMessage,
  getMessageTree,
  listChats,
  regeneratePortalMessage,
  sendPortalMessage,
  streamPortalCompletion,
  updatePortalGroupCollapsed,
  type Chat,
  type ChatGroup,
  type Message,
} from "../../api/chat";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Form as RclForm } from "@vrooli/react-component-library/Form/1";
import { createFormStore, useFormStore } from "@vrooli/react-component-library/FormStore/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/1";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";
import { cn } from "../../lib/utils";
import { EcosystemOmnibox } from "../search/EcosystemOmnibox";
import { VoiceComposerButton } from "./VoiceComposerButton";
import { MessageSpeechButton } from "./MessageSpeechButton";
import { portalLearningSensor } from "../../lib/learningSensors";
import { BriefInspector, BriefMessage } from "../brief/BriefInspector";

const defaultModel = "openai/gpt-4.1-mini";
const fallbackGroupId = "__ungrouped__";
const groupColors = [
  "var(--color-primary)",
  "var(--color-success)",
  "var(--color-warning)",
  "var(--color-info)",
] as const;

interface BranchInfo {
  index: number;
  total: number;
}

function parseSkillIds(raw: string): string[] {
  return raw
    .split(",")
    .map((part) => part.trim())
    .filter((part) => part.length > 0);
}

function lastMessageId(messages: Message[]): string {
  const sorted = [...messages].sort((a, b) => a.createdAt.localeCompare(b.createdAt));
  return sorted.at(-1)?.id ?? "";
}

function roleLabelKey(role: MessageRole) {
  if (role === MessageRole.USER) {
    return strings.chat.message.roleUser;
  }
  if (role === MessageRole.AGENT) {
    return strings.chat.message.roleAgent;
  }
  return strings.chat.message.roleAssistant;
}

function roleIcon(role: MessageRole) {
  if (role === MessageRole.USER) {
    return <User aria-hidden className="h-4 w-4" />;
  }
  return <Bot aria-hidden className="h-4 w-4" />;
}

function renderMarkdownLite(content: string) {
  const blocks = content.split(/\n{2,}/);
  return blocks.map((block, index) => {
    const trimmed = block.trim();
    if (trimmed.startsWith("```") && trimmed.endsWith("```")) {
      return (
        <pre
          key={`${index}-${trimmed.length}`}
          className="overflow-x-auto rounded-control bg-app-background px-3 py-2 text-xs text-app-foreground"
        >
          <code>{trimmed.replace(/^```[a-zA-Z0-9_-]*\n?/, "").replace(/```$/, "")}</code>
        </pre>
      );
    }
    return (
      <p key={`${index}-${trimmed.length}`} className="whitespace-pre-wrap leading-relaxed">
        {trimmed}
      </p>
    );
  });
}

function branchInfoFor(message: Message, messages: Message[]): BranchInfo {
  const siblings = messages
    .filter((candidate) => candidate.parentMessageId === message.parentMessageId)
    .sort((a, b) => a.siblingIndex - b.siblingIndex);
  const index = Math.max(0, siblings.findIndex((candidate) => candidate.id === message.id));
  return { index, total: siblings.length };
}

function branchSiblingId(message: Message, messages: Message[], offset: number): string {
  const siblings = messages
    .filter((candidate) => candidate.parentMessageId === message.parentMessageId)
    .sort((a, b) => a.siblingIndex - b.siblingIndex);
  const index = siblings.findIndex((candidate) => candidate.id === message.id);
  return siblings.at(index + offset)?.id ?? message.id;
}

export function ChatWorkspace(){const access=useChatAccess();return <ChatWorkspaceBody key={access?.actor??"legacy"}/>;}
function ChatWorkspaceBody() {
  const access=useChatAccess();
  const contextRetention=useContextRetention();
  const contextMarkerActor=contextRetention?.state?.marker?.actor;
  const attachedContextDocumentId=access?.account&&contextMarkerActor&&JSON.stringify([contextMarkerActor.realm,contextMarkerActor.id])===access.actor
    ? contextRetention.state?.attachedDocumentId : undefined;
  const { t } = useTranslation();
  const composerStore = useMemo(() => createFormStore({ initialValues: { draft: "", skillDraft: "" } }), []);
  const draftField = useFormStore(composerStore, "draft");
  const skillField = useFormStore(composerStore, "skillDraft");
  const appendVoiceTranscript = useCallback((text: string) => {
    const current = composerStore.getField("draft").value;
    composerStore.setValue("draft", current.trim().length > 0 ? `${current.trim()} ${text}` : text);
  }, [composerStore]);
  const [chats, setChats] = useState<Chat[]>([]);
  const [groups, setGroups] = useState<ChatGroup[]>([]);
  const [selectedChatId, setSelectedChatId] = useState("");
  const [messages, setMessages] = useState<Message[]>([]);
  const [activeLeafMessageId, setActiveLeafMessageId] = useState("");
  const [model, setModel] = useState(defaultModel);
  const [mode, setMode] = useState<ChatMode>(ChatMode.LLM);
  const [webSearchEnabled, setWebSearchEnabled] = useState(true);
  const [streamText, setStreamText] = useState("");
  const [activityText, setActivityText] = useState("");
  const [loading, setLoading] = useState(false);
  const [streaming, setStreaming] = useState(false);
  const [error, setError] = useState("");
  const [messageToEdit, setMessageToEdit] = useState<Message | null>(null);
  const [editDraft, setEditDraft] = useState("");
  const abortRef = useRef<AbortController | null>(null);
  const { recovering: agentRecovering, recoveryFailed: agentRecoveryFailed, recover: recoverAgents, task: agentTask, current: agentCurrent, uncertain: agentUncertain, busy: agentBusy, begin: beginAgent, inspect: inspectAgent, stop: stopAgent } = useAgentTask();

  const agentStreamStarted = useRef(false);
  useEffect(() => () => { abortRef.current?.abort(); }, []);
  useEffect(() => {
    if (agentStreamStarted.current && !agentTask) abortRef.current?.abort();
  }, [agentTask]);

  const selectedChat = useMemo(
    () => chats.find((chat) => chat.id === selectedChatId),
    [chats, selectedChatId],
  );

  const groupedChats = useMemo(() => {
    const knownGroups = [...groups].sort((a, b) => a.sortOrder - b.sortOrder);
    const buckets = knownGroups.map((group) => ({
      id: group.id,
      name: group.name,
      color: group.color,
      collapsed: group.collapsed,
      chats: chats.filter((chat) => chat.groupId === group.id),
    }));
    const ungrouped = chats.filter((chat) => !chat.groupId);
    return [
      ...buckets,
      {
        id: fallbackGroupId,
        name: t(strings.chat.sidebar.ungrouped),
        color: "var(--color-muted-foreground)",
        collapsed: false,
        chats: ungrouped,
      },
    ].filter((group) => group.chats.length > 0 || group.id !== fallbackGroupId);
  }, [chats, groups, t]);

  const activeMessages = useMemo(() => {
    if (!activeLeafMessageId) {
      return [...messages].sort((a, b) => a.createdAt.localeCompare(b.createdAt));
    }
    const byId = new Map(messages.map((message) => [message.id, message]));
    const path: Message[] = [];
    let current = byId.get(activeLeafMessageId);
    while (current) {
      path.push(current);
      current = current.parentMessageId ? byId.get(current.parentMessageId) : undefined;
    }
    return path.reverse();
  }, [activeLeafMessageId, messages]);

  const refreshChats = useCallback(async () => {
    const response = await listChats(access);
    setChats(response.chats);
    setGroups(response.groups);
    setSelectedChatId((current) => current || response.chats.at(0)?.id || "");
  }, [access]);

  const refreshTree = useCallback(async (chatId: string) => {
    if (!chatId) {
      setMessages([]);
      setActiveLeafMessageId("");
      return;
    }
    const response = await getMessageTree(chatId,access);
    setMessages(response.messages);
    setActiveLeafMessageId(response.activeLeafMessageId || lastMessageId(response.messages));
  }, [access]);

  useEffect(() => {
    let canceled = false;
    setLoading(true);
    void refreshChats()
      .catch((err: unknown) => {
        if (!canceled) {
          setError(errorMessage(err, t));
        }
      })
      .finally(() => {
        if (!canceled) {
          setLoading(false);
        }
      });
    return () => {
      canceled = true;
    };
  }, [access, refreshChats, t]);

  useEffect(() => {
    let canceled = false;
    if (!selectedChatId) {
      setMessages([]);
      setActiveLeafMessageId("");
      return;
    }
    void refreshTree(selectedChatId).catch((err: unknown) => {
      if (!canceled) {
        setError(errorMessage(err, t));
      }
    });
    return () => {
      canceled = true;
    };
  }, [access, refreshTree, selectedChatId, t]);

  useEffect(() => {
    if (!selectedChat) {
      return;
    }
    setModel(selectedChat.model || defaultModel);
    setMode(selectedChat.mode === ChatMode.AGENT ? ChatMode.AGENT : ChatMode.LLM);
    setWebSearchEnabled(selectedChat.webSearchEnabled);
  }, [selectedChat]);

  const handleCreateChat = useCallback(async (nextMode: ChatMode) => {
    setError("");
    setLoading(true);
    try {
      const chat = await createPortalChat({
        title:
          nextMode === ChatMode.AGENT
            ? t(strings.chat.sidebar.newAgentTitle)
            : t(strings.chat.sidebar.newChatTitle),
        mode: nextMode,
        model,
        webSearchEnabled,
      },access);
      await refreshChats();
      setSelectedChatId(chat.id);
    } catch (err: unknown) {
      setError(errorMessage(err, t));
    } finally {
      setLoading(false);
    }
  }, [access, model, refreshChats, t, webSearchEnabled]);

  const handleCreateGroup = useCallback(async () => {
    setError("");
    setLoading(true);
    try {
      const color = groupColors[groups.length % groupColors.length] ?? groupColors[0];
      await createPortalGroup(t(strings.chat.sidebar.newGroupTitle), color,access);
      await refreshChats();
    } catch (err: unknown) {
      setError(errorMessage(err, t));
    } finally {
      setLoading(false);
    }
  }, [access, groups.length, refreshChats, t]);

  const handleToggleGroup = useCallback(async (group: ChatGroup) => {
    setError("");
    try {
      await updatePortalGroupCollapsed(group.id, !group.collapsed,access);
      await refreshChats();
    } catch (err: unknown) {
      setError(errorMessage(err, t));
    }
  }, [access, refreshChats, t]);

  const handleSubmit = useCallback(async (values: { draft: string; skillDraft: string }) => {
    const content = values.draft.trim();
    if (agentRecovering || !content || !selectedChatId || streaming || abortRef.current || agentCurrent.current) {
      return;
    }
    const controller = new AbortController();
    const startedAt = Date.now();
    abortRef.current = controller;
    setStreaming(true);
    composerStore.setValue("draft", "");
    setError("");
    setStreamText("");
    setActivityText("");
    portalLearningSensor.record({
      kind: "first_action",
      temperature: "warm",
      topology: "local",
      targetClass: "chat",
    });
    const selectedSkillIds = parseSkillIds(values.skillDraft);
    try {
      const userMessage = await sendPortalMessage({
        chatId: selectedChatId,
        parentMessageId: activeLeafMessageId,
        content,
        model,
        webSearchEnabled,
        selectedSkillIds,
        contextDocumentIds: attachedContextDocumentId ? [attachedContextDocumentId] : [],
        signal: controller.signal,
      },access);
      controller.signal.throwIfAborted();
      await refreshTree(selectedChatId);
      controller.signal.throwIfAborted();
      if (mode === ChatMode.AGENT) { beginAgent(selectedChatId, userMessage.id); agentStreamStarted.current = true; }
      let assistantText = "";
      for await (const event of streamPortalCompletion({
        chatId: selectedChatId,
        fromMessageId: userMessage.id,
        model,
        webSearchEnabled,
        selectedSkillIds,
        mode,
        signal: controller.signal,
      },access)) {
        if (event.kind === CompletionEventKind.TOKEN) {
          assistantText += event.text;
          setStreamText(assistantText);
        } else if (event.kind === CompletionEventKind.AGENT_ACTIVITY) {
          setActivityText((current) => `${current}${current ? "\n" : ""}${event.text}`);
        } else if (event.kind === CompletionEventKind.ERROR) {
          setError(event.errorMessage || event.errorCode);
        } else if (event.kind === CompletionEventKind.SEARCH_ATTACHMENT) {
          await refreshTree(selectedChatId);
        }
      }
      await refreshTree(selectedChatId);
      portalLearningSensor.record({
        kind: "verified_completion",
        temperature: "warm",
        topology: "local",
        durationMs: Math.max(0, Date.now() - startedAt),
        outcome: "verified_success",
        targetClass: "chat",
      });
    } catch (err: unknown) {
      portalLearningSensor.record({
        kind: "failure",
        temperature: "warm",
        topology: "local",
        durationMs: Math.max(0, Date.now() - startedAt),
        outcome: controller.signal.aborted ? "unknown" : "failed",
        targetClass: "chat",
      });
      if (!controller.signal.aborted && !(err instanceof DOMException && err.name === "AbortError")) {
        setError(errorMessage(err, t));
      }
    } finally {
      await inspectAgent();
      agentStreamStarted.current = false;
      abortRef.current = null;
      setStreaming(false);
      setStreamText("");
    }
  }, [
    access, attachedContextDocumentId, agentRecovering, agentCurrent, beginAgent, inspectAgent,
    activeLeafMessageId,
    composerStore,
    mode,
    model,
    refreshTree,
    selectedChatId,
    streaming,
    t,
    webSearchEnabled,
  ]);

  const handleStop = useCallback(async () => {
    if (agentCurrent.current) {
      if (await stopAgent()) abortRef.current?.abort();
    } else abortRef.current?.abort();
  }, [agentCurrent, stopAgent]);

  useCompanionStop("chat", "chat", streaming && !agentTask, handleStop, agentUncertain);

  const handleEdit = useCallback((message: Message) => {
    setEditDraft(message.content);
    setMessageToEdit(message);
  }, []);

  const saveEdit = useCallback(async () => {
    if (!messageToEdit) return;
    if (editDraft.trim().length === 0) {
      setMessageToEdit(null);
      return;
    }
    setError("");
    try {
      await editPortalMessage(messageToEdit.id, editDraft.trim(),access);
      await refreshTree(messageToEdit.chatId);
      setMessageToEdit(null);
    } catch (err: unknown) {
      setError(errorMessage(err, t));
    }
  }, [access, editDraft, messageToEdit, refreshTree, t]);

  const handleRegenerate = useCallback(async (message: Message) => {
    setError("");
    try {
      await regeneratePortalMessage(message.id, model,access);
      await refreshTree(message.chatId);
    } catch (err: unknown) {
      setError(errorMessage(err, t));
    }
  }, [access, model, refreshTree, t]);

  return (
    <section
      data-testid={selectors.chat.workspace}
      aria-labelledby="portal-chat-heading"
      className="companion-chat grid min-h-[42rem] gap-4 lg:grid-cols-[18rem_minmax(0,1fr)]"
    >
      <AlertDialog
        open={messageToEdit !== null}
        title={t(strings.chat.message.editPrompt)}
        description="Update the message text."
        confirmLabel="Save"
        onCancel={() => setMessageToEdit(null)}
        onConfirm={saveEdit}
      >
        <Input
          aria-label={t(strings.chat.message.editPrompt)}
          value={editDraft}
          onChange={(event) => setEditDraft(event.target.value)}
        />
      </AlertDialog>
      <div
        data-testid={selectors.chat.sidebar}
        aria-label={t(strings.chat.sidebar.label)}
        className="companion-chat-sidebar flex min-h-0 flex-col gap-3 rounded-panel border border-app-border bg-app-surface p-3"
      >
        <div className="flex items-center justify-between gap-2">
          <div>
            <h2 id="portal-chat-heading" className="text-lg font-semibold">
              {t(strings.chat.title)}
            </h2>
            <p className="text-xs text-app-muted-foreground">{t(strings.chat.sidebar.description)}</p>
          </div>
          <Button shape="square"
            type="button"
            size="sm"
            variant="outline"
            data-testid={selectors.chat.newGroupButton}
            aria-label={t(strings.chat.sidebar.newGroup)}
            onClick={() => void handleCreateGroup()}

            ><FolderPlus aria-hidden className="h-4 w-4" />
          </Button>
        </div>
        <div className="grid grid-cols-2 gap-2">
          <Button variant="primary" shape="square"
            type="button"
            size="sm"
            data-testid={selectors.chat.newChatButton}
            onClick={() => void handleCreateChat(ChatMode.LLM)}
          >
            <Plus aria-hidden className="mr-2 h-4 w-4" />
            {t(strings.chat.sidebar.newChat)}
          </Button>
          <Button shape="square"
            type="button"
            size="sm"
            variant="outline"
            data-testid={selectors.chat.newAgentChatButton}
            onClick={() => void handleCreateChat(ChatMode.AGENT)}

            ><Bot aria-hidden className="mr-2 h-4 w-4" />
            {t(strings.chat.sidebar.newAgent)}
          </Button>
        </div>
        {error ? <p className="rounded-control bg-app-danger/10 p-2 text-sm text-app-danger">{error}</p> : null}
        <div className="min-h-0 flex-1 space-y-3 overflow-auto pr-1">
          {groupedChats.map((group) => (
            <div key={group.id} data-testid={selectors.chat.group({ id: group.id })} className="space-y-1">
              <RclButton
                type="button"
                onClick={() => {
                  const sourceGroup = groups.find((candidate) => candidate.id === group.id);
                  if (sourceGroup) {
                    void handleToggleGroup(sourceGroup);
                  }
                }}
                className="flex w-full items-center gap-2 rounded-control px-2 py-1 text-left text-xs font-semibold uppercase text-app-muted-foreground hover:bg-app-surface-muted"
              >
                <span
                  aria-hidden
                  className="h-2.5 w-2.5 rounded-full"
                  style={{ backgroundColor: group.color }}
                />
                <span className="min-w-0 flex-1 truncate">{group.name}</span>
                {group.id !== fallbackGroupId ? <ChevronDown aria-hidden className="h-3 w-3" /> : null}
              </RclButton>
              {!group.collapsed
                ? group.chats.map((chat) => (
                    <RclButton
                      key={chat.id}
                      type="button"
                      data-testid={selectors.chat.chat({ id: chat.id })}
                      onClick={() => setSelectedChatId(chat.id)}
                      className={cn(
                        "flex w-full items-center gap-2 rounded-control px-3 py-2 text-left text-sm hover:bg-app-surface-muted",
                        chat.id === selectedChatId ? "bg-app-primary/10 text-app-primary" : "text-app-foreground",
                      )}
                    >
                      {chat.mode === ChatMode.AGENT ? (
                        <Bot aria-hidden className="h-4 w-4 shrink-0" />
                      ) : (
                        <GitBranch aria-hidden className="h-4 w-4 shrink-0" />
                      )}
                      <span className="min-w-0 flex-1 truncate">{chat.title}</span>
                    </RclButton>
                  ))
                : null}
            </div>
          ))}
          {!loading && chats.length === 0 ? (
            <p className="rounded-control border border-dashed border-app-border p-3 text-sm text-app-muted-foreground">
              {t(strings.chat.sidebar.empty)}
            </p>
          ) : null}
        </div>
      </div>

      <div className="flex min-w-0 flex-col gap-3">
        <div className="grid gap-3 rounded-panel border border-app-border bg-app-surface p-3 xl:grid-cols-[minmax(0,1fr)_22rem]">
          <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
            <label className="flex flex-col gap-1 text-xs font-medium text-app-muted-foreground">
              <span>{t(strings.chat.controls.mode)}</span>
              <RclSelect
                data-testid={selectors.chat.modeSelect}
                value={String(mode)}
                onValueChange={(value) => setMode(Number(value))}
                className="rounded-control border border-app-border bg-app-background px-3 py-2 text-sm text-app-foreground"
                aria-label={t(strings.chat.controls.mode)}
                options={[{ value: String(ChatMode.LLM), label: t(strings.chat.controls.modeLlm) }, { value: String(ChatMode.AGENT), label: t(strings.chat.controls.modeAgent) }]}
              />
            </label>
            <label className="flex flex-col gap-1 text-xs font-medium text-app-muted-foreground">
              <span>{t(strings.chat.controls.model)}</span>
              <RclSelect
                data-testid={selectors.chat.modelSelect}
                value={model}
                onValueChange={setModel}
                className="rounded-control border border-app-border bg-app-background px-3 py-2 text-sm text-app-foreground"
                aria-label={t(strings.chat.controls.model)}
                options={[{ value: "openai/gpt-4.1-mini", label: t(strings.chat.controls.modelFast) }, { value: "anthropic/claude-3.5-sonnet", label: t(strings.chat.controls.modelReasoning) }]}
              />
            </label>
            <label className="flex items-center gap-2 self-end rounded-control border border-app-border bg-app-background px-3 py-2 text-sm">
              <RclCheckbox
                data-testid={selectors.chat.webSearchToggle}
                checked={webSearchEnabled}
                onChange={(event) => setWebSearchEnabled(event.target.checked)}
              />
              <span>{t(strings.chat.controls.webSearch)}</span>
            </label>
          </div>
          <EcosystemOmnibox />
        </div>

        <BriefInspector chatId={selectedChatId} />

        <div
          data-testid={selectors.chat.messageList}
          className="min-h-[24rem] flex-1 overflow-auto rounded-panel border border-app-border bg-app-surface p-4"
        >
          {activeMessages.length === 0 ? (
            <div
              data-testid={selectors.chat.emptyState}
              className="flex h-full min-h-64 flex-col items-center justify-center gap-3 text-center text-app-muted-foreground"
            >
              <Bot aria-hidden className="h-10 w-10" />
              <p className="max-w-md text-sm">{t(strings.chat.empty.description)}</p>
            </div>
          ) : (
            <div className="space-y-4">
              {activeMessages.map((message) => {
                const branch = branchInfoFor(message, messages);
                return (
                  <article
                    key={message.id}
                    data-testid={selectors.chat.message({ id: message.id })}
                    className={cn(
                      "rounded-panel border border-app-border p-3",
                      message.role === MessageRole.USER ? "bg-app-background" : "bg-app-surface-muted",
                    )}
                  >
                    <header className="mb-2 flex flex-wrap items-center justify-between gap-2">
                      <div className="flex items-center gap-2 text-sm font-semibold">
                        {roleIcon(message.role)}
                        <span>{t(roleLabelKey(message.role))}</span>
                        {branch.total > 1 ? (
                          <span className="rounded-control bg-app-background px-2 py-0.5 text-xs text-app-muted-foreground">
                            {t(strings.chat.message.branchCount, {
                              current: branch.index + 1,
                              total: branch.total,
                            })}
                          </span>
                        ) : null}
                      </div>
                      <div className="flex items-center gap-1">
                        {branch.total > 1 ? (
                          <>
                            <Button shape="square"
                              type="button"
                              size="sm"
                              variant="outline"
                              data-testid={selectors.chat.branchPrevious}
                              aria-label={t(strings.chat.message.previousBranch)}
                              disabled={branch.index === 0}
                              onClick={() => setActiveLeafMessageId(branchSiblingId(message, messages, -1))}

                              ><ChevronLeft aria-hidden className="h-4 w-4" />
                            </Button>
                            <Button shape="square"
                              type="button"
                              size="sm"
                              variant="outline"
                              data-testid={selectors.chat.branchNext}
                              aria-label={t(strings.chat.message.nextBranch)}
                              disabled={branch.index >= branch.total - 1}
                              onClick={() => setActiveLeafMessageId(branchSiblingId(message, messages, 1))}

                              ><ChevronRight aria-hidden className="h-4 w-4" />
                            </Button>
                          </>
                        ) : null}
                        {message.role === MessageRole.USER ? (
                          <Button shape="square"
                            type="button"
                            size="sm"
                            variant="outline"
                            data-testid={selectors.chat.editButton}
                            aria-label={t(strings.chat.message.edit)}
                            onClick={() => void handleEdit(message)}

                            ><Pencil aria-hidden className="h-4 w-4" />
                          </Button>
                        ) : null}
                        {message.role !== MessageRole.USER ? (
                          <Button shape="square"
                            type="button"
                            size="sm"
                            variant="outline"
                            data-testid={selectors.chat.regenerateButton}
                            aria-label={t(strings.chat.message.regenerate)}
                            onClick={() => void handleRegenerate(message)}

                            ><RefreshCcw aria-hidden className="h-4 w-4" />
                          </Button>
                        ) : null}
                        {message.role !== MessageRole.USER ? <MessageSpeechButton text={message.content} /> : null}
                      </div>
                    </header>
                    <div className="space-y-2 text-sm">{renderMarkdownLite(message.content)}</div>
                    {message.briefId ? <BriefMessage briefId={message.briefId} /> : null}
                  </article>
                );
              })}
              {activityText ? (
                <article className="rounded-panel border border-app-border bg-app-surface-muted p-3 text-sm">
                  <header className="mb-2 flex items-center gap-2 font-semibold">
                    <Play aria-hidden className="h-4 w-4" />
                    <span>{t(strings.chat.message.agentActivity)}</span>
                  </header>
                  <pre className="whitespace-pre-wrap text-app-muted-foreground">{activityText}</pre>
                </article>
              ) : null}
              {streamText ? (
                <article className="rounded-panel border border-app-border bg-app-surface-muted p-3 text-sm">
                  <header className="mb-2 flex items-center gap-2 font-semibold">
                    <Bot aria-hidden className="h-4 w-4" />
                    <span>{t(strings.chat.message.streaming)}</span>
                  </header>
                  <div className="space-y-2">{renderMarkdownLite(streamText)}</div>
                </article>
              ) : null}
            </div>
          )}
        </div>

        <RclForm
          store={composerStore}
          data-testid={selectors.chat.composer}
          className="rounded-panel border border-app-border bg-app-surface p-3"
          onSubmit={handleSubmit}
        >
          <div className="grid gap-3 md:grid-cols-[minmax(0,1fr)_14rem]">
            <label className="flex flex-col gap-2 text-sm font-medium">
              <span>{t(strings.chat.composer.label)}</span>
              <Textarea
                data-testid={selectors.chat.composerInput}
                value={draftField.value}
                onChange={(event) => draftField.setValue(event.target.value)}
                placeholder={t(strings.chat.composer.placeholder)}
                rows={4}
                className="border-app-border bg-app-background text-app-foreground placeholder:text-app-muted-foreground focus:ring-app-primary"
              />
              <VoiceComposerButton onTranscript={appendVoiceTranscript} disabled={loading || streaming || Boolean(agentTask)} />
            </label>
            <div className="flex flex-col gap-3">
              <label className="flex flex-col gap-2 text-sm font-medium">
                <span>{t(strings.chat.composer.skills)}</span>
                <RclInput
                  data-testid={selectors.chat.skillInput}
                  value={skillField.value}
                  onChange={(event) => skillField.setValue(event.target.value)}
                  placeholder={t(strings.chat.composer.skillsPlaceholder)}
                  className="rounded-control border border-app-border bg-app-background px-3 py-2 text-sm text-app-foreground"
                />
              </label>
              {agentRecovering && <p role="status">{t(agentRecoveryFailed ? strings.companion.recoveryFailed : strings.companion.recovering)}</p>}
              {agentRecoveryFailed && <Button size="lg" shape="square" type="button" variant="outline" onClick={() => void recoverAgents()}>{t(strings.companion.checkStatus)}</Button>}
              {agentUncertain && <p role="status">{t(strings.companion.agentUncertain)}</p>}
              <div className="mt-auto flex gap-2">
                {streaming || agentTask ? (
                  <Button size="lg" shape="square"
                    type="button"
                    variant="outline"
                    data-testid={selectors.chat.stopButton}
                    disabled={agentBusy}
                    onClick={() => void handleStop()}

                    ><Square aria-hidden className="mr-2 h-4 w-4" />
                    {t(agentUncertain ? strings.companion.checkStatus : strings.chat.composer.stop)}
                  </Button>
                ) : (
                  <Button variant="primary" size="lg" shape="square"
                    type="submit"
                    data-testid={selectors.chat.sendButton}
                    disabled={agentRecovering || !selectedChatId || draftField.value.trim().length === 0}
                  >
                    <Send aria-hidden className="mr-2 h-4 w-4" />
                    {t(strings.chat.composer.send)}
                  </Button>
                )}
              </div>
            </div>
          </div>
        </RclForm>
      </div>
    </section>
  );
}
