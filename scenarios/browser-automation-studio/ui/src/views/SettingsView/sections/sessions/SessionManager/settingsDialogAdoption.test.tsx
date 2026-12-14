import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { DataSection } from '../../DataSection';
import { ReplaySection } from '../../ReplaySection';
import { HistorySettings } from '../storage/HistorySettings';
import { LocalStorageTable } from '../storage/LocalStorageTable';
import { SessionManager } from './SessionManager';

const dataActions = vi.hoisted(() => ({
  resetDisplaySettings: vi.fn(),
  resetReplaySettings: vi.fn(),
  resetWorkflowDefaults: vi.fn(),
  clearApiKeys: vi.fn(),
  deleteAllProjects: vi.fn(),
  deleteAllExports: vi.fn(),
  setReplaySetting: vi.fn(),
  loadPreset: vi.fn(),
  deletePreset: vi.fn(),
  getAllPresets: vi.fn(() => [{ id: 'custom-1', name: 'My Preset', isBuiltIn: false }]),
  userPresets: [{ id: 'custom-1', name: 'My Preset', isBuiltIn: false }],
  replay: {
    presentation: { showBrowserFrame: false, showDesktop: false, showDeviceFrame: false },
    presentationWidth: 1280,
    presentationHeight: 720,
    useCustomDimensions: false,
    cursorSpeedProfile: 'linear',
    cursorPathStyle: 'linear',
    frameDuration: 2000,
    autoPlay: false,
    loop: false,
    cursorTheme: 'default',
    cursorInitialPosition: 'center',
    cursorClickAnimation: true,
    cursorScale: 1,
  },
}));

const sessionResources = vi.hoisted(() => {
  const historySettings = { maxEntries: 100, retentionDays: 30, captureThumbnails: true };
  return {
    storage: {
      state: null,
      loading: false,
      error: null,
      deleting: false,
      fetch: vi.fn(),
      clear: vi.fn(),
      clearAllCookies: vi.fn(),
      deleteCookiesByDomain: vi.fn(),
      deleteCookie: vi.fn(),
      clearAllLocalStorage: vi.fn(),
      deleteLocalStorageByOrigin: vi.fn(),
      deleteLocalStorageItem: vi.fn(),
    },
    serviceWorkers: {
      data: null,
      workers: [],
      loading: false,
      error: null,
      deleting: false,
      fetch: vi.fn(),
      clear: vi.fn(),
      unregisterAll: vi.fn(),
      unregister: vi.fn(),
    },
    history: {
      data: { stats: { totalEntries: 1 }, entries: [], settings: historySettings },
      loading: false,
      error: null,
      deleting: false,
      navigating: false,
      fetch: vi.fn(),
      clear: vi.fn(),
      clearAll: vi.fn(),
      deleteEntry: vi.fn(),
      updateSettings: vi.fn(),
      navigateTo: vi.fn(),
    },
    tabs: {
      data: [],
      loading: false,
      error: null,
      deleting: false,
      fetch: vi.fn(),
      clear: vi.fn(),
      clearAll: vi.fn(),
      delete: vi.fn(),
    },
  };
});

vi.mock('@stores/settingsStore', () => ({
  BUILT_IN_PRESETS: [],
  useSettingsStore: () => ({ ...dataActions, activePresetId: null }),
}));
vi.mock('@/domains/projects/store', () => ({
  useProjectStore: () => ({ projects: [], fetchProjects: vi.fn(), deleteAllProjects: dataActions.deleteAllProjects }),
}));
vi.mock('@/domains/exports', () => ({
  useExportStore: () => ({ exports: [], fetchExports: vi.fn(), deleteAllExports: dataActions.deleteAllExports }),
}));
vi.mock('@/domains/exports/replay/WatermarkSettings', () => ({ WatermarkSettings: () => null }));
vi.mock('@/domains/exports/replay/IntroCardSettings', () => ({ IntroCardSettings: () => null }));
vi.mock('@/domains/exports/replay/OutroCardSettings', () => ({ OutroCardSettings: () => null }));
vi.mock('./hooks/settings', () => ({
  useProfileSettings: () => ({
    preset: 'none', fingerprint: {}, behavior: {}, antiDetection: {}, proxy: {}, extraHeaders: {},
    applyPreset: vi.fn(), updateFingerprint: vi.fn(), updateBehavior: vi.fn(), updateAntiDetection: vi.fn(),
    updateProxy: vi.fn(), addExtraHeader: vi.fn(), updateExtraHeader: vi.fn(), removeExtraHeader: vi.fn(),
    resetToInitial: vi.fn(), getCurrentProfile: vi.fn(() => ({})), hasChanges: false,
  }),
}));
vi.mock('./hooks/persistence', () => ({
  useSessionPersistence: () => ({
    saving: false, error: null, isDirty: false, handleSave: vi.fn(), reset: vi.fn(), clearError: vi.fn(),
  }),
}));
vi.mock('./hooks/resources', () => ({ useProfileBoundResources: () => sessionResources }));
vi.mock('./SessionFooterStats', () => ({ SessionFooterStats: () => null }));
vi.mock('../storage/HistoryTable', () => ({ HistoryTable: () => null }));

describe('storage dialog adoption', () => {
  it('saves changed history settings through the dialog action', async () => {
    const onUpdate = vi.fn().mockResolvedValue(true);
    const onClose = vi.fn();

    render(
      <HistorySettings
        settings={{ maxEntries: 100, retentionDays: 30, captureThumbnails: true }}
        onUpdate={onUpdate}
        onClose={onClose}
      />,
    );

    fireEvent.change(screen.getAllByRole('spinbutton')[0], { target: { value: '120' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save Settings' }));

    expect(await screen.findByRole('dialog', { name: 'History Settings' })).toBeInTheDocument();
    expect(onUpdate).toHaveBeenCalledWith({
      maxEntries: 120,
      retentionDays: 30,
      captureThumbnails: true,
    });
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('closes the expanded stored value dialog with Escape', () => {
    const userValue = '{"ok":true}';
    render(
      <LocalStorageTable
        origins={[{ origin: 'https://example.test', localStorage: [{ name: 'account', value: userValue }] }]}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: userValue }));
    expect(screen.getByRole('dialog', { name: 'account' })).toBeInTheDocument();

    fireEvent.keyDown(document, { key: 'Escape' });

    expect(screen.queryByRole('dialog', { name: 'account' })).not.toBeInTheDocument();
  });
});

describe('data confirmation adoption', () => {
  it('keeps reset behind explicit confirmation and runs it only after confirm', async () => {
    render(<DataSection />);

    fireEvent.click(screen.getByRole('button', { name: 'Reset All' }));
    expect(screen.getByRole('alertdialog', { name: 'Reset All Settings' })).toBeInTheDocument();
    expect(dataActions.resetDisplaySettings).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Reset' }));
    expect(dataActions.resetDisplaySettings).toHaveBeenCalledOnce();
    expect(dataActions.resetReplaySettings).toHaveBeenCalledOnce();
    expect(dataActions.resetWorkflowDefaults).toHaveBeenCalledOnce();
    expect(dataActions.clearApiKeys).toHaveBeenCalledOnce();
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
  });
});

describe('replay preset confirmation adoption', () => {
  it('preserves the selected preset until deletion is confirmed', async () => {
    render(<ReplaySection onRandomize={vi.fn()} onSavePreset={vi.fn()} />);

    fireEvent.click(screen.getByRole('button', { name: 'Select a preset...' }));
    fireEvent.click(screen.getByRole('button', { name: 'Delete preset' }));
    expect(screen.getByRole('alertdialog', { name: 'Delete Preset' })).toBeInTheDocument();
    expect(dataActions.deletePreset).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(dataActions.deletePreset).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Select a preset...' }));
    fireEvent.click(screen.getByRole('button', { name: 'Delete preset' }));
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));

    expect(dataActions.deletePreset).toHaveBeenCalledWith('custom-1');
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
  });
});

describe('session manager dialog adoption', () => {
  const renderSessionManager = (onClose = vi.fn()) => {
    render(
      <SessionManager
        profileId="profile-1"
        profileName="Test profile"
        initialSection="history"
        onSave={vi.fn().mockResolvedValue(undefined)}
        onClose={onClose}
      />,
    );
    return onClose;
  };

  it('opens the history settings dialog without replacing the outer surface', () => {
    renderSessionManager();

    expect(screen.getByRole('dialog', { name: 'Session Settings' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }));

    expect(screen.getByRole('dialog', { name: 'History Settings' })).toBeInTheDocument();
    expect(screen.getByRole('dialog', { name: 'Session Settings' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
  });

  it('opens and cancels clear-all confirmation, then closes the outer dialog', async () => {
    const onClose = renderSessionManager();

    fireEvent.click(screen.getByRole('button', { name: 'Clear All' }));
    expect(screen.getByRole('alertdialog', { name: 'Clear All History?' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());

    fireEvent.click(screen.getByTestId('overlays.responsive-dialog.grabber'));
    expect(onClose).toHaveBeenCalledOnce();
  });
});
