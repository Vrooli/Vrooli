import type { DraftControls } from "./settings/LocalDrafts";
import { useMemo } from "react";
import type { ComponentType } from "react";
import type { SessionInfo } from "../api/sessions";
import type { InstallOutcome } from "../api/capabilities";
import type { Machine } from "../api/machines";
import { useSettingsTabs, DEFAULT_SETTINGS_TAB, SETTINGS_TAB_IDS, type SettingsTabId } from "./settings/settingsTabRegistry";
import AccountSection from "./settings/AccountSection";
import DevicesSection from "./settings/DevicesSection";
import GroupTemplatesPanel from "./settings/GroupTemplatesPanel";
import HandoffRulesPanel from "./settings/HandoffRulesPanel";
import IntegrationsSection from "./settings/IntegrationsSection";
import NewPaneDefaultsSection from "./settings/NewPaneDefaultsSection";
import NotificationsSection from "./settings/NotificationsSection";
import PhoneSection from "./settings/PhoneSection";
import SessionManagementSection from "./settings/SessionManagementSection";
import ShortcutProfilesSection from "./settings/ShortcutProfilesSection";
import SnippetsPanel from "./settings/SnippetsPanel";
import TtsSettingsSection from "./settings/TtsSettingsSection";
import VoiceInputSection from "./settings/VoiceInputSection";
import WorkspaceSection from "./settings/WorkspaceSection";

type SettingsSectionComponent = ComponentType<DraftControls & {
  sessions: Array<{ session: SessionInfo }>;
  onDeleteSession: (id: string) => void;
  onRequestClose: () => void;
  open: boolean;
  onStartSessionForMachine?: (machine: Machine) => void;
  onInstallCapability?: (capabilityID: string, target: Machine["target"]) => Promise<InstallOutcome>;
}>;

const SECTION_COMPONENTS: Record<SettingsTabId, SettingsSectionComponent> = {
  account: AccountSection as SettingsSectionComponent,
  phone: PhoneSection as SettingsSectionComponent,
  devices: DevicesSection as SettingsSectionComponent,
  sessions: SessionManagementSection,
  workspace: WorkspaceSection as SettingsSectionComponent,
  "voice-input": VoiceInputSection as SettingsSectionComponent,
  "voice-output": TtsSettingsSection as SettingsSectionComponent,
  shortcuts: ShortcutProfilesSection as SettingsSectionComponent,
  "new-pane-defaults": NewPaneDefaultsSection as SettingsSectionComponent,
  templates: GroupTemplatesPanel as SettingsSectionComponent,
  snippets: SnippetsPanel as SettingsSectionComponent,
  "handoff-rules": HandoffRulesPanel as SettingsSectionComponent,
  integrations: IntegrationsSection as SettingsSectionComponent,
  notifications: NotificationsSection as SettingsSectionComponent,
};

export interface SettingsPageProps extends DraftControls {
  section?: string;
  sessions: Array<{ session: SessionInfo }>;
  onDeleteSession: (id: string) => void;
  onRequestClose: () => void;
  onStartSessionForMachine?: (machine: Machine) => void;
  onInstallCapability?: (capabilityID: string, target: Machine["target"]) => Promise<InstallOutcome>;
}

export default function SettingsPage({
  composerDraft,
  onOpenComposer,
  section,
  sessions,
  onDeleteSession,
  onRequestClose,
  onStartSessionForMachine,
  onInstallCapability,
}: SettingsPageProps) {
  const settingsTabs = useSettingsTabs();
  const activeId = (SETTINGS_TAB_IDS as readonly string[]).includes(section ?? "")
    ? section as SettingsTabId
    : DEFAULT_SETTINGS_TAB;
  const activeDefinition = useMemo(
    () => settingsTabs.find((tab) => tab.id === activeId) ?? settingsTabs[0],
    [activeId, settingsTabs],
  );
  const Section = SECTION_COMPONENTS[activeDefinition?.id ?? DEFAULT_SETTINGS_TAB];
  return (
    <div data-testid="settings-page" className="flex h-full min-h-0 flex-col overflow-hidden bg-wc-surface-base">
      <div className="flex min-h-11 shrink-0 items-center border-b border-wc-default px-4">
        <h2 className="truncate text-sm font-semibold text-wc-text-primary">{activeDefinition?.label}</h2>
      </div>
      <div key={activeDefinition?.id ?? DEFAULT_SETTINGS_TAB} className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
        <Section
          composerDraft={composerDraft}
          onOpenComposer={onOpenComposer}
          sessions={sessions}
          onDeleteSession={onDeleteSession}
          onRequestClose={onRequestClose}
          open
          onStartSessionForMachine={onStartSessionForMachine}
          onInstallCapability={onInstallCapability}
        />
      </div>
    </div>
  );
}
