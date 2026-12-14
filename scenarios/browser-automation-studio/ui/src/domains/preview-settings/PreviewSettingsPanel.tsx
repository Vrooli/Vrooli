/**
 * PreviewSettingsPanel Component
 *
 * Unified settings panel for the Record page preview.
 * Combines stream quality settings and replay styling into
 * a tabbed interface with horizontal tab navigation.
 *
 * This is an inline panel (not a modal) that pushes the main
 * content aside, allowing users to see replay changes in real-time.
 *
 * Features:
 * - Resizable width with persistence
 * - Horizontal scrollable tab navigation
 * - Keyboard shortcuts (Escape to close)
 */

import { useState, useCallback, useEffect, type CSSProperties } from 'react';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';
import { PreviewSettingsSidebar } from './PreviewSettingsSidebar';
import { PreviewSettingsHeader } from './PreviewSettingsHeader';
import { usePreviewSettings } from './usePreviewSettings';
import { usePreviewSettingsPanel } from './usePreviewSettingsPanel';
import {
  StreamSection,
  VisualSection,
  CursorSection,
  PlaybackSection,
  BrandingSection,
} from './sections';
import type { SectionId } from './types';

interface PreviewSettingsPanelProps {
  /** Whether the panel is open */
  isOpen: boolean;
  /** Callback to close the panel */
  onClose: () => void;
  /** Session ID for live stream settings updates */
  sessionId: string | null;
}

export function PreviewSettingsPanel({
  isOpen,
  onClose,
  sessionId,
}: PreviewSettingsPanelProps) {
  const [showSavePresetDialog, setShowSavePresetDialog] = useState(false);
  const [newPresetName, setNewPresetName] = useState('');

  const {
    activeSection,
    setActiveSection,
    streamPreset,
    streamSettings,
    showStats,
    hasActiveSession,
    onStreamPresetChange,
    onStreamSettingsChange,
    onShowStatsChange,
    replay,
    setReplaySetting,
    onRandomize,
    onSavePreset,
  } = usePreviewSettings({ sessionId });

  const {
    width,
    minWidth,
    maxWidth,
    isResizing,
    handleResizeStart,
    handleResizeKeyDown,
  } = usePreviewSettingsPanel();
  const panelSizeStyle = { '--preview-settings-width': `${width}px` } as CSSProperties;

  // Handle Escape key to close panel
  useEffect(() => {
    if (!isOpen) return;

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !showSavePresetDialog) {
        onClose();
      }
    };

    document.addEventListener('keydown', handleKeyDown);
    return () => document.removeEventListener('keydown', handleKeyDown);
  }, [isOpen, onClose, showSavePresetDialog]);

  const handleSavePreset = useCallback(() => {
    const trimmedName = newPresetName.trim();
    if (!trimmedName) return;
    onSavePreset(trimmedName);
    setNewPresetName('');
    setShowSavePresetDialog(false);
  }, [newPresetName, onSavePreset]);

  const renderSection = (section: SectionId) => {
    switch (section) {
      case 'stream':
        return (
          <StreamSection
            preset={streamPreset}
            settings={streamSettings}
            showStats={showStats}
            hasActiveSession={hasActiveSession}
            onPresetChange={onStreamPresetChange}
            onSettingsChange={onStreamSettingsChange}
            onShowStatsChange={onShowStatsChange}
          />
        );

      case 'visual':
        return (
          <VisualSection
            presentation={replay.presentation}
            background={replay.background}
            chromeTheme={replay.chromeTheme}
            browserScale={replay.browserScale}
            deviceFrameTheme={replay.deviceFrameTheme}
            onPresentationChange={(v) => setReplaySetting('presentation', v)}
            onBackgroundChange={(v) => setReplaySetting('background', v)}
            onChromeThemeChange={(v) => setReplaySetting('chromeTheme', v)}
            onBrowserScaleChange={(v) => setReplaySetting('browserScale', v)}
            onDeviceFrameThemeChange={(v) => setReplaySetting('deviceFrameTheme', v)}
          />
        );

      case 'cursor':
        return (
          <CursorSection
            cursorTheme={replay.cursorTheme}
            cursorInitialPosition={replay.cursorInitialPosition}
            cursorClickAnimation={replay.cursorClickAnimation}
            cursorScale={replay.cursorScale}
            cursorSpeedProfile={replay.cursorSpeedProfile}
            cursorPathStyle={replay.cursorPathStyle}
            onCursorThemeChange={(v) => setReplaySetting('cursorTheme', v)}
            onCursorInitialPositionChange={(v) => setReplaySetting('cursorInitialPosition', v)}
            onCursorClickAnimationChange={(v) => setReplaySetting('cursorClickAnimation', v)}
            onCursorScaleChange={(v) => setReplaySetting('cursorScale', v)}
            onCursorSpeedProfileChange={(v) => setReplaySetting('cursorSpeedProfile', v)}
            onCursorPathStyleChange={(v) => setReplaySetting('cursorPathStyle', v)}
          />
        );

      case 'playback':
        return (
          <PlaybackSection
            presentationWidth={replay.presentationWidth}
            presentationHeight={replay.presentationHeight}
            useCustomDimensions={replay.useCustomDimensions}
            frameDuration={replay.frameDuration}
            autoPlay={replay.autoPlay}
            loop={replay.loop}
            onPresentationWidthChange={(v) => setReplaySetting('presentationWidth', v)}
            onPresentationHeightChange={(v) => setReplaySetting('presentationHeight', v)}
            onUseCustomDimensionsChange={(v) => setReplaySetting('useCustomDimensions', v)}
            onFrameDurationChange={(v) => setReplaySetting('frameDuration', v)}
            onAutoPlayChange={(v) => setReplaySetting('autoPlay', v)}
            onLoopChange={(v) => setReplaySetting('loop', v)}
          />
        );

      case 'branding':
        return <BrandingSection />;

      default:
        return null;
    }
  };

  if (!isOpen) return null;

  return (
    <>
      {/* Side Panel */}
      <div
        className="relative h-full w-[var(--preview-settings-width)] min-w-[var(--preview-settings-width)] border-l border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-800)] bg-app-surface dark:bg-[color:var(--color-neutral-gray-900)] flex flex-col shrink-0 animate-slide-in-right"
        style={panelSizeStyle}
        role="dialog"
        aria-label="Preview settings"
      >
        {/* Resize Handle - on left edge */}
        <div
          onMouseDown={handleResizeStart}
          onKeyDown={handleResizeKeyDown}
          role="separator"
          aria-orientation="vertical"
          aria-label="Resize panel"
          aria-valuemin={minWidth}
          aria-valuemax={maxWidth}
          aria-valuenow={width}
          tabIndex={0}
          className={`absolute top-0 left-0 w-1 h-full cursor-col-resize hover:bg-[color:var(--color-primary-blue-500)]/50 active:bg-[color:var(--color-primary-blue-500)] transition-colors z-10 focus-visible:outline focus-visible:outline-2 focus-visible:outline-flow-accent focus-visible:outline-offset-2 ${isResizing ? 'bg-[color:var(--color-primary-blue-500)]' : ''}`}
        />

        <PreviewSettingsHeader
          onClose={onClose}
          onRandomize={onRandomize}
          onSavePreset={() => setShowSavePresetDialog(true)}
        />

        <PreviewSettingsSidebar
          activeSection={activeSection}
          onSectionChange={setActiveSection}
          renderSection={renderSection}
        />
      </div>

      {/* Save Preset Dialog - remains as modal */}
      <ResponsiveDialog
        open={showSavePresetDialog}
        onClose={() => setShowSavePresetDialog(false)}
        title="Save preset"
        closeLabel="Close save preset dialog"
        size="sm"
        footer={
          <>
            <button
              type="button"
              onClick={() => setShowSavePresetDialog(false)}
              className="flex-1 px-4 py-2 text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)] hover:bg-[color:var(--color-neutral-gray-100)] dark:hover:bg-[color:var(--color-neutral-gray-800)] rounded-lg transition-colors"
            >
              Cancel
            </button>
            <button
              type="button"
              onClick={handleSavePreset}
              disabled={!newPresetName.trim()}
              className="flex-1 px-4 py-2 bg-[color:var(--color-primary-blue-500)] text-[color:var(--color-contrast-light)] rounded-lg hover:bg-app-primary transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
            >
              Save Preset
            </button>
          </>
        }
      >
        <div className="p-6">
          <p className="text-sm text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mb-4">
            Name this replay style for reuse.
          </p>
          <input
            type="text"
            value={newPresetName}
            onChange={(e) => setNewPresetName(e.target.value)}
            placeholder="My replay preset"
            className="w-full px-3 py-2 text-sm bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-800)] border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] rounded-lg text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)] focus:outline-none focus:ring-2 focus:ring-[color:var(--color-primary-blue-500)]/50 mb-4"
            autoFocus
            aria-label="Preset name"
            onKeyDown={(event) => {
              if (event.key === 'Enter') handleSavePreset();
            }}
          />
        </div>
      </ResponsiveDialog>
    </>
  );
}
