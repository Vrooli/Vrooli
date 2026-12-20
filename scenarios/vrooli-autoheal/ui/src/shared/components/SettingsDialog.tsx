// Settings Dialog - Configuration management for vrooli-autoheal
// [REQ:CONFIG-*]
import { useState, useEffect, useRef, useCallback, useMemo, type ChangeEvent } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  X,
  Settings,
  Save,
  AlertTriangle,
  Power,
  Zap,
  Clock,
  Database,
  CheckCircle,
  XCircle,
  Loader2,
} from "lucide-react";
import { Button, ModalContent, ModalOverlay } from "../ui/primitives";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { TabTrigger } from "../ui/composites";
import { useEscapeKey } from "../../hooks/useEscapeKey";
import {
  fetchConfig,
  fetchProtectedChecks,
  updateConfig,
  fetchDefaults,
  exportConfig,
  importConfig,
  setCheckEnabled,
  setCheckAutoHeal,
  bulkUpdateChecks,
  fetchChecks,
  fetchMonitoring,
  addScenario,
  removeScenario,
  setScenarioCritical,
  addResource,
  removeResource,
  type Config,
  type GlobalConfig,
} from "../../lib/api";
import {
  ChecksSettings,
  GeneralSettings,
  ImportExportSettings,
  MonitoringSettings,
  type CategoryIcon,
  type CheckWithConfig,
  type SettingsTab,
} from "./settings";

import { Input } from "@vrooli/react-component-library/Input/1";
interface SettingsDialogProps {
  isOpen: boolean;
  onClose: () => void;
  autoRefresh: boolean;
  onAutoRefreshChange: (enabled: boolean) => void;
}

export function SettingsDialog({
  isOpen,
  onClose,
  autoRefresh,
  onAutoRefreshChange,
}: SettingsDialogProps) {
  const queryClient = useQueryClient();
  const [activeTab, setActiveTab] = useState<SettingsTab>("general");
  const [localConfig, setLocalConfig] = useState<Config | null>(null);
  const [hasChanges, setHasChanges] = useState(false);
  const [expandedCategories, setExpandedCategories] = useState<Record<string, boolean>>({
    infrastructure: true,
    resource: true,
    system: true,
    scenario: true,
  });
  const [saveStatus, setSaveStatus] = useState<"idle" | "saving" | "saved" | "error">("idle");
  const [feedback, setFeedback] = useState<{ message: string; error?: boolean } | null>(null);
  const [resetConfirmationOpen, setResetConfirmationOpen] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const { data: config, isLoading: configLoading } = useQuery({
    queryKey: ["config"],
    queryFn: fetchConfig,
    enabled: isOpen,
  });

  const { data: defaults } = useQuery({
    queryKey: ["config-defaults"],
    queryFn: fetchDefaults,
    enabled: isOpen,
    staleTime: 60000,
  });

  const { data: checksMetadata } = useQuery({
    queryKey: ["checks-metadata"],
    queryFn: fetchChecks,
    enabled: isOpen,
    staleTime: 60000,
  });

  const { data: protectedChecks } = useQuery({
    queryKey: ["protected-checks"],
    queryFn: fetchProtectedChecks,
    enabled: isOpen,
    staleTime: 30000,
  });

  const { data: monitoring, isLoading: monitoringLoading } = useQuery({
    queryKey: ["monitoring"],
    queryFn: fetchMonitoring,
    enabled: isOpen,
    staleTime: 30000,
  });

  useEffect(() => {
    if (config && !localConfig) {
      setLocalConfig(config);
    }
  }, [config, localConfig]);

  useEffect(() => {
    if (!isOpen) {
      setLocalConfig(null);
      setHasChanges(false);
      setSaveStatus("idle");
    }
  }, [isOpen]);

  const saveMutation = useMutation({
    mutationFn: updateConfig,
    onSuccess: () => {
      setSaveStatus("saved");
      setHasChanges(false);
      queryClient.invalidateQueries({ queryKey: ["config"] });
      setTimeout(() => setSaveStatus("idle"), 2000);
    },
    onError: () => {
      setSaveStatus("error");
      setTimeout(() => setSaveStatus("idle"), 3000);
    },
  });

  const toggleEnabledMutation = useMutation({
    mutationFn: ({ checkId, enabled }: { checkId: string; enabled: boolean }) =>
      setCheckEnabled(checkId, enabled),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["config"] });
    },
  });

  const toggleAutoHealMutation = useMutation({
    mutationFn: ({ checkId, autoHeal }: { checkId: string; autoHeal: boolean }) =>
      setCheckAutoHeal(checkId, autoHeal),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["config"] });
    },
  });

  const bulkMutation = useMutation({
    mutationFn: bulkUpdateChecks,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["config"] });
    },
  });

  const addScenarioMutation = useMutation({
    mutationFn: ({ name, critical }: { name: string; critical: boolean }) => addScenario(name, critical),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["monitoring"] });
    },
  });

  const removeScenarioMutation = useMutation({
    mutationFn: (name: string) => removeScenario(name),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["monitoring"] });
    },
  });

  const setCriticalMutation = useMutation({
    mutationFn: ({ name, critical }: { name: string; critical: boolean }) => setScenarioCritical(name, critical),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["monitoring"] });
    },
  });

  const addResourceMutation = useMutation({
    mutationFn: (name: string) => addResource(name),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["monitoring"] });
    },
  });

  const removeResourceMutation = useMutation({
    mutationFn: (name: string) => removeResource(name),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["monitoring"] });
    },
  });

  const updateGlobalConfig = useCallback(
    (key: keyof GlobalConfig, value: number) => {
      if (!localConfig) return;
      setLocalConfig({
        ...localConfig,
        global: { ...localConfig.global, [key]: value },
      });
      setHasChanges(true);
    },
    [localConfig]
  );

  const handleSave = useCallback(() => {
    if (!localConfig) return;
    setSaveStatus("saving");
    saveMutation.mutate(localConfig);
  }, [localConfig, saveMutation]);

  const handleExport = useCallback(async () => {
    try {
      const blob = await exportConfig();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = "autoheal-config.json";
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
    } catch {
      setFeedback({ message: "Failed to export configuration.", error: true });
    }
  }, []);

  const handleImport = useCallback(
    async (e: ChangeEvent<HTMLInputElement>) => {
      const file = e.target.files?.[0];
      if (!file) return;

      try {
        const text = await file.text();
        const result = await importConfig(text);
        if (result.success) {
          setLocalConfig(result.config);
          queryClient.invalidateQueries({ queryKey: ["config"] });
          setFeedback({ message: "Configuration imported successfully." });
        }
      } catch {
        setFeedback({ message: "Failed to import configuration. Check the file format.", error: true });
      }

      if (fileInputRef.current) {
        fileInputRef.current.value = "";
      }
    },
    [queryClient]
  );

  const handleReset = useCallback(() => {
    if (!defaults) return;
    setResetConfirmationOpen(true);
  }, [defaults]);

  const applyReset = useCallback(() => {
    if (!defaults) return;

    const resetConfig: Config = {
      version: "1.0",
      global: defaults.global,
      checks: {},
      ui: defaults.ui,
    };
    setLocalConfig(resetConfig);
    setHasChanges(true);
  }, [defaults]);

  const checksByCategory = useMemo(() => {
    if (!checksMetadata || !config) return {};

    const groups: Record<string, CheckWithConfig[]> = {
      infrastructure: [],
      resource: [],
      system: [],
      scenario: [],
    };

    const configChecks = config.checks || {};
    const defaultChecks = defaults?.checks || {};
    const protectedCheckReasons = protectedChecks?.checks || {};

    for (const check of checksMetadata) {
      const category = check.category || "system";
      const checkConfig = configChecks[check.id] || {};
      const defaultConfig = defaultChecks[check.id];
      const protectionReason = protectedCheckReasons[check.id];

      const enriched: CheckWithConfig = {
        ...check,
        protectionReason,
        config: {
          enabled: protectionReason ? true : checkConfig.enabled ?? defaultConfig?.enabled ?? true,
          autoHeal: protectionReason ? true : checkConfig.autoHeal ?? defaultConfig?.autoHeal ?? false,
        },
      };

      if (groups[category]) {
        groups[category].push(enriched);
      } else {
        const fallbackGroup = groups.system;
        if (fallbackGroup) {
          fallbackGroup.push(enriched);
        }
      }
    }

    return groups;
  }, [checksMetadata, config, defaults, protectedChecks]);

  const toggleCategory = useCallback((category: string) => {
    setExpandedCategories((prev) => ({
      ...prev,
      [category]: !prev[category],
    }));
  }, []);

  useEscapeKey(onClose, isOpen);

  if (!isOpen) return null;

  const categoryLabels: Record<string, string> = {
    infrastructure: "Infrastructure",
    resource: "Resources",
    system: "System",
    scenario: "Scenarios",
  };

  const categoryIcons: Record<string, CategoryIcon> = {
    infrastructure: Power,
    resource: Database,
    system: Clock,
    scenario: Zap,
  };

  return (
    <ModalOverlay onDismiss={onClose}>
      <ModalContent size="lg" data-testid="settings-dialog">
        <div className="flex items-center justify-between border-b border-border-default/70 px-4 py-3 sm:px-6 sm:py-4">
          <div className="flex items-center gap-3">
            <Settings className="text-accent-primary" size={24} />
            <h2 className="text-xl font-semibold">Settings</h2>
          </div>
          <Button
            onClick={onClose}
            variant="outline"
            size="icon"
            className="text-text-muted hover:text-text-primary"
            data-testid="settings-close"
          >
            <X size={20} />
          </Button>
        </div>

        <div className="flex overflow-x-auto border-b border-border-default/70 px-3 sm:px-6">
          {[
            { id: "general", label: "General" },
            { id: "checks", label: "Health Checks" },
            { id: "monitoring", label: "Monitoring" },
            { id: "import-export", label: "Import / Export" },
          ].map((tab) => (
            <TabTrigger
              key={tab.id}
              onClick={() => setActiveTab(tab.id as SettingsTab)}
              active={activeTab === tab.id}
              size="regular"
              className="shrink-0 whitespace-nowrap"
            >
              {tab.label}
            </TabTrigger>
          ))}
        </div>

        <div className="min-w-0 overflow-x-hidden overflow-y-auto p-4 sm:p-6 max-h-[calc(90vh_-_180px)]">
          {feedback && <p role={feedback.error ? "alert" : "status"} className={feedback.error ? "mb-3 text-sm text-accent-danger" : "mb-3 text-sm text-accent-success"}>{feedback.message}</p>}
          {configLoading ? (
            <div className="flex items-center justify-center py-12">
              <Loader2 className="animate-spin text-accent-primary" size={32} />
            </div>
          ) : activeTab === "general" ? (
            <GeneralSettings
              config={localConfig}
              defaults={defaults}
              onChange={updateGlobalConfig}
              autoRefresh={autoRefresh}
              onAutoRefreshChange={onAutoRefreshChange}
            />
          ) : activeTab === "checks" ? (
            <ChecksSettings
              checksByCategory={checksByCategory}
              expandedCategories={expandedCategories}
              toggleCategory={toggleCategory}
              categoryLabels={categoryLabels}
              categoryIcons={categoryIcons}
              onToggleEnabled={(checkId, enabled) => toggleEnabledMutation.mutate({ checkId, enabled })}
              onToggleAutoHeal={(checkId, autoHeal) => toggleAutoHealMutation.mutate({ checkId, autoHeal })}
              onBulkUpdate={(action) => bulkMutation.mutate(action)}
              isUpdating={toggleEnabledMutation.isPending || toggleAutoHealMutation.isPending || bulkMutation.isPending}
            />
          ) : activeTab === "monitoring" ? (
            <MonitoringSettings
              monitoring={monitoring}
              isLoading={monitoringLoading}
              onAddScenario={(name, critical) => addScenarioMutation.mutate({ name, critical })}
              onRemoveScenario={(name) => removeScenarioMutation.mutate(name)}
              onSetCritical={(name, critical) => setCriticalMutation.mutate({ name, critical })}
              onAddResource={(name) => addResourceMutation.mutate(name)}
              onRemoveResource={(name) => removeResourceMutation.mutate(name)}
              isUpdating={
                addScenarioMutation.isPending ||
                removeScenarioMutation.isPending ||
                setCriticalMutation.isPending ||
                addResourceMutation.isPending ||
                removeResourceMutation.isPending
              }
            />
          ) : (
            <ImportExportSettings
              onExport={handleExport}
              onImport={() => fileInputRef.current?.click()}
              onReset={handleReset}
              config={localConfig}
            />
          )}
        </div>

        <div className="flex flex-col gap-3 border-t border-border-default/70 px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-6 sm:py-4">
          <div className="text-sm text-text-muted sm:min-h-5">
            {hasChanges && (
              <span className="flex items-center gap-2 text-accent-warning">
                <AlertTriangle size={16} />
                Unsaved changes
              </span>
            )}
            {saveStatus === "saved" && (
              <span className="flex items-center gap-2 text-accent-success">
                <CheckCircle size={16} />
                Saved successfully
              </span>
            )}
            {saveStatus === "error" && (
              <span className="flex items-center gap-2 text-accent-danger">
                <XCircle size={16} />
                Failed to save
              </span>
            )}
          </div>
          <div className="flex w-full gap-3 sm:w-auto">
            <Button variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button
              onClick={handleSave}
              disabled={!hasChanges || saveStatus === "saving"}
              data-testid="settings-save"
              className="ml-auto sm:ml-0"
            >
              {saveStatus === "saving" ? (
                <>
                  <Loader2 className="mr-2 animate-spin" size={16} />
                  Saving...
                </>
              ) : (
                <>
                  <Save className="mr-2" size={16} />
                  Save Changes
                </>
              )}
            </Button>
          </div>
        </div>

        <Input ref={fileInputRef} type="file" accept=".json" onChange={handleImport} className="hidden" />
      </ModalContent>
      <AlertDialog
        open={resetConfirmationOpen}
        title="Reset all settings?"
        description="All settings will return to their defaults. This cannot be undone."
        destructive
        confirmLabel="Reset settings"
        onConfirm={() => { applyReset(); setResetConfirmationOpen(false); }}
        onCancel={() => setResetConfirmationOpen(false)}
      />
    </ModalOverlay>
  );
}

export default SettingsDialog;
