import React, { forwardRef, memo, useCallback } from "react";
import { X } from "lucide-react";
import { ErrorBoundary } from "../AppErrorBoundary";
import { AgentInboxSidebar } from "./sidebar";
import { Button } from "@vrooli/react-component-library/Button/2";
import { SidebarShell } from "@vrooli/react-component-library/SidebarShell/2";
import { onProfilerRender } from "../../lib/profiler";
import type { View } from "../../hooks/useChats";
import type { SettingsTab } from "../settings/settingsTypes";
import type { BulkOperation } from "../../lib/api-chat";
import type { Chat, Label } from "../../lib/api-types";

interface SidebarPanelProps {
  sidebarOpen: boolean;
  chatListOpen: boolean;
  sidebarCollapsed: boolean;
  panelRef: React.MutableRefObject<HTMLDivElement | null>;
  isSidebarResizing: boolean;
  isMobile: boolean;
  handleResizeStart: (e: React.MouseEvent) => void;
  setSidebarOpen: (open: boolean) => void;
  setChatListOpen: (open: boolean) => void;
  handleToggleSidebarCollapsed: () => void;
  // Sidebar content props
  currentView: View;
  setCurrentView: (view: View) => void;
  handleNewChat: () => void;
  handleNewAgentChat: () => void;
  onManageLabels: () => void;
  onOpenSettings: (tab?: SettingsTab) => void;
  onShowKeyboardShortcuts: () => void;
  isCreatingChat: boolean;
  labels: Label[];
  chatCounts: { inbox: number; starred: number; archived: number };
  chats: Chat[];
  selectedChatId: string | null;
  focusedIndex: number;
  isLoadingChats: boolean;
  onSelectChat: (chatId: string, messageId?: string) => void;
  onRenameChat: (chatId: string, newName: string) => void;
  onBulkOperate: (chatIds: string[], operation: BulkOperation, labelId?: string) => void;
  isBulkOperating: boolean;
  onClearArchived: () => Promise<void>;
  isClearingArchived: boolean;
  onDeselectChat: () => void;
  // Test IDs
  closeSidebarButtonTestId: string;
}

export const SidebarPanel = memo(forwardRef<HTMLInputElement, SidebarPanelProps>(function SidebarPanel({
  sidebarOpen,
  chatListOpen,
  sidebarCollapsed,
  panelRef,
  isSidebarResizing,
  isMobile,
  handleResizeStart,
  setSidebarOpen,
  setChatListOpen,
  handleToggleSidebarCollapsed,
  currentView,
  setCurrentView,
  handleNewChat,
  handleNewAgentChat,
  onManageLabels,
  onOpenSettings,
  onShowKeyboardShortcuts,
  isCreatingChat,
  labels,
  chatCounts,
  chats,
  selectedChatId,
  focusedIndex,
  isLoadingChats,
  onSelectChat,
  onRenameChat,
  onBulkOperate,
  isBulkOperating,
  onClearArchived,
  isClearingArchived,
  onDeselectChat,
  closeSidebarButtonTestId,
}, ref) {
  const setShellRef = useCallback((node: HTMLDivElement | null) => {
    panelRef.current = node;
  }, [panelRef]);

  return (
    <>
      <SidebarShell
        ref={setShellRef}
        mode={isMobile ? "overlay" : "persistent"}
        mobileOpen={sidebarOpen || chatListOpen}
        onMobileClose={() => { setSidebarOpen(false); setChatListOpen(false); }}
        mobileLabel="Chat navigation"
        desktopLabel="Chat navigation"
        closeLabel="Close chat navigation"
        mobileChrome="content"
        mobileWidth="min(85vw, 320px)"
        testId="mobile-sidebar"
        panelClassName="w-[85vw] max-w-[320px] lg:w-auto lg:max-w-none shrink-0"
        contentClassName="h-full overflow-hidden"
      >
        <div className="lg:hidden absolute top-3 right-3 z-10">
          <Button variant="ghost" size="icon" onClick={() => { setSidebarOpen(false); setChatListOpen(false); }} data-testid={closeSidebarButtonTestId} aria-label="Close chat navigation" shape="square">
            <X className="h-5 w-5" />
          </Button>
        </div>
        <ErrorBoundary name="Sidebar">
          <React.Profiler id="Sidebar" onRender={onProfilerRender}>
            <AgentInboxSidebar
              ref={ref}
              currentView={currentView}
              onViewChange={(view) => { setCurrentView(view); if (window.innerWidth < 768) setSidebarOpen(false); }}
              onNewChat={handleNewChat}
              onNewAgentChat={handleNewAgentChat}
              onManageLabels={onManageLabels}
              onOpenSettings={onOpenSettings}
              onShowKeyboardShortcuts={onShowKeyboardShortcuts}
              isCreatingChat={isCreatingChat}
              labels={labels}
              chatCounts={chatCounts}
              chats={chats}
              selectedChatId={selectedChatId}
              focusedIndex={focusedIndex}
              isLoadingChats={isLoadingChats}
              onSelectChat={onSelectChat}
              onRenameChat={onRenameChat}
              onBulkOperate={onBulkOperate}
              isBulkOperating={isBulkOperating}
              isCollapsed={sidebarCollapsed && !isMobile}
              onToggleCollapsed={handleToggleSidebarCollapsed}
              onClearArchived={onClearArchived}
              isClearingArchived={isClearingArchived}
              onDeselectChat={onDeselectChat}
            />
          </React.Profiler>
        </ErrorBoundary>
      </SidebarShell>

      {/* Resize Handle - Desktop only */}
      {!isMobile && !sidebarCollapsed && (
        <div
          role="separator"
          aria-orientation="vertical"
          aria-label="Resize sidebar"
          className={`hidden lg:flex items-center justify-center w-3 cursor-col-resize group shrink-0 ${
            isSidebarResizing ? "bg-indigo-500/10" : "hover:bg-white/5"
          }`}
          onMouseDown={handleResizeStart}
        >
          <div className={`w-px h-8 rounded-full transition-colors ${
            isSidebarResizing ? "bg-indigo-500" : "bg-white/20 group-hover:bg-white/40"
          }`} />
        </div>
      )}
    </>
  );
}));
