import { useMemo, useState, useCallback } from 'react';
import {
  Sparkles,
  HelpCircle,
  Bookmark,
  ChevronDown,
  Check,
  Trash2,
  Shuffle,
  Save,
} from 'lucide-react';
import { ViewportPicker } from '@shared/ui';
import { useSettingsStore, BUILT_IN_PRESETS } from '@stores/settingsStore';
import {
  ReplayBackgroundSettings,
  ReplayChromeSettings,
  ReplayCursorSettings,
  ReplayDeviceFrameSettings,
  ReplayPresentationModeSettings,
} from '@/domains/replay-style';
import type { CursorSpeedProfile, CursorPathStyle } from '@/domains/exports/replay/ReplayPlayer';
import Tooltip from '@shared/ui/Tooltip';
import { RangeSlider } from '@shared/ui';
import { WatermarkSettings } from '@/domains/exports/replay/WatermarkSettings';
import { IntroCardSettings } from '@/domains/exports/replay/IntroCardSettings';
import { OutroCardSettings } from '@/domains/exports/replay/OutroCardSettings';
import { SettingSection, OptionGrid, ToggleSwitch } from './shared';
import { AlertDialog } from '@vrooli/react-component-library/AlertDialog/2';

const SPEED_PROFILE_OPTIONS: Array<{ id: CursorSpeedProfile; label: string; description: string }> = [
  { id: 'linear', label: 'Linear', description: 'Consistent motion between frames' },
  { id: 'easeIn', label: 'Ease In', description: 'Begin slowly, accelerate toward target' },
  { id: 'easeOut', label: 'Ease Out', description: 'Move quickly, settle into target' },
  { id: 'easeInOut', label: 'Ease In/Out', description: 'Smooth acceleration and deceleration' },
  { id: 'instant', label: 'Instant', description: 'Jump directly at the end' },
];

const PATH_STYLE_OPTIONS: Array<{ id: CursorPathStyle; label: string; description: string }> = [
  { id: 'linear', label: 'Linear', description: 'Direct line between positions' },
  { id: 'parabolicUp', label: 'Arc Up', description: 'Arcs upward before target' },
  { id: 'parabolicDown', label: 'Arc Down', description: 'Arcs downward before target' },
  { id: 'cubic', label: 'Cubic', description: 'Smooth S-curve motion' },
  { id: 'pseudorandom', label: 'Organic', description: 'Natural random waypoints' },
];


interface ReplaySectionProps {
  onRandomize: () => void;
  onSavePreset: () => void;
}

export function ReplaySection({ onRandomize, onSavePreset }: ReplaySectionProps) {
  const {
    replay,
    userPresets,
    activePresetId,
    setReplaySetting,
    loadPreset,
    deletePreset,
    getAllPresets,
  } = useSettingsStore();
  const [showPresetDropdown, setShowPresetDropdown] = useState(false);
  const [presetToDelete, setPresetToDelete] = useState<string | null>(null);

  const allPresets = getAllPresets();

  const activePreset = useMemo(() => {
    if (!activePresetId) return null;
    return allPresets.find((p) => p.id === activePresetId) || null;
  }, [activePresetId, allPresets]);

  const handlePresetSelect = useCallback((presetId: string) => {
    loadPreset(presetId);
    setShowPresetDropdown(false);
  }, [loadPreset]);

  const handleDeletePreset = useCallback((presetId: string) => {
    deletePreset(presetId);
    setPresetToDelete(null);
  }, [deletePreset]);

  const handleViewportChange = useCallback(
    ({ width, height }: { width: number; height: number }) => {
      setReplaySetting('presentationWidth', width);
      setReplaySetting('presentationHeight', height);
    },
    [setReplaySetting]
  );

  return (
    <div className="space-y-4">
      {/* Presets Section */}
      <div className="relative mb-6">
        <div className="flex items-center gap-3 mb-3">
          <Sparkles size={18} className="text-[color:var(--color-warning-amber-400)]" />
          <span className="text-sm font-medium text-surface">Quick Presets</span>
          <Tooltip content="Apply a preset to quickly configure all replay settings at once. You can also save your own custom presets.">
            <HelpCircle size={14} className="text-[color:var(--color-neutral-gray-500)]" />
          </Tooltip>
        </div>

        {/* Preset Selector */}
        <div className="relative">
          <button
            type="button"
            onClick={() => setShowPresetDropdown(!showPresetDropdown)}
            className="w-full flex items-center justify-between px-4 py-3 bg-[color:var(--color-neutral-gray-800)] border border-[color:var(--color-neutral-gray-700)] rounded-lg text-surface hover:border-[color:var(--color-neutral-gray-600)] transition-colors"
          >
            <div className="flex items-center gap-3">
              <Bookmark size={16} className={activePreset ? 'text-flow-accent' : 'text-[color:var(--color-neutral-gray-500)]'} />
              <span>{activePreset ? activePreset.name : 'Select a preset...'}</span>
              {activePreset?.isBuiltIn && (
                <span className="text-xs px-2 py-0.5 bg-[color:var(--color-neutral-gray-700)] text-[color:var(--color-neutral-gray-400)] rounded">Built-in</span>
              )}
            </div>
            <ChevronDown size={16} className={`text-[color:var(--color-neutral-gray-400)] transition-transform ${showPresetDropdown ? 'rotate-180' : ''}`} />
          </button>

          {showPresetDropdown && (
            <>
              <div className="fixed inset-0 z-20" onClick={() => setShowPresetDropdown(false)} />
              <div className="absolute left-0 right-0 top-full mt-2 z-30 bg-[color:var(--color-neutral-gray-900)] border border-[color:var(--color-neutral-gray-700)] rounded-lg shadow-2xl overflow-hidden max-h-80 overflow-y-auto">
                <div className="px-3 py-2 text-xs font-medium text-[color:var(--color-neutral-gray-500)] uppercase tracking-wide bg-[color:var(--color-neutral-gray-800)]/50">
                  Built-in Presets
                </div>
                {BUILT_IN_PRESETS.map((preset) => (
                  <button
                    key={preset.id}
                    type="button"
                    onClick={() => handlePresetSelect(preset.id)}
                    className={`w-full flex items-center justify-between px-4 py-3 text-left hover:bg-[color:var(--color-neutral-gray-800)] transition-colors ${
                      activePresetId === preset.id ? 'bg-flow-accent/10 text-flow-accent' : 'text-surface'
                    }`}
                  >
                    <div className="flex items-center gap-3">
                      {activePresetId === preset.id ? <Check size={16} className="text-flow-accent" /> : <Bookmark size={16} className="text-[color:var(--color-neutral-gray-500)]" />}
                      <span>{preset.name}</span>
                    </div>
                  </button>
                ))}

                {userPresets.length > 0 && (
                  <>
                    <div className="px-3 py-2 text-xs font-medium text-[color:var(--color-neutral-gray-500)] uppercase tracking-wide bg-[color:var(--color-neutral-gray-800)]/50 border-t border-[color:var(--color-neutral-gray-700)]">
                      Your Presets
                    </div>
                    {userPresets.map((preset) => (
                      <div
                        key={preset.id}
                        className={`flex items-center justify-between hover:bg-[color:var(--color-neutral-gray-800)] transition-colors ${
                          activePresetId === preset.id ? 'bg-flow-accent/10' : ''
                        }`}
                      >
                        <button
                          type="button"
                          onClick={() => handlePresetSelect(preset.id)}
                          className={`flex-1 flex items-center gap-3 px-4 py-3 text-left ${
                            activePresetId === preset.id ? 'text-flow-accent' : 'text-surface'
                          }`}
                        >
                          {activePresetId === preset.id ? <Check size={16} className="text-flow-accent" /> : <Bookmark size={16} className="text-[color:var(--color-neutral-gray-500)]" />}
                          <span>{preset.name}</span>
                        </button>
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            setShowPresetDropdown(false);
                            setPresetToDelete(preset.id);
                          }}
                          className="p-2 mr-2 text-[color:var(--color-neutral-gray-500)] hover:text-[color:var(--color-danger-red-400)] hover:bg-[color:var(--color-danger-red-900)]/20 rounded transition-colors"
                          title="Delete preset"
                        >
                          <Trash2 size={14} />
                        </button>
                      </div>
                    ))}
                  </>
                )}

                <div className="border-t border-[color:var(--color-neutral-gray-700)] p-2 bg-[color:var(--color-neutral-gray-800)]/30">
                  <div className="flex gap-2">
                    <button
                      type="button"
                      onClick={() => { setShowPresetDropdown(false); onRandomize(); }}
                      className="flex-1 flex items-center justify-center gap-2 px-3 py-2 text-sm text-[color:var(--color-warning-amber-400)] hover:bg-[color:var(--color-warning-amber-900)]/20 rounded-lg transition-colors"
                    >
                      <Shuffle size={14} />
                      Random
                    </button>
                    <button
                      type="button"
                      onClick={() => { setShowPresetDropdown(false); onSavePreset(); }}
                      className="flex-1 flex items-center justify-center gap-2 px-3 py-2 text-sm text-flow-accent hover:bg-[color:var(--color-primary-blue-900)]/20 rounded-lg transition-colors"
                    >
                      <Save size={14} />
                      Save Current
                    </button>
                  </div>
                </div>
              </div>
            </>
          )}
        </div>

        {!activePreset && (
          <p className="mt-2 text-xs text-[color:var(--color-neutral-gray-500)] flex items-center gap-1">
            <HelpCircle size={12} />
            Settings have been customized. Save as a preset to reuse them.
          </p>
        )}
      </div>

      <div className="relative my-6">
        <div className="absolute inset-0 flex items-center" aria-hidden="true">
          <div className="w-full border-t border-[color:var(--color-neutral-gray-700)]"></div>
        </div>
        <div className="relative flex justify-center">
          <span className="bg-flow-bg px-3 text-xs text-[color:var(--color-neutral-gray-500)] uppercase tracking-wider">Individual Settings</span>
        </div>
      </div>

      <SettingSection title="Replay Mode" tooltip="Choose the overall replay framing style.">
        <ReplayPresentationModeSettings
          presentation={replay.presentation}
          onChange={(value) => setReplaySetting('presentation', value)}
          variant="settings"
        />
      </SettingSection>

      {replay.presentation.showBrowserFrame && (
        <SettingSection title="Browser Chrome" tooltip="Choose how the browser window frame looks.">
          <ReplayChromeSettings
            chromeTheme={replay.chromeTheme}
            browserScale={replay.browserScale}
            onChromeThemeChange={(v) => setReplaySetting('chromeTheme', v)}
            onBrowserScaleChange={(next) => setReplaySetting('browserScale', next)}
            variant="settings"
          />
        </SettingSection>
      )}

      <SettingSection title="Replay Dimensions" tooltip="Set the default canvas size for styled replays.">
        <ViewportPicker
          value={{ width: replay.presentationWidth, height: replay.presentationHeight }}
          onChange={handleViewportChange}
          useCustom={replay.useCustomDimensions}
          onUseCustomChange={(v) => setReplaySetting('useCustomDimensions', v)}
          showCustomToggle={true}
          variant="dark"
        />
      </SettingSection>

      {replay.presentation.showDesktop && (
        <SettingSection title="Background" tooltip="The backdrop behind the browser window.">
          <div className="space-y-4">
            <ReplayBackgroundSettings
              background={replay.background}
              onBackgroundChange={(value) => setReplaySetting('background', value)}
              variant="settings"
            />
          </div>
        </SettingSection>
      )}

      {replay.presentation.showDesktop && replay.presentation.showDeviceFrame && (
        <SettingSection title="Device Frame" tooltip="A hardware-style frame around the desktop stage.">
          <ReplayDeviceFrameSettings
            deviceFrameTheme={replay.deviceFrameTheme}
            onDeviceFrameThemeChange={(value) => setReplaySetting('deviceFrameTheme', value)}
            variant="settings"
          />
        </SettingSection>
      )}

      <SettingSection title="Cursor" tooltip="Style the virtual cursor shown during replay.">
        <ReplayCursorSettings
          cursorTheme={replay.cursorTheme}
          cursorInitialPosition={replay.cursorInitialPosition}
          cursorClickAnimation={replay.cursorClickAnimation}
          cursorScale={replay.cursorScale}
          onCursorThemeChange={(v) => setReplaySetting('cursorTheme', v)}
          onCursorInitialPositionChange={(v) => setReplaySetting('cursorInitialPosition', v)}
          onCursorClickAnimationChange={(v) => setReplaySetting('cursorClickAnimation', v)}
          onCursorScaleChange={(next) => setReplaySetting('cursorScale', next)}
          variant="settings"
        />
      </SettingSection>

      <SettingSection title="Cursor Motion" tooltip="Controls how the cursor moves between actions." defaultOpen={false}>
        <div className="space-y-4">
          <div>
            <label className="text-sm text-[color:var(--color-neutral-gray-400)] mb-2 block">Speed Profile</label>
            <OptionGrid
              options={SPEED_PROFILE_OPTIONS}
              value={replay.cursorSpeedProfile}
              onChange={(v) => setReplaySetting('cursorSpeedProfile', v)}
              columns={3}
            />
          </div>
          <div>
            <label className="text-sm text-[color:var(--color-neutral-gray-400)] mb-2 block">Path Style</label>
            <OptionGrid
              options={PATH_STYLE_OPTIONS}
              value={replay.cursorPathStyle}
              onChange={(v) => setReplaySetting('cursorPathStyle', v)}
              columns={3}
            />
          </div>
        </div>
      </SettingSection>

      <SettingSection title="Playback" tooltip="Control timing and behavior of replay animations." defaultOpen={false}>
        <div className="space-y-5">
          <div>
            <div className="flex items-center justify-between mb-2">
              <label className="text-sm text-[color:var(--color-neutral-gray-300)]">Frame Duration</label>
              <span className="text-sm font-medium text-flow-accent">{(replay.frameDuration / 1000).toFixed(1)}s</span>
            </div>
            <RangeSlider
              min={800}
              max={6000}
              step={100}
              value={replay.frameDuration}
              onChange={(next) => setReplaySetting('frameDuration', next)}
              ariaLabel="Frame duration"
            />
            <div className="flex justify-between text-xs text-[color:var(--color-neutral-gray-500)] mt-1">
              <span>Fast (0.8s)</span>
              <span>Slow (6s)</span>
            </div>
          </div>
          <ToggleSwitch
            checked={replay.autoPlay}
            onChange={(v) => setReplaySetting('autoPlay', v)}
            label="Auto-play replays"
            description="Start playing immediately when opened"
            className="border-t border-[color:var(--color-neutral-gray-800)]"
          />
          <ToggleSwitch
            checked={replay.loop}
            onChange={(v) => setReplaySetting('loop', v)}
            label="Loop replays"
            description="Restart automatically when finished"
            className="border-t border-[color:var(--color-neutral-gray-800)]"
          />
        </div>
      </SettingSection>

      <div className="relative my-6">
        <div className="absolute inset-0 flex items-center" aria-hidden="true">
          <div className="w-full border-t border-[color:var(--color-neutral-gray-700)]"></div>
        </div>
        <div className="relative flex justify-center">
          <span className="bg-flow-bg px-3 text-xs text-[color:var(--color-neutral-gray-500)] uppercase tracking-wider">Branding</span>
        </div>
      </div>

      <SettingSection title="Watermark" tooltip="Add a logo overlay to your replays.">
        <WatermarkSettings />
      </SettingSection>


      <SettingSection title="Intro Card" tooltip="Show a title slide before the replay starts." defaultOpen={false}>
        <IntroCardSettings />
      </SettingSection>

      <SettingSection title="Outro Card" tooltip="Show a closing slide with CTA after the replay ends." defaultOpen={false}>
        <OutroCardSettings />
      </SettingSection>

      {/* Delete Preset Confirmation */}
      <AlertDialog
        open={!!presetToDelete}
        title="Delete Preset"
        description="Are you sure you want to delete this preset? This action cannot be undone."
        destructive
        onConfirm={() => {
          if (presetToDelete) handleDeletePreset(presetToDelete);
        }}
        onCancel={() => setPresetToDelete(null)}
        confirmLabel="Delete"
        closeLabel="Close delete preset confirmation"
      />
    </div>
  );
}
