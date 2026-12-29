import { TranscriptDeliveryStatus, useTranscriptDelivery } from "@vrooli/audio-capture-browser";
import { deviceCommand, useDeviceLaunch } from "../voice/useDeviceLaunch";
import { desktopAdmissionCommand, useDesktopAdmission } from "../surfaces/useDesktopAdmission";
import { useVoiceSubmission } from "../voice/useVoiceSubmission";
import { isDesktopCommand, useDesktopCommands } from "../surfaces/useDesktopCommands";
import { composerRequest } from "../voice/composerTarget";
import { useComposerTarget } from "../voice/useComposerTarget";
import { desktopLaunchRequest, openApplication } from "../voice/openApplication";
import { ScenarioViewerFrame } from "../surfaces/ScenarioViewerFrame";
import type { ApplicationTarget } from "../../api/applications";
import { useNavigate } from "react-router-dom";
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
  updatePortalChatModel,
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
import { defaultModel, supportsWebSearch } from "./chatModels";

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

export function ChatWorkspace({ voiceVisible = true }: { voiceVisible?: boolean }) {
  const access = useChatAccess();
  return <ChatWorkspaceBody key={access?.actor ?? "legacy"} voiceVisible={voiceVisible} />;
}
function ChatWorkspaceBody({ voiceVisible }: { voiceVisible: boolean }) {
  const access=useChatAccess();
  const contextRetention=useContextRetention();
  const contextMarkerActor=contextRetention?.state?.marker?.actor;
  const attachedContextDocumentId=access?.account&&contextMarkerActor&&JSON.stringify([contextMarkerActor.realm,contextMarkerActor.id])===access.actor
    ? contextRetention.state?.attachedDocumentId : undefined;
  const { t } = useTranslation();
  const composerStore = useMemo(() => createFormStore({ initialValues: { draft: "", skillDraft: "" } }), []);
  const draftField = useFormStore(composerStore, "draft");
  const skillField = useFormStore(composerStore, "skillDraft");
  const [panel, setPanel] = useState<"history" | "settings" | null>(null);
  const [chats, setChats] = useState<Chat[]>([]);
  const [groups, setGroups] = useState<ChatGroup[]>([]);
  const [selectedChatId, setSelectedChatId] = useState("");
  const [messages, setMessages] = useState<Message[]>([]);
  const [activeLeafMessageId, setActiveLeafMessageId] = useState("");
  const [modelChoices, setModelChoices] = useState<Record<string, string>>({});
  const [savingModel, setSavingModel] = useState(false);
  const [mode, setMode] = useState<ChatMode>(ChatMode.LLM);
  const [searchRequested, setWebSearchEnabled] = useState(true);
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

  const model = modelChoices[selectedChatId] || selectedChat?.model || defaultModel;
  const webSearchEnabled = supportsWebSearch(model) && searchRequested;

  async function chooseModel(value: string) {
    if (!selectedChatId || savingModel) return;
    // Keep the requested route even if saving fails or a stale list arrives.
    setModelChoices(previous => ({ ...previous, [selectedChatId]: value }));
    setSavingModel(true);
    setError("");
    try {
      await updatePortalChatModel(selectedChatId, value, access);
    } catch (err) {
      setError(t(strings.chat.controls.modelSaveFailed) + " " + errorMessage(err, t));
    } finally {
      setSavingModel(false);
    }
  }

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
        model: defaultModel,
        webSearchEnabled: false,
      },access);
      await refreshChats();
      setPanel(null);
      setSelectedChatId(chat.id);
    } catch (err: unknown) {
      setError(errorMessage(err, t));
    } finally {
      setLoading(false);
    }
  }, [access, refreshChats, t]);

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

  const [viewer, setViewer] = useState<ApplicationTarget | null>(null);
  const launch = useRef<AbortController | null>(null);
  useEffect(() => () => launch.current?.abort(), [selectedChatId]);
  useEffect(() => { setViewer(null); }, [selectedChatId]);

  const navigate = useNavigate();
  const tryLaunch = useCallback(async (text: string) => {
    const intent = desktopLaunchRequest(text);
    if (!intent) return false;
    if (launch.current) return "busy";
    const request = new AbortController();
    launch.current = request;
    const signal = access ? AbortSignal.any([request.signal, access.signal]) : request.signal;
    try {
      const target = await openApplication(intent.name, signal, access, intent.installed);
      if (signal.aborted) return "cancelled";
      if (typeof target === "string") {
        if (target === "accepted") {
          setError("");
          setViewer(null);
          return "native";
        }
        const labels = strings.chat.composer;
        setError(t(target === "uncertain" ? labels.actionUnconfirmed : target === "ambiguous" ?
          labels.launchAmbiguous : target === "missing" ? labels.launchMissing : labels.launchUnavailable));
        return "failed";
      }
      setError("");
      if ("get" in target) {
        // Speaking never adds an app: the Apps page says where that is done.
        setViewer(null);
        navigate(`/apps?get=${encodeURIComponent(target.get)}`);
        return "native";
      }
      setViewer(target);
      return true;
    } catch (err) {
      if (!signal.aborted) setError(errorMessage(err, t));
      return "failed";
    } finally {
      if (launch.current === request) launch.current = null;
    }
  }, [access, navigate, t]);

  const { bind, route, focused, pending, ready: viewerReady } = useComposerTarget();
  const routeToViewer = useCallback(async (text: string, speech: boolean) => {
    const result = await route(text, speech);
    if (result === "failed") setError(t(strings.chat.composer.actionUnconfirmed));
    else if (result !== "changed" && result !== "unhandled") setError("");
    return result;
  }, [route, t]);

  const { route: desktopRoute, focused: desktopFocused, spokenTarget, cancelSpoken } = useDesktopCommands(selectedChatId);
  const admission = useDesktopAdmission(selectedChatId, !viewer && !desktopFocused);
  const { route: admit, cancel: cancelAdmission, request: admissionRequest } = admission;
  const routeAdmission = useCallback(async (text: string, speech: boolean, following = false) => {
    const result = await admit(text, speech, following);
    setError(result === "unavailable" ? t(strings.chat.composer.desktopUnavailable) : result === "signin" ? t(strings.chat.composer.desktopSignIn) : result === "failed" ? t(strings.desktop.failed) : "");
    return result;
  }, [admit, t]);
  const routeDesktopCommand = useCallback(async (text: string, source: "typed" | "speech" | "followup" = "typed") => {
    const result = await desktopRoute(text, source);
    setError(result === "applied" ? "" : t(strings.chat.composer.actionUnconfirmed));
    return result === "applied";
  }, [desktopRoute, t]);
  const wantsDesktop = useCallback((text: string) => !focused && composerRequest(text, false, true)?.action !== "focus" &&
    (isDesktopCommand(text, desktopFocused) || /^dictate\s/i.test(text.trim())), [focused, desktopFocused]);

  const { request: deviceRequest, route: routeDevice, status: deviceStatus, cancel: cancelDevice } =
    useDeviceLaunch(selectedChatId, access, !focused && !desktopFocused && !admissionRequest);

  const deviceFollowup = deviceStatus === "deviceOpened" || deviceStatus === "deviceSelected";
  const voiceField = useRef<HTMLTextAreaElement>(null);
  const delivery = useTranscriptDelivery({
    field: () => voiceField.current,
    read: () => composerStore.getField("draft").value,
    write: text => composerStore.setValue("draft", text),
    scope: selectedChatId,
    disabled: !voiceVisible || loading || pending,
  });
  const { finish: finishDictation } = delivery;
  const appendVoiceTranscript = useCallback(async (text: string, following: boolean) => {
    if (desktopAdmissionCommand(text) || admissionRequest) {
      const result = await routeAdmission(text, true, following);
      return result === "confirm" || result === "opened";
    }
    if (wantsDesktop(text) || (following && spokenTarget)) {
      const ok = await routeDesktopCommand(text, following ? "followup" : "speech");
      return ok && /^focus\s/i.test(text.trim());
    }
    if (desktopFocused) {
      setError(t(strings.chat.composer.desktopTarget));
      return false;
    }
    if (viewer && composerRequest(text, focused, true)) {
      const result = await routeToViewer(text, true);
      return result === "focus" || result === "insert" || result === "undo" || result === "send";
    }
    if (deviceRequest || deviceCommand(text)) {
      setError("");
      return routeDevice(text, true, following);
    }
    if (desktopLaunchRequest(text)) {
      const result = await tryLaunch(text);
      if (result === true) return true;
      if (result === "cancelled" || result === "native") return false;
    }
    finishDictation(text);
    return false;
  }, [deviceRequest, routeDevice, admissionRequest, routeAdmission, finishDictation, tryLaunch, viewer, focused, routeToViewer, wantsDesktop, desktopFocused, spokenTarget, routeDesktopCommand, t]);

  const controlDraft = !!deviceRequest || deviceCommand(draftField.value) || !!desktopAdmissionCommand(draftField.value) || wantsDesktop(draftField.value) || !!desktopLaunchRequest(draftField.value) ||
    (!!viewer && !!composerRequest(draftField.value, focused, false));

  const handleSubmit = useCallback(async (values: { draft: string; skillDraft: string }) => {
    const content = values.draft.trim();
    if (desktopAdmissionCommand(content) || admissionRequest) {
      const result = await routeAdmission(content, false);
      if (["confirm", "opened", "stopped"].includes(result) && composerStore.getField("draft").value === values.draft) composerStore.setValue("draft", "");
      return;
    }
    if (wantsDesktop(content)) {
      if (await routeDesktopCommand(content) && composerStore.getField("draft").value === values.draft) composerStore.setValue("draft", "");
      return;
    }
    if (desktopFocused) {
      setError(t(strings.chat.composer.desktopTarget));
      return;
    }
    if (viewer && composerRequest(content, focused, false)) {
      const result = await routeToViewer(content, false);
      if (["focus", "insert", "send", "release"].includes(result) &&
          composerStore.getField("draft").value === values.draft) composerStore.setValue("draft", "");
      return;
    }
    if (deviceRequest || deviceCommand(content)) {
      setError("");
      const accepted = await routeDevice(content, false);
      if ((accepted || (deviceRequest && deviceCommand(content))) && composerStore.getField("draft").value === values.draft) composerStore.setValue("draft", "");
      return;
    }
    if (desktopLaunchRequest(content)) {
      const result = await tryLaunch(content);
      if (result) {
        if ((result === true || result === "native") && composerStore.getField("draft").value === values.draft) composerStore.setValue("draft", "");
        return;
      }
      if (composerStore.getField("draft").value !== values.draft) return;
    }
    if ((mode === ChatMode.AGENT && (agentRecovering || agentCurrent.current)) || !content || !selectedChatId || streaming || abortRef.current) {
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
          return;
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
      if (agentStreamStarted.current) await inspectAgent();
      agentStreamStarted.current = false;
      abortRef.current = null;
      setStreaming(false);
      setStreamText("");
    }
  }, [
    deviceRequest, routeDevice, admissionRequest, routeAdmission, viewer, focused, routeToViewer, desktopFocused, wantsDesktop, routeDesktopCommand, tryLaunch, access, attachedContextDocumentId, agentRecovering, agentCurrent, beginAgent, inspectAgent,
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

  const voiceSubmission = useVoiceSubmission({
    kind: mode === ChatMode.AGENT ? "browser" : "chat",
    scope: JSON.stringify([selectedChatId, activeLeafMessageId, model, webSearchEnabled]),
    enabled: !deviceRequest && !admissionRequest && voiceVisible && !!selectedChatId && !savingModel &&
      (mode === ChatMode.LLM || (mode === ChatMode.AGENT && !agentRecovering && !agentTask)) &&
      !streaming && !loading && !viewer && !desktopFocused && !attachedContextDocumentId && !skillField.value,
    draft: draftField.value,
    read: () => composerStore.getField("draft").value,
    stage: value => composerStore.setValue("draft", value),
    submit: draft => handleSubmit({ draft, skillDraft: "" }),
  });

  const { cancel: cancelSubmission } = voiceSubmission;
  const cancelVoice = useCallback(() => {
    cancelDevice();
    cancelAdmission();
    cancelSubmission();
    cancelSpoken();
  }, [cancelDevice, cancelAdmission, cancelSubmission, cancelSpoken]);

  // Switching composer modes must never redirect Stop for an in-flight request.
  const showAgentStop = !!agentTask && (streaming ? agentStreamStarted.current : mode === ChatMode.AGENT);
  const handleStop = useCallback(async () => {
    if (showAgentStop && agentCurrent.current) {
      await stopAgent();
    } else abortRef.current?.abort();
  }, [showAgentStop, agentCurrent, stopAgent]);

  useCompanionStop("chat", "chat", streaming && !showAgentStop, handleStop);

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

  const modelOptions = [
    { value: defaultModel, label: t(strings.chat.controls.modelLocal) },
    { value: "gateway/auto", label: t(strings.chat.controls.modelAuto) },
    { value: "gateway/cloud", label: t(strings.chat.controls.modelCloud) },
    { value: "openai/gpt-4.1-mini", label: `OpenRouter · ${t(strings.chat.controls.modelFast)}` },
    { value: "anthropic/claude-3.5-sonnet", label: `OpenRouter · ${t(strings.chat.controls.modelReasoning)}` },
  ];
  const activeRoute = mode === ChatMode.AGENT ? t(strings.chat.controls.modeAgent)
    : modelOptions.find(option => option.value === model)?.label ?? model;
  return (
    <section
      data-panel={panel ?? (!selectedChatId ? "history" : "chat")}
      data-testid={selectors.chat.workspace}
      aria-labelledby="portal-chat-heading"
      className="companion-chat grid min-h-[42rem] gap-4 lg:grid-cols-[18rem_minmax(0,1fr)]"
    >
      <AlertDialog
        open={messageToEdit !== null}
        title={t(strings.chat.message.editPrompt)}
        description="Update the message text."
        confirmLabel={t(strings.chat.composer.saveEdit)}
        onCancel={() => setMessageToEdit(null)}
        onConfirm={saveEdit}
      >
        <Input
          aria-label={t(strings.chat.message.editPrompt)}
          value={editDraft}
          onChange={(event) => setEditDraft(event.target.value)}
        />
      </AlertDialog>
      <div className="chat-mobile-switcher">
        <RclButton variant="outline" type="button" aria-label={t(strings.chat.sidebar.label)}
          aria-expanded={panel === "history" || !selectedChatId}
          onClick={() => setPanel(panel === "history" ? null : "history")}>
          <span className="truncate">{selectedChat?.title || t(strings.chat.sidebar.label)}</span>
          <ChevronDown aria-hidden className="h-4 w-4 shrink-0" />
        </RclButton>
        <RclButton variant="outline" type="button" disabled={!selectedChatId} aria-expanded={panel === "settings"}
          onClick={() => setPanel(panel === "settings" ? null : "settings")}>
          <span className="truncate">{activeRoute}</span>
          <ChevronDown aria-hidden className="h-4 w-4 shrink-0" />
        </RclButton>
      </div>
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
                      onClick={() => { setPanel(null); setSelectedChatId(chat.id); }}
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

      <div className="chat-thread flex min-w-0 flex-col gap-3" data-viewer={!!viewer}>
        <div className="chat-route-settings grid gap-3 rounded-panel border border-app-border bg-app-surface p-3 xl:grid-cols-[minmax(0,1fr)_22rem]">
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
                disabled={!selectedChatId || savingModel || streaming || mode === ChatMode.AGENT}
                onValueChange={value => { void chooseModel(value); }}
                className="rounded-control border border-app-border bg-app-background px-3 py-2 text-sm text-app-foreground"
                aria-label={t(strings.chat.controls.model)}
                options={modelOptions}
              />
            </label>
            <label className="flex items-center gap-2 self-end rounded-control border border-app-border bg-app-background px-3 py-2 text-sm">
              <RclCheckbox
                data-testid={selectors.chat.webSearchToggle}
                disabled={!supportsWebSearch(model)}
                checked={webSearchEnabled}
                onChange={(event) => setWebSearchEnabled(event.target.checked)}
              />
              <span>{t(strings.chat.controls.webSearch)}</span>
            </label>
          </div>
          <EcosystemOmnibox />
        </div>

        <div className="chat-brief"><BriefInspector chatId={selectedChatId} /></div>

        <div
          data-testid={selectors.chat.messageList}
          style={{ minHeight: "var(--chat-history-min, 24rem)" }}
          className="chat-transcript flex-1 overflow-auto rounded-panel border border-app-border bg-app-surface p-4"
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
                            onClick={() => handleEdit(message)}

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

        {viewer && <ScenarioViewerFrame key={viewer.application.scenario}
          scenario={viewer.application.scenario} src={viewer.url} title={viewer.application.label}
          variant={viewer.variant} shadowAvailable={viewer.shadowAvailable}
          onComposerTarget={bind} onTargetChange={setViewer} onClose={() => setViewer(null)} />}
        <RclForm
          store={composerStore}
          data-testid={selectors.chat.composer}
          className="chat-draft rounded-panel border border-app-border bg-app-surface p-3"
          onSubmit={handleSubmit}
        >
          {error ? <p role="alert" className="rounded-control bg-app-danger/10 p-2 text-sm text-app-danger">{error}</p> : null}
          {deviceRequest && <p role="status">{t(deviceRequest.selecting ? strings.chat.composer.confirmSelection : deviceRequest.speech ? strings.chat.composer.deviceConfirm : strings.chat.composer.deviceConfirmTyped, { app: deviceRequest.app, label: deviceRequest.label })}</p>}
          {deviceStatus && <p role="status">{t(strings.chat.composer[deviceStatus])}</p>}
          {admissionRequest && <p role="status">{t(admissionRequest.speech ? strings.chat.composer.desktopConfirm : strings.chat.composer.desktopConfirmTyped, { label: admissionRequest.label, host: admissionRequest.host })}</p>}
          {admission.controlling && <p role="status">{t(strings.chat.composer.desktopStop)}</p>}
          {desktopFocused && <p role="status">{spokenTarget ? t(strings.chat.composer.desktopSpoken, spokenTarget) : t(strings.chat.composer.desktopTarget)}</p>}
          {focused && viewer && <p role="status">{t(strings.chat.composer.dictating, { app: viewer.application.label })}</p>}
          <div className="chat-entry grid gap-3 md:grid-cols-[minmax(0,1fr)_14rem]">
            <label className="flex flex-col gap-2 text-sm font-medium">
              <span>{t(strings.chat.composer.label)}</span>
              <Textarea
                ref={voiceField}
                data-testid={selectors.chat.composerInput}
                value={draftField.value}
                onChange={(event) => draftField.setValue(event.target.value)}
                placeholder={t(strings.chat.composer.placeholder)}
                rows={4}
                className="border-app-border bg-app-background text-app-foreground placeholder:text-app-muted-foreground focus:ring-app-primary"
              />
              {voiceSubmission.ready && <span role="status">{t(mode === ChatMode.AGENT ? strings.chat.composer.confirmBrowserTask : strings.chat.composer.confirmChat)}</span>}
              <TranscriptDeliveryStatus delivery={delivery} labels={{
                undo: t(strings.dictationDelivery.undo), changed: t(strings.dictationDelivery.changed),
                uncertain: t(strings.dictationDelivery.uncertain), dismiss: t(strings.recordingReview.close),
              }} />
              {voiceVisible && <VoiceComposerButton key={selectedChatId}
                onTurnStart={delivery.start}
                onDictation={delivery.finish}
                viewerReady={viewerReady || deviceFollowup || !!deviceRequest || !!admissionRequest || admission.controlling || desktopFocused || voiceSubmission.ready}
                onCancel={cancelVoice}
                onTranscript={async (text, following) => {
                  if (following && deviceFollowup && !deviceCommand(text) && desktopAdmissionCommand(text) !== "stop") {
                    cancelDevice();
                    return false;
                  }
                  if (desktopAdmissionCommand(text) === "stop") {
                    cancelSubmission();
                    return appendVoiceTranscript(text, following);
                  }
                  return voiceSubmission.receive(text, following) ?? appendVoiceTranscript(text, following);
                }}
                disabled={loading || pending} />}
            </label>
            <div className="flex flex-col gap-3">
              <label className="chat-skills flex flex-col gap-2 text-sm font-medium">
                <span>{t(strings.chat.composer.skills)}</span>
                <RclInput
                  data-testid={selectors.chat.skillInput}
                  value={skillField.value}
                  onChange={(event) => skillField.setValue(event.target.value)}
                  placeholder={t(strings.chat.composer.skillsPlaceholder)}
                  className="rounded-control border border-app-border bg-app-background px-3 py-2 text-sm text-app-foreground"
                />
              </label>
              {mode === ChatMode.AGENT && agentRecovering && <p role="status">{t(agentRecoveryFailed ? strings.companion.recoveryFailed : strings.companion.recovering)}</p>}
              {mode === ChatMode.AGENT && agentRecoveryFailed && <Button size="lg" shape="square" type="button" variant="outline" onClick={() => void recoverAgents()}>{t(strings.companion.checkStatus)}</Button>}
              {showAgentStop && agentUncertain && <p role="status">{t(strings.companion.agentUncertain)}</p>}
              <div className="mt-auto flex gap-2">
                {controlDraft && (streaming || showAgentStop) && <Button type="submit" disabled={pending}>{t(strings.chat.composer.controlApp)}</Button>}
                {streaming || showAgentStop ? (
                  <Button size="lg" shape="square"
                    type="button"
                    variant="outline"
                    data-testid={selectors.chat.stopButton}
                    disabled={showAgentStop && agentBusy}
                    onClick={() => void handleStop()}

                    ><Square aria-hidden className="mr-2 h-4 w-4" />
                    {t(showAgentStop && agentUncertain ? strings.companion.checkStatus : strings.chat.composer.stop)}
                  </Button>
                ) : (
                  <Button variant="primary" size="lg" shape="square"
                    type="submit"
                    data-testid={selectors.chat.sendButton}
                    disabled={pending || (!controlDraft && ((mode === ChatMode.AGENT && agentRecovering) || !selectedChatId)) || draftField.value.trim().length === 0}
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
