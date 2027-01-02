import {
  Plus,
  Settings,
  Loader2,
  Keyboard,
  PanelLeft,
} from "lucide-react";
import { Tooltip, TooltipContent, TooltipTrigger } from "@vrooli/react-component-library/Tooltip/1";
import { navItems } from "./types";
import type { SidebarProps } from "./types";

type CollapsedSidebarProps = Pick<
  SidebarProps,
  | "onToggleCollapsed"
  | "onNewChat"
  | "isCreatingChat"
  | "currentView"
  | "onViewChange"
  | "chatCounts"
  | "onShowKeyboardShortcuts"
  | "onOpenSettings"
>;

export function CollapsedSidebar({
  onToggleCollapsed,
  onNewChat,
  isCreatingChat,
  currentView,
  onViewChange,
  chatCounts,
  onShowKeyboardShortcuts,
  onOpenSettings,
}: CollapsedSidebarProps) {
  return (
    <aside
      className="hidden lg:flex w-16 border-r border-white/10 flex-col bg-slate-950 shrink-0 h-full"
      data-testid="sidebar-collapsed"
    >
      {/* Expand button */}
      <div className="p-2 border-b border-white/10 shrink-0">
        <Tooltip placement="end" delay={300}><TooltipTrigger asChild>
          <button
            onClick={onToggleCollapsed}
            className="w-full p-2.5 rounded-lg text-slate-400 hover:text-white hover:bg-white/10 transition-colors flex items-center justify-center"
            data-testid="expand-sidebar-button"
          >
            <PanelLeft className="h-5 w-5" />
          </button>
        </TooltipTrigger><TooltipContent>Expand sidebar</TooltipContent></Tooltip>
      </div>

      {/* New Chat button */}
      <div className="p-2 border-b border-white/10 shrink-0">
        <Tooltip placement="end" delay={300}><TooltipTrigger asChild>
          <button
            onClick={onNewChat}
            disabled={isCreatingChat}
            className="w-full p-2.5 rounded-lg bg-app-primary hover:bg-indigo-500 disabled:opacity-50 transition-colors flex items-center justify-center"
            data-testid="new-chat-button-collapsed"
          >
            {isCreatingChat ? (
              <Loader2 className="h-5 w-5 animate-spin text-white" />
            ) : (
              <Plus className="h-5 w-5 text-white" />
            )}
          </button>
        </TooltipTrigger><TooltipContent>New Chat</TooltipContent></Tooltip>
      </div>

      {/* Navigation Icons */}
      <div className="p-2 border-b border-white/10 shrink-0 flex flex-col gap-1">
        {navItems.map(({ id, label, icon: Icon }) => {
          const count = chatCounts?.[id];
          const isActive = currentView === id;

          return (
            <Tooltip placement="end" delay={300}><TooltipTrigger asChild>
              <button
                onClick={() => onViewChange(id)}
                className={`relative w-full p-2.5 rounded-lg transition-colors flex items-center justify-center ${
                  isActive
                    ? "bg-white/10 text-white"
                    : "text-slate-400 hover:text-white hover:bg-white/5"
                }`}
                data-testid={`nav-${id}-collapsed`}
              >
                <Icon className={`h-5 w-5 ${isActive && id === "starred" ? "text-yellow-400" : ""}`} />
                {count !== undefined && count > 0 && (
                  <span className="absolute -top-0.5 -right-0.5 min-w-[16px] h-4 px-1 text-[10px] font-medium bg-indigo-500 text-white rounded-full flex items-center justify-center">
                    {count > 99 ? "99+" : count}
                  </span>
                )}
              </button>
            </TooltipTrigger><TooltipContent>{`${label}${count ? ` (${count})` : ""}`}</TooltipContent></Tooltip>
          );
        })}
      </div>

      {/* Spacer */}
      <div className="flex-1" />

      {/* Footer Icons */}
      <div className="p-2 border-t border-white/10 shrink-0 flex flex-col gap-1">
        <Tooltip placement="end" delay={300}><TooltipTrigger asChild>
          <button
            onClick={onShowKeyboardShortcuts}
            className="w-full p-2.5 rounded-lg text-slate-500 hover:text-white hover:bg-white/10 transition-colors flex items-center justify-center"
            data-testid="sidebar-shortcuts-button-collapsed"
          >
            <Keyboard className="h-5 w-5" />
          </button>
        </TooltipTrigger><TooltipContent>Keyboard shortcuts</TooltipContent></Tooltip>
        <Tooltip placement="end" delay={300}><TooltipTrigger asChild>
          <button
            onClick={onOpenSettings}
            className="w-full p-2.5 rounded-lg text-slate-500 hover:text-white hover:bg-white/10 transition-colors flex items-center justify-center"
            data-testid="sidebar-settings-button-collapsed"
          >
            <Settings className="h-5 w-5" />
          </button>
        </TooltipTrigger><TooltipContent>Settings</TooltipContent></Tooltip>
      </div>
    </aside>
  );
}
