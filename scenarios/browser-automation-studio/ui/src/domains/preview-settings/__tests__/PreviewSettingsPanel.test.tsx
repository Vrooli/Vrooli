import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@/test-utils';
import userEvent from '@testing-library/user-event';
import { PreviewSettingsPanel } from '../PreviewSettingsPanel';

const { saveAsPreset } = vi.hoisted(() => ({ saveAsPreset: vi.fn() }));

// Mock the settings store
vi.mock('@stores/settingsStore', () => ({
  useSettingsStore: () => ({
    replay: {
      presentation: { showDesktop: true, showBrowserFrame: true, showDeviceFrame: false },
      background: { type: 'theme', theme: 'aurora' },
      chromeTheme: 'aurora',
      browserScale: 1,
      deviceFrameTheme: 'minimal',
      cursorTheme: 'default',
      cursorInitialPosition: 'center',
      cursorClickAnimation: 'pulse',
      cursorScale: 1,
      cursorSpeedProfile: 'easeInOut',
      cursorPathStyle: 'cubic',
      presentationWidth: 1280,
      presentationHeight: 720,
      useCustomDimensions: false,
      frameDuration: 2000,
      autoPlay: true,
      loop: false,
      watermark: null,
      introCard: null,
      outroCard: null,
    },
    userPresets: [],
    activePresetId: null,
    setReplaySetting: vi.fn(),
    randomizeSettings: vi.fn(),
    saveAsPreset,
    loadPreset: vi.fn(),
    deletePreset: vi.fn(),
    getAllPresets: () => [],
  }),
  BUILT_IN_PRESETS: [
    { id: 'default', name: 'Default', isBuiltIn: true },
    { id: 'cinematic', name: 'Cinematic', isBuiltIn: true },
  ],
}));

// Mock the stream settings hook
vi.mock('@/domains/recording/capture/streamSettingsState', () => ({
  useStreamSettings: () => ({
    preset: 'balanced',
    settings: { quality: 55, fps: 20, scale: 'css' },
    customSettings: { quality: 55, fps: 20, scale: 'css' },
    showStats: false,
    setPreset: vi.fn(),
    setCustomSettings: vi.fn(),
    setShowStats: vi.fn(),
  }),
}));

describe('PreviewSettingsPanel', () => {
  const defaultProps = {
    isOpen: true,
    onClose: vi.fn(),
    sessionId: null,
  };

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('connects the inline settings panel active tab to its named content', async () => {
    const user = userEvent.setup();
    render(<PreviewSettingsPanel {...defaultProps} />);
    const quality = screen.getByRole('tab', { name: 'Quality' });
    expect(quality).toHaveAttribute('aria-controls', screen.getByRole('tabpanel', { name: 'Quality' }).id);
    await user.click(screen.getByRole('tab', { name: 'Visual' }));
    const visual = screen.getByRole('tab', { name: 'Visual' });
    expect(visual).toHaveAttribute('aria-selected', 'true');
    expect(visual).toHaveAttribute('aria-controls', screen.getByRole('tabpanel', { name: 'Visual' }).id);
    expect(quality).toHaveAttribute('aria-selected', 'false');
  });

  it('keyboard-resizes the focused separator within its declared bounds', () => {
    render(<PreviewSettingsPanel {...defaultProps} />);
    const handle = screen.getByRole('separator', { name: 'Resize panel' });

    expect(handle).toHaveAttribute('tabindex', '0');
    expect(handle).toHaveAttribute('aria-valuemin', '360');
    expect(handle).toHaveAttribute('aria-valuemax', '600');
    handle.focus();
    fireEvent.keyDown(handle, { key: 'ArrowLeft' });

    expect(handle).toHaveAttribute('aria-valuenow', '464');
    expect(document.activeElement).toBe(handle);
    fireEvent.keyDown(handle, { key: 'Home' });
    expect(handle).toHaveAttribute('aria-valuenow', '360');
    fireEvent.keyDown(handle, { key: 'ArrowLeft' });
    expect(handle).toHaveAttribute('aria-valuenow', '360');
    fireEvent.keyDown(handle, { key: 'End' });
    expect(handle).toHaveAttribute('aria-valuenow', '600');
  });

  it('saves a named preset through the published dialog and closes it', async () => {
    const user = userEvent.setup();
    render(<PreviewSettingsPanel {...defaultProps} />);

    await user.click(screen.getByRole('button', { name: 'Presets' }));
    await user.click(screen.getByRole('button', { name: 'Save', exact: true }));
    const dialog = screen.getByRole('dialog', { name: 'Save preset' });
    const save = screen.getByRole('button', { name: 'Save Preset' });
    expect(save).toBeDisabled();

    await user.type(screen.getByRole('textbox', { name: 'Preset name' }), 'Launch replay');
    expect(save).toBeEnabled();
    await user.click(save);

    expect(saveAsPreset).toHaveBeenCalledExactlyOnceWith('Launch replay');
    expect(dialog).toHaveAttribute('data-state', 'closed');
  });

});
