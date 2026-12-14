import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { SettingsView } from '../../../SettingsView';

const settingsActions = vi.hoisted(() => ({
  saveAsPreset: vi.fn(),
  resetReplaySettings: vi.fn(),
  resetWorkflowDefaults: vi.fn(),
  resetDisplaySettings: vi.fn(),
  clearApiKeys: vi.fn(),
  randomizeSettings: vi.fn(),
  setReplaySetting: vi.fn(),
  replay: {
    presentation: {}, chromeTheme: 'light', deviceFrameTheme: 'none', background: {},
    cursorTheme: 'default', cursorInitialPosition: 'center', cursorClickAnimation: true,
    cursorScale: 1, browserScale: 1, cursorSpeedProfile: 'linear', cursorPathStyle: 'linear',
    exportRenderSource: 'auto', watermark: {}, introCard: {}, outroCard: {},
    frameDuration: 1000, presentationWidth: 1280, presentationHeight: 720, loop: false,
  },
}));

vi.mock('@stores/settingsStore', () => ({
  useSettingsStore: () => settingsActions,
}));
vi.mock('@hooks/useConfirmDialog', () => ({
  useConfirmDialog: () => ({ dialogState: null, requestConfirmation: vi.fn(), close: vi.fn() }),
}));
vi.mock('@/domains/replay-style', () => ({ useReplaySettingsSync: vi.fn() }));
vi.mock('@/domains/exports/replay/ReplayPlayer', () => ({ default: () => null }));
vi.mock('@/views/SettingsView/sections', () => ({
  DisplaySection: () => null,
  ReplaySection: () => null,
  WorkflowSection: () => null,
  AISettingsSection: () => null,
  DataSection: () => null,
  createDemoFrames: () => [],
}));
vi.mock('@/views/SettingsView/sections/branding', () => ({ BrandingTab: () => null }));
vi.mock('@/views/SettingsView/sections/SessionProfilesSection', () => ({ SessionProfilesTab: () => null }));
vi.mock('@/views/SettingsView/sections/subscription', () => ({ SubscriptionTab: () => null }));
vi.mock('@/views/SettingsView/sections/schedules', () => ({ SchedulesTab: () => null }));

describe('SettingsView preset form dialog', () => {
  it('saves the trimmed preset name on Enter and closes the form', async () => {
    render(<SettingsView onBack={vi.fn()} activeTab="replay" onTabChange={vi.fn()} />);

    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    const input = screen.getByRole('textbox', { name: 'Preset name' });
    fireEvent.change(input, { target: { value: '  Work preset  ' } });
    fireEvent.keyDown(input, { key: 'Enter' });

    expect(settingsActions.saveAsPreset).toHaveBeenCalledWith('Work preset');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Save Preset' })).not.toBeInTheDocument());
  });
});
