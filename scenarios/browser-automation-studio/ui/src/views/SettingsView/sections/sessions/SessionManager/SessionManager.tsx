import { Settings } from 'lucide-react';
import { useCallback, useEffect, useMemo, useState } from 'react';
import type { BrowserProfile } from '@/domains/recording/types/types';
import { SessionSidebar } from './SessionSidebar';
import { isSettingsSection, type SectionId } from './sessionSidebarConfig';
import { useProfileSettings } from './hooks/settings';
import { useSessionPersistence } from './hooks/persistence';
import { useProfileBoundResources, type UseProfileBoundResourcesReturn } from './hooks/resources';
import { PresetsSection, FingerprintSection, BehaviorSection, AntiDetectionSection, ProxySection, ExtraHeadersSection } from '../settings';
import { CookiesTable } from '../storage/CookiesTable';
import { LocalStorageTable } from '../storage/LocalStorageTable';
import { ServiceWorkersTable } from '../storage/ServiceWorkersTable';
import { HistoryTable } from '../storage/HistoryTable';
import { HistorySettings } from '../storage/HistorySettings';
import { TabsTable } from '../storage/TabsTable';
import { ClearAllConfirmationModal, type ClearAllTarget } from './ClearAllConfirmationModal';
import { StorageSectionWrapper } from './StorageSectionWrapper';
import { SessionFooterStats } from './SessionFooterStats';
import { useConfirmDialog } from '@hooks/useConfirmDialog';
import { ConfirmDialog } from '@shared/ui/ConfirmDialog';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';

/**
 * Maps storage sections to their corresponding resource key.
 * Settings sections (presets, fingerprint, etc.) have no associated resource.
 */
type StorageResourceKey = 'storage' | 'serviceWorkers' | 'history' | 'tabs';
const SECTION_RESOURCE_MAP: Partial<Record<SectionId, StorageResourceKey>> = {
  'cookies': 'storage',
  'local-storage': 'storage',
  'service-workers': 'serviceWorkers',
  'history': 'history',
  'tabs': 'tabs',
};

/** Get the resource for a section, if any */
function getResourceForSection(
  section: SectionId,
  resources: UseProfileBoundResourcesReturn
): { fetch: () => Promise<void>; clear: () => void } | null {
  const key = SECTION_RESOURCE_MAP[section];
  return key ? resources[key] : null;
}

interface SessionManagerProps {
  profileId: string;
  profileName: string;
  initialProfile?: BrowserProfile;
  hasStorageState?: boolean;
  /** Section to open when the dialog first opens */
  initialSection?: SectionId;
  onSave: (profile: BrowserProfile) => Promise<void>;
  onClose: () => void;
}

export function SessionManager({
  profileId,
  profileName,
  initialProfile,
  hasStorageState,
  initialSection = 'presets',
  onSave,
  onClose,
}: SessionManagerProps) {
  // Navigation state (inlined - useSessionNavigation was trivially simple)
  const [activeSection, setActiveSection] = useState<SectionId>(initialSection);

  // Domain hooks - each manages a specific concern
  const settings = useProfileSettings({ initialProfile });
  const persistence = useSessionPersistence({ settings, onSave });
  const resources = useProfileBoundResources({ profileId });

  // Fetch data for initial section on mount.
  // NOTE: We intentionally use an empty dependency array here. Section changes
  // after mount are handled by handleSectionChange, not this effect.
  useEffect(() => {
    const resource = getResourceForSection(activeSection, resources);
    if (resource) {
      void resource.fetch();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Handle section changes with fetch/clear logic.
  // This approach avoids the infinite loop that occurred when resource objects
  // (which change on every state update) were in the useEffect dependency array.
  const handleSectionChange = useCallback(
    (newSection: SectionId) => {
      // Skip if navigating to same section
      if (activeSection === newSection) return;

      // Clear old section's data
      const oldResource = getResourceForSection(activeSection, resources);
      if (oldResource) {
        oldResource.clear();
      }

      // Change section
      setActiveSection(newSection);

      // Fetch new section's data
      const newResource = getResourceForSection(newSection, resources);
      if (newResource) {
        void newResource.fetch();
      }
    },
    [activeSection, resources]
  );

  // Determine if there's an active session (service workers data has a non-empty session_id)
  const hasActiveSession = !!resources.serviceWorkers.data?.session_id;

  // Confirmation modal state for clear all operations
  const [confirmClearAll, setConfirmClearAll] = useState<ClearAllTarget | null>(null);

  // History settings modal state
  const [showHistorySettings, setShowHistorySettings] = useState(false);
  const { dialogState, requestConfirmation, close } = useConfirmDialog();

  // Get the deleting state for the current clear all target
  const clearAllDeleting = useMemo(() => {
    if (!confirmClearAll) return false;
    switch (confirmClearAll) {
      case 'history': return resources.history.deleting;
      case 'tabs': return resources.tabs.deleting;
      default: return resources.storage.deleting;
    }
  }, [confirmClearAll, resources.history.deleting, resources.tabs.deleting, resources.storage.deleting]);

  const handleConfirmClearAll = async () => {
    if (confirmClearAll === 'cookies') {
      await resources.storage.clearAllCookies();
    } else if (confirmClearAll === 'localStorage') {
      await resources.storage.clearAllLocalStorage();
    } else if (confirmClearAll === 'history') {
      await resources.history.clearAll();
    } else if (confirmClearAll === 'tabs') {
      await resources.tabs.clearAll();
    }
    setConfirmClearAll(null);
  };

  const handleClose = async () => {
    if (persistence.isDirty) {
      if (!await requestConfirmation({ title: 'Discard unsaved changes?', message: 'Your changes will be lost.', confirmLabel: 'Discard', danger: true })) {
        return;
      }
    }
    onClose();
  };

  const handleSaveAndClose = async () => {
    const success = await persistence.handleSave();
    if (success) {
      onClose();
    }
  };

  const isSettingsView = isSettingsSection(activeSection);

  // Compute localStorage count label with origin info
  const localStorageCountLabel = useMemo(() => {
    if (!resources.storage.state) return undefined;
    const { localStorageCount, originCount } = resources.storage.state.stats;
    const itemLabel = localStorageCount === 1 ? 'item' : 'items';
    const originLabel = originCount === 1 ? 'origin' : 'origins';
    return `${localStorageCount} ${itemLabel} across ${originCount} ${originLabel}`;
  }, [resources.storage.state]);

  // History settings button for extra header content
  const historySettingsButton = (
    <button
      onClick={() => setShowHistorySettings(true)}
      className="flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-800)] border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] rounded-md hover:bg-[color:var(--color-neutral-gray-100)] dark:hover:bg-[color:var(--color-neutral-gray-700)]"
    >
      <Settings size={14} />
      Settings
    </button>
  );

  return (
    <ResponsiveDialog
      open
      onClose={() => void handleClose()}
      title="Session Settings"
      subheader={<p className="px-4 py-2 text-sm text-subtle">{profileName}</p>}
      closeLabel="Close session settings"
      size="lg"
      panelClassName="h-[85vh]"
    >
      <ConfirmDialog state={dialogState} onClose={close} />
      <div className="flex h-full flex-col overflow-hidden">

        {/* Body - Sidebar + Content */}
        <div className="flex-1 flex overflow-hidden">
          <SessionSidebar
            activeSection={activeSection}
            onSectionChange={handleSectionChange}
            hasStorageState={hasStorageState}
            cookieCount={resources.storage.state?.stats.cookieCount}
            localStorageCount={resources.storage.state?.stats.localStorageCount}
            serviceWorkerCount={resources.serviceWorkers.data?.workers?.length}
            historyCount={resources.history.data?.stats.totalEntries}
            tabsCount={resources.tabs.data.length}
            hasActiveSession={hasActiveSession}
          />

          <div className="flex-1 overflow-y-auto p-6">
            {/* Error display */}
            {persistence.error && (
              <div className="mb-4 rounded-md border border-[color:var(--color-danger-red-200)] bg-[color:var(--color-danger-red-50)] px-3 py-2 text-sm text-[color:var(--color-danger-red-700)] dark:border-[color:var(--color-danger-red-800)] dark:bg-[color:var(--color-danger-red-900)]/40 dark:text-[color:var(--color-danger-red-200)]">
                {persistence.error}
              </div>
            )}

            {/* Settings sections */}
            {activeSection === 'presets' && (
              <PresetsSection preset={settings.preset} onPresetChange={settings.applyPreset} />
            )}

            {activeSection === 'fingerprint' && (
              <FingerprintSection fingerprint={settings.fingerprint} onChange={settings.updateFingerprint} />
            )}

            {activeSection === 'behavior' && (
              <BehaviorSection behavior={settings.behavior} onChange={settings.updateBehavior} />
            )}

            {activeSection === 'anti-detection' && (
              <AntiDetectionSection antiDetection={settings.antiDetection} onChange={settings.updateAntiDetection} />
            )}

            {activeSection === 'proxy' && (
              <ProxySection proxy={settings.proxy} onChange={settings.updateProxy} />
            )}

            {activeSection === 'extra-headers' && (
              <ExtraHeadersSection
                headers={settings.extraHeaders}
                onAdd={settings.addExtraHeader}
                onUpdate={settings.updateExtraHeader}
                onRemove={settings.removeExtraHeader}
              />
            )}

            {/* Storage sections */}
            {activeSection === 'cookies' && (
              <StorageSectionWrapper
                count={resources.storage.state?.stats.cookieCount}
                itemLabel="cookie"
                loading={resources.storage.loading}
                error={resources.storage.error}
                emptyMessage="No cookies saved in this session."
                deleting={resources.storage.deleting}
                onClearAll={() => setConfirmClearAll('cookies')}
              >
                {resources.storage.state && (
                  <CookiesTable
                    cookies={resources.storage.state.cookies}
                    deleting={resources.storage.deleting}
                    onDeleteDomain={resources.storage.deleteCookiesByDomain}
                    onDeleteCookie={resources.storage.deleteCookie}
                  />
                )}
              </StorageSectionWrapper>
            )}

            {activeSection === 'local-storage' && (
              <StorageSectionWrapper
                count={resources.storage.state?.stats.localStorageCount}
                itemLabel="item"
                countLabel={localStorageCountLabel}
                loading={resources.storage.loading}
                error={resources.storage.error}
                emptyMessage="No localStorage data saved in this session."
                deleting={resources.storage.deleting}
                onClearAll={() => setConfirmClearAll('localStorage')}
              >
                {resources.storage.state && (
                  <LocalStorageTable
                    origins={resources.storage.state.origins}
                    deleting={resources.storage.deleting}
                    onDeleteOrigin={resources.storage.deleteLocalStorageByOrigin}
                    onDeleteItem={resources.storage.deleteLocalStorageItem}
                  />
                )}
              </StorageSectionWrapper>
            )}

            {activeSection === 'service-workers' && (
              <StorageSectionWrapper
                count={hasActiveSession ? resources.serviceWorkers.data?.workers?.length : 0}
                itemLabel="service worker"
                loading={resources.serviceWorkers.loading}
                error={resources.serviceWorkers.error}
                emptyMessage="No service workers registered."
                deleting={resources.serviceWorkers.deleting}
                onClearAll={resources.serviceWorkers.unregisterAll}
                clearAllLabel="Unregister All"
              >
                <ServiceWorkersTable
                  workers={resources.serviceWorkers.data?.workers ?? []}
                  controlMode={resources.serviceWorkers.data?.control?.mode}
                  hasActiveSession={hasActiveSession}
                  deleting={resources.serviceWorkers.deleting}
                  onUnregister={resources.serviceWorkers.unregister}
                />
              </StorageSectionWrapper>
            )}

            {activeSection === 'history' && (
              <StorageSectionWrapper
                count={resources.history.data?.stats.totalEntries}
                itemLabel="entry"
                countLabel={resources.history.data ? `${resources.history.data.stats.totalEntries} entr${resources.history.data.stats.totalEntries !== 1 ? 'ies' : 'y'}` : undefined}
                loading={resources.history.loading}
                error={resources.history.error}
                emptyMessage="No navigation history yet."
                deleting={resources.history.deleting}
                onClearAll={() => setConfirmClearAll('history')}
                extraHeaderContent={historySettingsButton}
              >
                {resources.history.data && (
                  <HistoryTable
                    entries={resources.history.data.entries ?? []}
                    deleting={resources.history.deleting}
                    navigating={resources.history.navigating}
                    onDelete={resources.history.deleteEntry}
                    onNavigate={hasActiveSession ? resources.history.navigateTo : undefined}
                  />
                )}
              </StorageSectionWrapper>
            )}

            {activeSection === 'tabs' && (
              <StorageSectionWrapper
                count={resources.tabs.data.length}
                itemLabel="saved tab"
                loading={resources.tabs.loading}
                error={resources.tabs.error}
                emptyMessage="No saved tabs."
                deleting={resources.tabs.deleting}
                onClearAll={() => setConfirmClearAll('tabs')}
              >
                <TabsTable
                  tabs={resources.tabs.data}
                  deleting={resources.tabs.deleting}
                  onDelete={resources.tabs.delete}
                />
              </StorageSectionWrapper>
            )}
          </div>
        </div>

        {/* Footer */}
        <div className="px-6 py-4 border-t border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] flex items-center justify-between bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-800)]/50">
          {/* Storage stats when in storage view */}
          {!isSettingsView ? (
            <SessionFooterStats
              activeSection={activeSection}
              storageState={resources.storage.state}
              serviceWorkers={resources.serviceWorkers.data}
              history={resources.history.data}
              tabsCount={resources.tabs.data.length}
              hasActiveSession={hasActiveSession}
            />
          ) : (
            <div />
          )}

          {/* Action buttons */}
          <div className="flex items-center gap-3">
            <button
              onClick={handleClose}
              className="px-4 py-2 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] bg-app-surface dark:bg-[color:var(--color-neutral-gray-800)] border border-[color:var(--color-neutral-gray-300)] dark:border-[color:var(--color-neutral-gray-600)] rounded-lg hover:bg-[color:var(--color-neutral-gray-50)] dark:hover:bg-[color:var(--color-neutral-gray-700)]"
            >
              {isSettingsView ? 'Cancel' : 'Close'}
            </button>
            {isSettingsView && (
              <button
                onClick={handleSaveAndClose}
                disabled={persistence.saving || !persistence.isDirty}
                className="px-4 py-2 text-sm font-medium text-[color:var(--color-contrast-light)] bg-app-primary rounded-lg hover:bg-[color:var(--color-primary-blue-700)] disabled:opacity-50 disabled:cursor-not-allowed"
              >
                {persistence.saving ? 'Saving...' : 'Save Changes'}
              </button>
            )}
          </div>
        </div>

        {/* Clear All Confirmation Modal */}
        {confirmClearAll && (
          <ClearAllConfirmationModal
            target={confirmClearAll}
            deleting={clearAllDeleting}
            onConfirm={handleConfirmClearAll}
            onCancel={() => setConfirmClearAll(null)}
          />
        )}

        {/* History Settings Modal */}
        {showHistorySettings && resources.history.data && (
          <HistorySettings
            settings={resources.history.data.settings}
            loading={resources.history.loading}
            onUpdate={resources.history.updateSettings}
            onClose={() => setShowHistorySettings(false)}
          />
        )}
      </div>
    </ResponsiveDialog>
  );
}
