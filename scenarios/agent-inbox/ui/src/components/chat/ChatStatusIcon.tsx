/** Compact chat status and its anchored model or agent details. */

import { Bot, MessageSquare, StopCircle } from "lucide-react";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@vrooli/react-component-library/Popover/1";
import { Progress } from "@vrooli/react-component-library/Progress/1";
import type { AgentModeStatus, Model } from "../../lib/api";
import type { AgentMetric } from "./agent/AgentEventList";
import { MetricsDisplay, statusLabel, statusTextColor } from "./ChatStatusHelpers";

interface ChatStatusIconProps {
  chatMode: "llm" | "agent";
  model: string;
  models: Model[];
  isAgentActive: boolean;
  agentStatus?: AgentModeStatus | null;
  agentMetrics?: AgentMetric[];
  agentError?: { message: string; recovery?: string } | null;
  onStopAgent?: () => void;
}

export function ChatStatusIcon({
  chatMode,
  model,
  models,
  isAgentActive,
  agentStatus,
  agentMetrics,
  agentError,
  onStopAgent,
}: ChatStatusIconProps) {
  const currentModel = models.find((candidate) => candidate.id === model);
  const status = agentStatus?.status;
  const isRunning = status === "running" || status === "starting" || status === "pending";
  const hasProgress = isRunning && agentStatus?.progress_percent != null && agentStatus.progress_percent > 0;
  const progress = agentStatus?.progress_percent ?? 0;
  const hasError = !!agentError || (status === "failed" && !!agentStatus?.error_msg);
  const iconColor = isRunning
    ? "text-blue-400"
    : status === "complete"
      ? "text-green-400"
      : status === "failed" || status === "cancelled"
        ? "text-red-400"
        : status === "needs_review"
          ? "text-yellow-400"
          : "text-slate-400";
  const progressTone = status === "complete"
    ? "success"
    : status === "failed" || status === "cancelled"
      ? "danger"
      : status === "needs_review"
        ? "warning"
        : "accent";

  return (
    <Popover placement="bottom-start" responsive="none" restoreFocus={false}>
      <PopoverTrigger asChild>
        <button
          className={`relative rounded-md transition-colors hover:bg-white/10 ${chatMode === "agent" ? "p-0.5" : "p-1"} ${hasError ? "ring-1 ring-red-500/50" : ""}`}
          title={chatMode === "llm" ? "Chat info" : status ? `Agent: ${statusLabel(status)}` : "Agent mode"}
          data-testid="chat-status-icon"
        >
          {chatMode === "llm" ? (
            <MessageSquare className="h-4 w-4 text-slate-400" />
          ) : (
            <span className="relative grid h-7 w-7 place-items-center">
              {status && isAgentActive && (
                <Progress
                  value={hasProgress ? progress : isRunning ? 25 : 100}
                  max={100}
                  shape="circular"
                  mode={isRunning && !hasProgress ? "indeterminate" : "determinate"}
                  tone={progressTone}
                  showValue={false}
                  label={statusLabel(status)}
                  className={`agent-status-ring ${isRunning && !hasProgress ? "animate-spin" : ""}`}
                />
              )}
              <Bot className={`absolute h-4 w-4 ${iconColor}`} />
            </span>
          )}
        </button>
      </PopoverTrigger>
      <PopoverContent
        initialFocus="none"
        className={`agent-status-popover ${chatMode === "agent" ? "agent-status-popover--agent w-72 p-0" : "agent-status-popover--llm w-64 p-3"}`}
      >
        {chatMode === "llm" ? (
          <>
            <div className="mb-2 text-xs text-slate-500">LLM Mode</div>
            <div className="flex items-center gap-2">
              <Bot className="h-4 w-4 flex-shrink-0 text-indigo-400" />
              <div className="min-w-0">
                <div className="truncate text-sm font-medium text-white">{currentModel?.name || model}</div>
                {currentModel?.description && (
                  <div className="mt-0.5 line-clamp-2 text-xs text-slate-400">{currentModel.description}</div>
                )}
              </div>
            </div>
          </>
        ) : (
          <div className="space-y-3 p-3">
            <div className="flex items-center justify-between">
              <div className="text-xs text-slate-500">Agent Mode</div>
              {status && <span className={`text-xs font-medium ${statusTextColor(status)}`}>{statusLabel(status)}</span>}
            </div>
            {agentStatus?.phase && isRunning && <div className="text-xs text-slate-400">{agentStatus.phase}</div>}
            {isRunning && hasProgress && (
              <div>
                <Progress
                  value={progress}
                  max={100}
                  size="sm"
                  tone="accent"
                  showValue={false}
                  className="agent-inbox-progress"
                />
                <div className="mt-1 text-xs text-slate-500">{Math.round(progress)}%</div>
              </div>
            )}
            {agentMetrics && agentMetrics.length > 0 && <MetricsDisplay metrics={agentMetrics} />}
            {agentError && (
              <div className="rounded bg-red-500/10 p-2 text-xs text-red-400">
                {agentError.message}
                {agentError.recovery && <span className="mt-1 block text-slate-400">{agentError.recovery}</span>}
              </div>
            )}
            {status === "failed" && agentStatus?.error_msg && !agentError && (
              <div className="break-words rounded bg-red-500/10 p-2 text-xs text-red-400">{agentStatus.error_msg}</div>
            )}
            {isRunning && onStopAgent && (
              <button
                onClick={onStopAgent}
                className="flex w-full items-center justify-center gap-1.5 rounded-md bg-red-500/10 px-3 py-1.5 text-xs text-red-400 transition-colors hover:bg-red-500/20 hover:text-red-300"
              >
                <StopCircle className="h-3.5 w-3.5" />Stop Agent
              </button>
            )}
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}
