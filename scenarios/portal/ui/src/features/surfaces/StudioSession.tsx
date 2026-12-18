/* eslint-disable react-refresh/only-export-components */
import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useChatAccess } from "../chat/ChatAccount";
import type { ApplicationTarget } from "../../api/applications";
import { listApplicationPins, setApplicationPin } from "../../api/applicationPins";

type ActorSession = { selectedChatId: string; draft: string; widgets: Record<string, ApplicationTarget>; newChatRequestId: number; searchFocusRequestId: number };
type StudioSessionValue = {
  selectedChatId: string;
  draft: string;
  newChatRequestId: number;
  searchFocusRequestId: number;
  applicationWidget?: ApplicationTarget;
  selectConversation: (chatId: string) => void;
  openApplication: (target: ApplicationTarget) => void;
  closeApplication: () => void;
  setDraft: (draft: string) => void;
  requestNewChat: () => void;
  requestSearchFocus: () => void;
};

const pendingConversation = "__pending__";
const StudioSessionContext = createContext<StudioSessionValue | null>(null);

function emptySession(): ActorSession {
  return { selectedChatId: "", draft: "", widgets: {}, newChatRequestId: 0, searchFocusRequestId: 0 };
}

export function StudioSessionProvider({ children }: { children: ReactNode }) {
  const access = useChatAccess();
  const actor = access?.actor ?? "legacy";
  const [sessions, setSessions] = useState<Record<string, ActorSession>>({});
  const session = sessions[actor] ?? emptySession();
  const activeKey = session.selectedChatId || pendingConversation;

  const selectConversation = useCallback((chatId: string) => {
    setSessions(current => {
      const previous = current[actor] ?? emptySession();
      const target = chatId || "";
      const pendingWidget = previous.widgets[pendingConversation];
      if (!target || previous.selectedChatId === target || previous.widgets[target] || previous.selectedChatId || !pendingWidget) {
        return { ...current, [actor]: { ...previous, selectedChatId: target } };
      }
      const widgets = { ...previous.widgets };
      widgets[target] = pendingWidget;
      delete widgets[pendingConversation];
      return { ...current, [actor]: { ...previous, selectedChatId: target, draft: previous.draft, widgets } };
    });
  }, [actor]);

  const openApplication = useCallback((target: ApplicationTarget) => {
    setSessions(current => {
      const previous = current[actor] ?? emptySession();
      const key = previous.selectedChatId || pendingConversation;
      return { ...current, [actor]: { ...previous, widgets: { ...previous.widgets, [key]: target } } };
    });
  }, [actor]);

  const closeApplication = useCallback(() => {
    setSessions(current => {
      const previous = current[actor] ?? emptySession();
      const key = previous.selectedChatId || pendingConversation;
      if (!previous.widgets[key]) return current;
      const widgets = { ...previous.widgets };
      delete widgets[key];
      return { ...current, [actor]: { ...previous, widgets } };
    });
  }, [actor]);

  const setDraft = useCallback((draft: string) => {
    setSessions(current => {
      const previous = current[actor] ?? emptySession();
      if (previous.draft === draft) return current;
      return { ...current, [actor]: { ...previous, draft } };
    });
  }, [actor]);

  const requestNewChat = useCallback(() => {
    setSessions(current => {
      const previous = current[actor] ?? emptySession();
      return { ...current, [actor]: { ...previous, newChatRequestId: previous.newChatRequestId + 1 } };
    });
  }, [actor]);

  const requestSearchFocus = useCallback(() => {
    setSessions(current => {
      const previous = current[actor] ?? emptySession();
      return { ...current, [actor]: { ...previous, searchFocusRequestId: previous.searchFocusRequestId + 1 } };
    });
  }, [actor]);

  const value = useMemo(() => ({
    selectedChatId: session.selectedChatId,
    draft: session.draft,
    newChatRequestId: session.newChatRequestId,
    searchFocusRequestId: session.searchFocusRequestId,
    applicationWidget: session.widgets[activeKey],
    selectConversation,
    openApplication,
    closeApplication,
    setDraft,
    requestNewChat,
    requestSearchFocus,
  }), [activeKey, closeApplication, openApplication, requestNewChat, requestSearchFocus, selectConversation, session, setDraft]);
  return <StudioSessionContext.Provider value={value}>{children}</StudioSessionContext.Provider>;
}

export function useStudioSession() {
  const value = useContext(StudioSessionContext);
  if (!value) throw new Error("useStudioSession must be used inside <StudioSessionProvider>");
  return value;
}

export function usePinnedApplications() {
  const access = useChatAccess();
  const queryClient = useQueryClient();
  const queryKey = ["application-pins", access?.actor ?? "legacy"];
  const hasUsableAccount = Boolean(access?.account && access.account.expires > Date.now());
  const query = useQuery({ queryKey, queryFn: () => listApplicationPins(access), enabled: hasUsableAccount, retry: false, staleTime: 15_000 });
  const mutation = useMutation({ mutationFn: ({ scenario, pinned }: { scenario: string; pinned: boolean }) => setApplicationPin(scenario, pinned, access), onSuccess: data => queryClient.setQueryData(queryKey, data) });
  const toggle = useCallback((scenario: string) => {
    if (!/^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/.test(scenario) || scenario === "portal") return;
    if (mutation.isPending) return;
    const current = query.data ?? [];
    mutation.mutate({ scenario, pinned: !current.includes(scenario) });
  }, [mutation, query.data]);
  return { pinned: query.data ?? [], toggle, isLoading: hasUsableAccount && query.isPending, isUpdating: mutation.isPending, error: mutation.error ?? query.error, requiresAuthentication: !hasUsableAccount };
}
