import { useState } from "react";
import { AlertTriangle } from "lucide-react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import type { AgentModeSettings } from "../../hooks/useAgentSettings";
import { AgentStartForm } from "./AgentStartForm";

interface AgentStartModalProps {
  isOpen: boolean;
  onClose: () => void;
  onStart: (config: AgentStartConfig) => void;
  defaultSettings: AgentModeSettings;
  isLoading?: boolean;
  error?: { message: string; recovery?: string } | null;
}

export interface AgentStartConfig {
  project_path: string;
}

/**
 * Modal for configuring agent mode settings before starting.
 * Shows runner selection, project path, and optional overrides.
 */
export function AgentStartModal({
  isOpen,
  onClose,
  onStart,
  defaultSettings,
  isLoading = false,
  error = null
}: AgentStartModalProps) {
  const [projectPath, setProjectPath] = useState(defaultSettings.defaultProjectPath);

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    onStart({
      project_path: projectPath,
    });
  };

  const handleUseDefaults = () => {
    if (!defaultSettings.defaultProjectPath) return;
    onStart({
      project_path: defaultSettings.defaultProjectPath,
    });
  };

  return (
    <ResponsiveDialog
      open={isOpen}
      onOpenChange={(open) => { if (!open) onClose(); }}
      title="Start Agent Mode"
      closeLabel="Close agent setup"
      size="sm"
      contentPadding="none"
      footer={
        <div className="flex w-full items-center justify-between gap-3">
          {defaultSettings.defaultProjectPath ? (
            <button
              type="button"
              onClick={handleUseDefaults}
              disabled={isLoading}
              className="px-4 py-2 rounded-lg text-sm font-medium text-zinc-300 hover:text-white hover:bg-zinc-700 transition-colors disabled:opacity-50"
            >
              Use Defaults
            </button>
          ) : <span />}
          <div className="flex gap-2">
            <button
              type="button"
              onClick={onClose}
              disabled={isLoading}
              className="px-4 py-2 rounded-lg text-sm font-medium text-zinc-300 hover:text-white hover:bg-zinc-700 transition-colors disabled:opacity-50"
            >
              Cancel
            </button>
            <button
              type="submit"
              form="agent-start-form"
              disabled={isLoading || !projectPath}
              className="px-4 py-2 rounded-lg text-sm font-medium bg-blue-600 text-white hover:bg-blue-500 transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
            >
              {isLoading ? "Starting..." : "Start Agent"}
            </button>
          </div>
        </div>
      }
    >
        <AgentStartForm
          projectPath={projectPath}
          onProjectPathChange={setProjectPath}
          onSubmit={handleSubmit}
        />

        {error && (
          <div className="mx-6 mb-2 flex items-start gap-2 rounded-lg bg-red-500/10 border border-red-500/20 p-3">
            <AlertTriangle className="h-4 w-4 text-red-400 mt-0.5 shrink-0" />
            <div className="text-sm">
              <p className="text-red-400">{error.message}</p>
              {error.recovery && <p className="text-zinc-400 mt-1 text-xs">{error.recovery}</p>}
            </div>
          </div>
        )}
    </ResponsiveDialog>
  );
}

export default AgentStartModal;
