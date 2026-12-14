import { useMemo, useState, useCallback, useEffect, useRef, lazy, Suspense } from 'react';
import { useConfirmDialog } from '@hooks/useConfirmDialog';
import { ConfirmDialog } from '@shared/ui/ConfirmDialog';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';
import {
  ArrowLeft,
  Settings,
  Film,
  RotateCcw,
  Shuffle,
  Save,
  Monitor,
  Wrench,
  Sparkles,
  Database,
  Clock,
  Image as ImageIcon,
  CreditCard,
  CalendarClock,
  Play,
  Pause,
} from 'lucide-react';
import { useSettingsStore, type IntroCardSettings, type OutroCardSettings, type WatermarkSettings } from '@stores/settingsStore';
import { BrandingTab } from './sections/branding';
import { SessionProfilesTab } from './sections/SessionProfilesSection';
import { SubscriptionTab } from './sections/subscription';
import { SchedulesTab } from './sections/schedules';
import { useReplaySettingsSync, type ReplayStyleConfig } from '@/domains/replay-style';
import {
  DisplaySection,
  ReplaySection,
  WorkflowSection,
  AISettingsSection,
  DataSection,
  createDemoFrames,
} from './sections';

const ReplayPlayer = lazy(() => import('@/domains/exports/replay/ReplayPlayer'));

type SettingsTab = 'display' | 'replay' | 'branding' | 'workflow' | 'apikeys' | 'data' | 'sessions' | 'subscription' | 'schedules';

const SETTINGS_TABS: Array<{ id: SettingsTab; label: string; icon: React.ReactNode; description: string }> = [
  { id: 'display', label: 'Display', icon: <Monitor size={18} />, description: 'Appearance and accessibility' },
  { id: 'subscription', label: 'Subscription', icon: <CreditCard size={18} />, description: 'Manage your subscription' },
  { id: 'replay', label: 'Replay', icon: <Film size={18} />, description: 'Customize replay appearance' },
  { id: 'branding', label: 'Branding', icon: <ImageIcon size={18} />, description: 'Logos and backgrounds' },
  { id: 'workflow', label: 'Workflow Defaults', icon: <Wrench size={18} />, description: 'Default workflow settings' },
  { id: 'apikeys', label: 'AI', icon: <Sparkles size={18} />, description: 'Manage AI settings & credits' },
  { id: 'sessions', label: 'Sessions', icon: <Clock size={18} />, description: 'Persist Playwright sessions' },
  { id: 'schedules', label: 'Schedules', icon: <CalendarClock size={18} />, description: 'Automate workflow runs' },
  { id: 'data', label: 'Data', icon: <Database size={18} />, description: 'Manage and clear data' },
];

interface SettingsViewProps {
  onBack: () => void;
  /** Currently active tab (controlled by URL in parent) */
  activeTab: SettingsTab;
  /** Callback to change active tab (updates URL in parent) */
  onTabChange: (tab: SettingsTab) => void;
}

const isValidSpeedProfile = (value: unknown): value is 'instant' | 'linear' | 'easeIn' | 'easeOut' | 'easeInOut' =>
  typeof value === 'string' && ['instant', 'linear', 'easeIn', 'easeOut', 'easeInOut'].includes(value);

const isValidPathStyle = (value: unknown): value is 'linear' | 'parabolicUp' | 'parabolicDown' | 'cubic' | 'pseudorandom' =>
  typeof value === 'string' && ['linear', 'parabolicUp', 'parabolicDown', 'cubic', 'pseudorandom'].includes(value);

const isValidRenderSource = (value: unknown): value is 'auto' | 'recorded_video' | 'replay_frames' =>
  typeof value === 'string' && ['auto', 'recorded_video', 'replay_frames'].includes(value);

const asObject = (value: unknown): Record<string, unknown> | null => {
  if (!value || typeof value !== 'object') {
    return null;
  }
  return value as Record<string, unknown>;
};

const coerceBoolean = (value: unknown, fallback: boolean): boolean => {
  return typeof value === 'boolean' ? value : fallback;
};

const coerceString = (value: unknown, fallback: string | null): string | null => {
  return typeof value === 'string' ? value : fallback;
};

const coerceNumber = (value: unknown, fallback: number): number => {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
};

const isWatermarkPosition = (
  value: unknown
): value is 'top-left' | 'top-right' | 'bottom-left' | 'bottom-right' | 'center' =>
  typeof value === 'string' &&
  ['top-left', 'top-right', 'bottom-left', 'bottom-right', 'center'].includes(value);

const coerceWatermarkSettings = (
  value: Record<string, unknown> | null,
  fallback: WatermarkSettings
): WatermarkSettings | null => {
  if (!value) {
    return null;
  }
  const positionCandidate = value.position;
  return {
    enabled: coerceBoolean(value.enabled, fallback.enabled),
    assetId: coerceString(value.assetId ?? value.asset_id, fallback.assetId),
    position: isWatermarkPosition(positionCandidate) ? positionCandidate : fallback.position,
    size: coerceNumber(value.size, fallback.size),
    opacity: coerceNumber(value.opacity, fallback.opacity),
    margin: coerceNumber(value.margin, fallback.margin),
  };
};

const coerceIntroCardSettings = (
  value: Record<string, unknown> | null,
  fallback: IntroCardSettings
): IntroCardSettings | null => {
  if (!value) {
    return null;
  }
  return {
    enabled: coerceBoolean(value.enabled, fallback.enabled),
    title: coerceString(value.title, fallback.title) ?? fallback.title,
    subtitle: coerceString(value.subtitle, fallback.subtitle) ?? fallback.subtitle,
    logoAssetId: coerceString(value.logoAssetId ?? value.logo_asset_id, fallback.logoAssetId),
    backgroundAssetId: coerceString(value.backgroundAssetId ?? value.background_asset_id, fallback.backgroundAssetId),
    backgroundColor: coerceString(value.backgroundColor ?? value.background_color, fallback.backgroundColor) ?? fallback.backgroundColor,
    textColor: coerceString(value.textColor ?? value.text_color, fallback.textColor) ?? fallback.textColor,
    duration: coerceNumber(value.duration ?? value.duration_ms, fallback.duration),
  };
};

const coerceOutroCardSettings = (
  value: Record<string, unknown> | null,
  fallback: OutroCardSettings
): OutroCardSettings | null => {
  if (!value) {
    return null;
  }
  return {
    enabled: coerceBoolean(value.enabled, fallback.enabled),
    title: coerceString(value.title, fallback.title) ?? fallback.title,
    ctaText: coerceString(value.ctaText ?? value.cta_text, fallback.ctaText) ?? fallback.ctaText,
    ctaUrl: coerceString(value.ctaUrl ?? value.cta_url, fallback.ctaUrl) ?? fallback.ctaUrl,
    logoAssetId: coerceString(value.logoAssetId ?? value.logo_asset_id, fallback.logoAssetId),
    backgroundAssetId: coerceString(value.backgroundAssetId ?? value.background_asset_id, fallback.backgroundAssetId),
    backgroundColor: coerceString(value.backgroundColor ?? value.background_color, fallback.backgroundColor) ?? fallback.backgroundColor,
    textColor: coerceString(value.textColor ?? value.text_color, fallback.textColor) ?? fallback.textColor,
    duration: coerceNumber(value.duration ?? value.duration_ms, fallback.duration),
  };
};

export function SettingsView({ onBack, activeTab, onTabChange }: SettingsViewProps) {
  const {
    replay,
    setReplaySetting,
    resetReplaySettings,
    resetWorkflowDefaults,
    resetDisplaySettings,
    clearApiKeys,
    randomizeSettings,
    saveAsPreset,
  } = useSettingsStore();

  const [isPreviewPlaying, setIsPreviewPlaying] = useState(true);
  const hasAppliedServerExtrasRef = useRef(false);
  const [showSaveDialog, setShowSaveDialog] = useState(false);
  const [newPresetName, setNewPresetName] = useState('');
  const presetNameRef = useRef<HTMLInputElement>(null);
  const { dialogState, requestConfirmation, close } = useConfirmDialog();

  const styleOverrides = useMemo(
    () => ({
      presentation: replay.presentation,
      chromeTheme: replay.chromeTheme,
      deviceFrameTheme: replay.deviceFrameTheme,
      background: replay.background,
      cursorTheme: replay.cursorTheme,
      cursorInitialPosition: replay.cursorInitialPosition,
      cursorClickAnimation: replay.cursorClickAnimation,
      cursorScale: replay.cursorScale,
      browserScale: replay.browserScale,
    }),
    [
      replay.background,
      replay.browserScale,
      replay.chromeTheme,
      replay.deviceFrameTheme,
      replay.cursorClickAnimation,
      replay.cursorInitialPosition,
      replay.cursorScale,
      replay.cursorTheme,
      replay.presentation,
    ],
  );

  const extraConfig = useMemo(
    () => ({
      cursorSpeedProfile: replay.cursorSpeedProfile,
      cursorPathStyle: replay.cursorPathStyle,
      renderSource: replay.exportRenderSource,
      watermark: replay.watermark,
      introCard: replay.introCard,
      outroCard: replay.outroCard,
    }),
    [
      replay.cursorPathStyle,
      replay.cursorSpeedProfile,
      replay.exportRenderSource,
      replay.introCard,
      replay.outroCard,
      replay.watermark,
    ],
  );

  const handleStyleHydrated = useCallback(
    (style: ReplayStyleConfig) => {
      setReplaySetting('presentation', style.presentation);
      setReplaySetting('chromeTheme', style.chromeTheme);
      setReplaySetting('deviceFrameTheme', style.deviceFrameTheme);
      setReplaySetting('background', style.background);
      setReplaySetting('cursorTheme', style.cursorTheme);
      setReplaySetting('cursorInitialPosition', style.cursorInitialPosition);
      setReplaySetting('cursorClickAnimation', style.cursorClickAnimation);
      setReplaySetting('cursorScale', style.cursorScale);
      setReplaySetting('browserScale', style.browserScale);
    },
    [setReplaySetting],
  );

  const handleExtraHydrated = useCallback(
    (extra: Record<string, unknown>) => {
      if (hasAppliedServerExtrasRef.current) {
        return;
      }
      if (isValidSpeedProfile(extra?.cursorSpeedProfile)) {
        setReplaySetting('cursorSpeedProfile', extra.cursorSpeedProfile);
      }
      if (isValidPathStyle(extra?.cursorPathStyle)) {
        setReplaySetting('cursorPathStyle', extra.cursorPathStyle);
      }
      if (isValidRenderSource(extra?.renderSource)) {
        setReplaySetting('exportRenderSource', extra.renderSource);
      }

      const watermark = coerceWatermarkSettings(asObject(extra?.watermark), replay.watermark);
      if (watermark) {
        setReplaySetting('watermark', watermark);
      }
      const introCard = coerceIntroCardSettings(asObject(extra?.introCard), replay.introCard);
      if (introCard) {
        setReplaySetting('introCard', introCard);
      }
      const outroCard = coerceOutroCardSettings(asObject(extra?.outroCard), replay.outroCard);
      if (outroCard) {
        setReplaySetting('outroCard', outroCard);
      }

      hasAppliedServerExtrasRef.current = true;
    },
    [replay.introCard, replay.outroCard, replay.watermark, setReplaySetting],
  );

  useReplaySettingsSync({
    styleOverrides,
    extraConfig,
    onStyleHydrated: handleStyleHydrated,
    onExtraHydrated: handleExtraHydrated,
  });
  const previewBoundsRef = useRef<HTMLDivElement | null>(null);
  const [previewBounds, setPreviewBounds] = useState<{ width: number; height: number } | null>(null);

  // Use 1.5x frame duration for preview so users can better see their customizations
  const previewFrameDuration = Math.round(replay.frameDuration * 1.5);
  const demoFrames = useMemo(() => createDemoFrames(previewFrameDuration), [previewFrameDuration]);
  const targetWidth = useMemo(() => {
    const width = Math.round(replay.presentationWidth);
    return Math.min(3840, Math.max(320, width));
  }, [replay.presentationWidth]);
  const targetHeight = useMemo(() => {
    const height = Math.round(replay.presentationHeight);
    return Math.min(3840, Math.max(320, height));
  }, [replay.presentationHeight]);

  useEffect(() => {
    const node = previewBoundsRef.current;
    if (!node) return;

    const observer = new ResizeObserver((entries) => {
      const entry = entries[0];
      if (!entry) return;
      const width = entry.contentRect.width;
      const height = entry.contentRect.height;
      if (width <= 0 || height <= 0) return;
      setPreviewBounds({ width, height });
    });

    observer.observe(node);
    return () => observer.disconnect();
  }, [activeTab]);

  const handleReset = useCallback(async () => {
    if (activeTab === 'display') {
      if (await requestConfirmation({ title: 'Reset display settings?', message: 'All display settings will return to their defaults.', confirmLabel: 'Reset', danger: true })) {
        resetDisplaySettings();
      }
    } else if (activeTab === 'replay') {
      if (await requestConfirmation({ title: 'Reset replay settings?', message: 'All replay settings will return to their defaults.', confirmLabel: 'Reset', danger: true })) {
        resetReplaySettings();
      }
    } else if (activeTab === 'workflow') {
      if (await requestConfirmation({ title: 'Reset workflow defaults?', message: 'All workflow defaults will return to their original values.', confirmLabel: 'Reset', danger: true })) {
        resetWorkflowDefaults();
      }
    } else if (activeTab === 'apikeys') {
      if (await requestConfirmation({ title: 'Clear all API keys?', message: 'This action cannot be undone.', confirmLabel: 'Clear keys', danger: true })) {
        clearApiKeys();
      }
    }
  }, [activeTab, confirm, resetDisplaySettings, resetReplaySettings, resetWorkflowDefaults, clearApiKeys]);

  const handleRandomize = useCallback(() => {
    randomizeSettings();
  }, [randomizeSettings]);

  const handleSavePreset = useCallback(() => {
    const trimmedName = newPresetName.trim();
    if (!trimmedName) return;
    saveAsPreset(trimmedName);
    setNewPresetName('');
    setShowSaveDialog(false);
  }, [newPresetName, saveAsPreset]);

  return (
    <div className="flex h-full flex-col bg-flow-bg">
      <ConfirmDialog state={dialogState} onClose={close} />
      {/* Header */}
      <header className="sticky top-0 z-30 border-b border-[color:var(--color-neutral-gray-800)] bg-flow-bg/95 backdrop-blur">
        <div className="px-4 py-4 sm:px-6">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-4">
              <button
                onClick={onBack}
                className="p-2 text-subtle hover:text-surface hover:bg-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors"
                title="Back to Dashboard"
                aria-label="Back to Dashboard"
              >
                <ArrowLeft size={20} />
              </button>
              <div className="flex items-center gap-3">
                <div className="p-2 bg-[color:var(--color-neutral-gray-800)] rounded-lg">
                  <Settings size={20} className="text-flow-accent" />
                </div>
                <div>
                  <h1 className="text-xl font-bold text-surface">Settings</h1>
                  <p className="text-sm text-[color:var(--color-neutral-gray-400)] hidden sm:block">Manage your preferences and integrations</p>
                </div>
              </div>
            </div>
            <div className="flex items-center gap-2">
              {activeTab === 'replay' && (
                <button
                  onClick={handleRandomize}
                  className="flex items-center gap-2 px-3 py-2 text-sm text-[color:var(--color-warning-amber-400)] hover:text-[color:var(--color-warning-amber-300)] hover:bg-[color:var(--color-warning-amber-900)]/30 rounded-lg transition-colors"
                  title="Randomize all settings"
                >
                  <Shuffle size={16} />
                  <span className="hidden sm:inline">Random</span>
                </button>
              )}
              {activeTab === 'replay' && (
                <button
                  onClick={() => setShowSaveDialog(true)}
                  className="flex items-center gap-2 px-3 py-2 text-sm text-flow-accent hover:text-[color:var(--color-primary-blue-300)] hover:bg-[color:var(--color-primary-blue-900)]/30 rounded-lg transition-colors"
                  title="Save current settings as a preset"
                >
                  <Save size={16} />
                  <span className="hidden sm:inline">Save</span>
                </button>
              )}
              <button
                onClick={handleReset}
                className="flex items-center gap-2 px-3 py-2 text-sm text-subtle hover:text-surface hover:bg-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors"
                title={activeTab === 'apikeys' ? 'Clear all API keys' : 'Reset to defaults'}
              >
                <RotateCcw size={16} />
                <span className="hidden sm:inline">{activeTab === 'apikeys' ? 'Clear' : 'Reset'}</span>
              </button>
            </div>
          </div>
        </div>
      </header>

      {/* Tabs */}
      <div className="border-b border-[color:var(--color-neutral-gray-800)] bg-flow-bg/95 backdrop-blur">
        <div className="px-4 sm:px-6">
          <nav className="flex gap-1 -mb-px overflow-x-auto">
            {SETTINGS_TABS.map((tab) => (
              <button
                key={tab.id}
                onClick={() => onTabChange(tab.id)}
                className={`flex items-center gap-2 px-4 py-3 text-sm font-medium border-b-2 transition-colors whitespace-nowrap ${
                  activeTab === tab.id
                    ? 'border-flow-accent text-surface'
                    : 'border-transparent text-subtle hover:text-surface hover:border-[color:var(--color-neutral-gray-600)]'
                }`}
              >
                {tab.icon}
                <span>{tab.label}</span>
              </button>
            ))}
          </nav>
        </div>
      </div>

      {/* Save Preset Dialog */}
      <ResponsiveDialog
        open={showSaveDialog}
        onClose={() => setShowSaveDialog(false)}
        title="Save Preset"
        closeLabel="Close save preset"
        size="sm"
        contentPadding="comfortable"
        initialFocusRef={presetNameRef}
        footer={
          <>
            <button
              onClick={() => setShowSaveDialog(false)}
              className="px-4 py-2 text-subtle hover:text-surface hover:bg-[color:var(--color-neutral-gray-800)] rounded-lg transition-colors"
            >
              Cancel
            </button>
            <button
              onClick={handleSavePreset}
              disabled={!newPresetName.trim()}
              className="px-4 py-2 bg-flow-accent text-[color:var(--color-contrast-light)] rounded-lg hover:bg-app-primary transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
            >
              Save Preset
            </button>
          </>
        }
      >
        <p className="mb-4 text-sm text-[color:var(--color-neutral-gray-400)]">
          Save your current settings as a reusable preset.
        </p>
        <input
          ref={presetNameRef}
          type="text"
          value={newPresetName}
          onChange={(e) => setNewPresetName(e.target.value)}
          placeholder="My Custom Preset"
          aria-label="Preset name"
          className="w-full rounded-lg border border-[color:var(--color-neutral-gray-700)] bg-[color:var(--color-neutral-gray-800)] px-4 py-3 text-surface placeholder-[color:var(--color-neutral-gray-500)] focus:border-flow-accent focus:outline-none focus:ring-2 focus:ring-flow-accent/30"
          onKeyDown={(e) => {
            if (e.key === 'Enter') handleSavePreset();
          }}
        />
      </ResponsiveDialog>

      {/* Content */}
      <div className="flex-1 overflow-hidden flex flex-col lg:flex-row">
        {/* Settings Panel */}
        <div className={`flex-1 overflow-y-auto p-4 sm:p-6 ${activeTab === 'replay' ? 'lg:max-w-2xl' : 'max-w-5xl w-full mx-auto'}`}>
          {activeTab === 'display' && <DisplaySection />}
          {activeTab === 'subscription' && <SubscriptionTab />}
          {activeTab === 'replay' && (
            <ReplaySection
              onRandomize={handleRandomize}
              onSavePreset={() => setShowSaveDialog(true)}
            />
          )}
          {activeTab === 'branding' && <BrandingTab />}
          {activeTab === 'workflow' && <WorkflowSection />}
          {activeTab === 'apikeys' && <AISettingsSection />}
          {activeTab === 'sessions' && <SessionProfilesTab />}
          {activeTab === 'schedules' && <SchedulesTab />}
          {activeTab === 'data' && <DataSection />}
        </div>

        {/* Live Preview - Only show for replay tab */}
        {activeTab === 'replay' && (
          <div
            data-theme="dark"
            className="lg:w-1/2 xl:w-3/5 border-t lg:border-t-0 lg:border-l border-[color:var(--color-neutral-gray-800)] bg-[color:var(--color-neutral-gray-900)]/50 flex flex-col min-h-0 overflow-hidden"
          >
            <div className="flex-shrink-0 flex items-center justify-between px-4 py-3 border-b border-[color:var(--color-neutral-gray-800)]">
              <div className="flex items-center gap-2">
                <Film size={16} className="text-[color:var(--color-neutral-gray-400)]" />
                <span className="text-sm font-medium text-surface">Live Preview</span>
              </div>
              <button
                type="button"
                onClick={() => setIsPreviewPlaying(!isPreviewPlaying)}
                className="flex items-center gap-2 px-3 py-1.5 text-sm text-[color:var(--color-neutral-gray-400)] hover:text-surface bg-[color:var(--color-neutral-gray-800)] hover:bg-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors"
              >
                {isPreviewPlaying ? <Pause size={14} /> : <Play size={14} />}
                {isPreviewPlaying ? 'Pause' : 'Play'}
              </button>
            </div>
            <div className="flex-1 min-h-0 overflow-hidden relative">
              <div ref={previewBoundsRef} className="absolute inset-4 flex items-center justify-center">
                <Suspense
                  fallback={
                    <div className="w-full aspect-video flex items-center justify-center bg-[color:var(--color-neutral-gray-800)] rounded-lg">
                      <span className="text-[color:var(--color-neutral-gray-400)]">Loading preview...</span>
                    </div>
                  }
                >
                  <ReplayPlayer
                    frames={demoFrames}
                    autoPlay={isPreviewPlaying}
                    loop={replay.loop}
                    replayStyle={{
                      presentation: replay.presentation,
                      chromeTheme: replay.chromeTheme,
                      deviceFrameTheme: replay.deviceFrameTheme,
                      background: replay.background,
                      cursorTheme: replay.cursorTheme,
                      cursorInitialPosition: replay.cursorInitialPosition,
                      cursorScale: replay.cursorScale,
                      cursorClickAnimation: replay.cursorClickAnimation,
                      browserScale: replay.browserScale,
                    }}
                    cursorDefaultSpeedProfile={replay.cursorSpeedProfile}
                    cursorDefaultPathStyle={replay.cursorPathStyle}
                    watermark={replay.watermark}
                    introCard={replay.introCard}
                    outroCard={replay.outroCard}
                    presentationDimensions={{ width: targetWidth, height: targetHeight }}
                    presentationBounds={previewBounds ?? { width: 400, height: 300 }}
                    presentationFit="contain"
                    presentationMode="export"
                  />
                </Suspense>
              </div>
            </div>
            <div className="flex-shrink-0 px-4 py-3 border-t border-[color:var(--color-neutral-gray-800)] text-center">
              <p className="text-xs text-[color:var(--color-neutral-gray-500)]">
                Preview shows a sample 3-step workflow with your current settings
              </p>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

export default SettingsView;
