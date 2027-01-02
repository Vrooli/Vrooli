import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { Settings } from "lucide-react";
import { useEffect, useState } from "react";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { useHealthIssueCount } from "../lib/hooks";
import type { ChangeGroupAPI, SyncStatusResponse } from "../lib/api";
import { SettingsTabLayout } from "./SettingsTabLayout";
import { SettingsTabCredentials } from "./SettingsTabCredentials";
import { SettingsTabHealth } from "./SettingsTabHealth";
import { SettingsTabIntegrations } from "./SettingsTabIntegrations";
import { SettingsTabStorage } from "./SettingsTabStorage";
import { SettingsTabGrouping } from "./SettingsTabGrouping";
import { SettingsTabPrecommit } from "./SettingsTabPrecommit";
import type { LayoutPreset, LayoutSection } from "./LayoutSettingsModal";
import type { GroupingRule } from "./FileList";

export type SettingsTab = "layout" | "grouping" | "credentials" | "integrations" | "precommit" | "notifications" | "health" | "storage";

interface SettingsModalProps {
  isOpen: boolean;
  repoDir?: string;
  repoId?: string | null;
  syncStatus?: SyncStatusResponse;
  preset: LayoutPreset;
  primaryPanel: LayoutSection;
  onChangePreset: (preset: LayoutPreset) => void;
  onChangePrimary: (panel: LayoutSection) => void;
  onResetLayout: () => void;
  groupingEnabled: boolean;
  onToggleGrouping: () => void;
  groupingRules: GroupingRule[];
  onChangeGroupingRules: (rules: GroupingRule[]) => void;
  contractGroups?: ChangeGroupAPI[];
  onClose: () => void;
  initialTab?: SettingsTab;
}

const tabLabels: Record<SettingsTab, string> = {
  layout: "Layout",
  grouping: "Grouping",
  credentials: "Credentials",
  integrations: "Integrations",
  precommit: "Precommit",
  notifications: "Notifications",
  health: "Health",
  storage: "Storage",
};

export function SettingsModal({
  isOpen,
  repoDir,
  repoId,
  syncStatus,
  preset,
  primaryPanel,
  onChangePreset,
  onChangePrimary,
  onResetLayout,
  groupingEnabled,
  onToggleGrouping,
  groupingRules,
  onChangeGroupingRules,
  contractGroups,
  onClose,
  initialTab = "layout",
}: SettingsModalProps) {
  const isMobile = useMediaQuery("(max-width: 639px), (max-width: 939px) and (max-height: 480px)");
  const [activeTab, setActiveTab] = useState<SettingsTab>(initialTab);
  const healthIssueCount = useHealthIssueCount(repoId);

  useEffect(() => {
    if (isOpen && healthIssueCount > 0) setActiveTab("health");
  }, [isOpen, healthIssueCount]);

  if (!isOpen) return null;

  const remoteUrl = syncStatus?.remote_url;
  const hasUpstream = syncStatus?.has_upstream ?? false;
  const content = (
    <>
      {repoDir && <p className="mb-4 text-xs text-slate-500">Repo: {repoDir}</p>}
      {activeTab === "layout" && <SettingsTabLayout preset={preset} primaryPanel={primaryPanel} onChangePreset={onChangePreset} onChangePrimary={onChangePrimary} onReset={onResetLayout} isMobile={isMobile} />}
      {activeTab === "grouping" && <SettingsTabGrouping groupingEnabled={groupingEnabled} onToggleGrouping={onToggleGrouping} rules={groupingRules} onChangeRules={onChangeGroupingRules} isMobile={isMobile} contractGroups={contractGroups} />}
      {activeTab === "credentials" && <SettingsTabCredentials remoteUrl={remoteUrl} hasUpstream={hasUpstream} isMobile={isMobile} repoId={repoId} />}
      {activeTab === "integrations" && <SettingsTabIntegrations isMobile={isMobile} repoId={repoId} />}
      {activeTab === "precommit" && <SettingsTabPrecommit isMobile={isMobile} repoId={repoId} />}
      {activeTab === "notifications" && <AppNotificationSettings />}
      {activeTab === "health" && <SettingsTabHealth isMobile={isMobile} repoId={repoId} />}
      {activeTab === "storage" && <SettingsTabStorage isMobile={isMobile} repoId={repoId} />}
    </>
  );

  return (
    <ResponsiveDialog
      open={isOpen}
      onClose={onClose}
      title={<span className="inline-flex items-center gap-2"><Settings className="h-4 w-4 text-app-muted-foreground" />Settings</span>}
      ariaLabel="Settings"
      closeLabel="Close settings"
      size="lg"
      subheader={
        <>
          {repoDir && <p className="px-4 pt-3 text-xs text-slate-500">Repo: {repoDir}</p>}
          <nav aria-label="Settings sections" className="flex overflow-x-auto px-4">
            {(Object.keys(tabLabels) as SettingsTab[]).map((tab) => (
              <button
                key={tab}
                type="button"
                aria-current={activeTab === tab ? "page" : undefined}
                onClick={() => setActiveTab(tab)}
                className={`whitespace-nowrap border-b-2 px-4 py-3 text-sm font-medium transition-colors ${activeTab === tab ? "border-blue-400 text-blue-400" : "border-transparent text-app-muted-foreground hover:text-slate-200"}`}
              >
                {tabLabels[tab]}
                {tab === "health" && healthIssueCount > 0 && (
                  <span className="ml-1.5 inline-flex items-center justify-center rounded-full bg-app-warning/20 px-1.5 py-0.5 text-[10px] font-semibold leading-none text-amber-300" aria-label={`${healthIssueCount} health ${healthIssueCount === 1 ? "issue" : "issues"} need attention`}>
                    {healthIssueCount}
                  </span>
                )}
              </button>
            ))}
          </nav>
        </>
      }
      contentClassName="min-h-[300px] px-4 py-4"
      footer={<OverlayActionBar actions={[{ id: "done", label: "Done", onSelect: onClose, primary: true }]} />}
    >
      {content}
    </ResponsiveDialog>
  );
}
