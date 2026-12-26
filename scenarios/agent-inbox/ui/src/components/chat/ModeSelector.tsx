import { useState } from "react";
import { Bot, MessageSquare, ChevronDown, Settings } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger } from "@vrooli/react-component-library/Popover/1";

export type ChatMode = "llm" | "agent";

interface ModeSelectorProps {
  /** Current selected mode */
  mode: ChatMode;
  /** Called when mode changes */
  onModeChange: (mode: ChatMode) => void;
  /** Whether the selector is disabled */
  disabled?: boolean;
  /** Whether the chat is currently in agent mode (prevents switching) */
  isAgentActive?: boolean;
  /** Open settings focused on agent tab */
  onOpenAgentSettings?: () => void;
  /** Open the attach run modal */
  onOpenAttachModal?: () => void;
}

// Define mode options as a tuple to ensure at least one element
const DEFAULT_MODE = {
  value: "llm" as const,
  label: "LLM",
  description: "Chat with AI using LLM completion",
  icon: <MessageSquare className="h-4 w-4" />
};

const MODES: { value: ChatMode; label: string; description: string; icon: React.ReactNode }[] = [
  DEFAULT_MODE,
  {
    value: "agent",
    label: "Agent",
    description: "Agentic coding with tool access",
    icon: <Bot className="h-4 w-4" />
  }
];

/**
 * Mode selector dropdown for choosing between LLM and Agent modes.
 *
 * Used in both EmptyState (homepage) and ChatView (active chat).
 * The dropdown is rendered via a portal so it isn't clipped by
 * ancestor overflow containers.
 */
export function ModeSelector({
  mode,
  onModeChange,
  disabled = false,
  isAgentActive = false,
  onOpenAgentSettings,
  onOpenAttachModal: _onOpenAttachModal,
}: ModeSelectorProps) {
  const [isOpen, setIsOpen] = useState(false);
  const handleSelectMode = (newMode: ChatMode) => {
    setIsOpen(false);
    onModeChange(newMode);
  };

  const currentMode = MODES.find((m) => m.value === mode) ?? DEFAULT_MODE;

  return (
    <div className="relative flex items-center gap-1">
      <Popover open={isOpen} onOpenChange={setIsOpen} placement="top-start" responsive="none">
        <PopoverTrigger asChild>
          <button
            type="button"
            disabled={disabled || isAgentActive}
            className={`
          flex items-center gap-1.5 px-2 py-1 rounded-md text-sm
          transition-colors duration-150
          ${disabled || isAgentActive
            ? "opacity-50 cursor-not-allowed"
            : "hover:bg-white/10 cursor-pointer"
          }
          ${mode === "agent" ? "text-blue-400" : "text-slate-400"}
        `}
            title={isAgentActive ? "Cannot change mode while agent is running" : `Mode: ${currentMode.label}`}
          >
            {currentMode.icon}
            <span className="hidden sm:inline">{currentMode.label}</span>
            {!isAgentActive && <ChevronDown className="h-3 w-3 opacity-50" />}
          </button>
        </PopoverTrigger>

        <PopoverContent className="mode-selector-popover w-64 p-0 bg-slate-900 border border-white/10 rounded-lg shadow-xl animate-in fade-in-0 zoom-in-95 duration-100" initialFocus="none">
          <div className="p-1">
            {MODES.map((option) => (
              <div
                key={option.value}
                className={`
                  flex items-center gap-1 rounded-md
                  ${mode === option.value ? "bg-white/10" : "hover:bg-white/5"}
                `}
              >
                <button
                  type="button"
                  onClick={() => handleSelectMode(option.value)}
                  className="flex-1 flex items-start gap-3 px-3 py-2 text-left transition-colors duration-150"
                >
                  <div className={`mt-0.5 ${mode === option.value ? "text-blue-400" : "text-slate-400"}`}>
                    {option.icon}
                  </div>
                  <div>
                    <div className={`font-medium ${mode === option.value ? "text-white" : "text-slate-300"}`}>
                      {option.label}
                    </div>
                    <div className="text-xs text-slate-400">{option.description}</div>
                  </div>
                </button>

                {option.value === "agent" && onOpenAgentSettings && (
                  <button
                    type="button"
                    onClick={(event) => {
                      event.stopPropagation();
                      setIsOpen(false);
                      onOpenAgentSettings();
                    }}
                    className="mr-1 p-1.5 rounded-md text-slate-400 hover:text-white hover:bg-white/10 transition-colors"
                    title="Open Agent settings"
                    aria-label="Open Agent settings"
                  >
                    <Settings className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>
            ))}
          </div>
          {mode === "agent" && (
            <div className="border-t border-white/10 px-3 py-2 text-xs text-slate-500">
              Agent mode uses claude-code for agentic coding tasks
            </div>
          )}
        </PopoverContent>
      </Popover>
    </div>
  );
}

export default ModeSelector;
