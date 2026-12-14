/**
 * ExportStylizationSidebar - Left sidebar with stylization controls for export dialog.
 *
 * Provides Visual, Cursor, and Branding tabs for customizing the export appearance.
 * Only visible when stylization mode is set to "stylized".
 *
 * Reuses the same section components as the Record page's PreviewSettingsPanel,
 * excluding the Stream/Quality tab (not relevant for export).
 *
 * Features:
 * - Resizable width with persistence
 * - Shows message when stylization doesn't apply to selected format
 *
 * @module export/components
 */

import { useState, type CSSProperties } from "react";
import { Eye, MousePointer2, Sparkles, AlertCircle } from "lucide-react";
import clsx from "clsx";
import { useSettingsStore } from "@stores/settingsStore";
import {
  VisualSection,
  CursorSection,
  BrandingSection,
} from "@/domains/preview-settings/sections";
import { useExportSidebarResize } from "./useExportSidebarResize";

// =============================================================================
// Types
// =============================================================================

export type ExportSidebarSection = "visual" | "cursor" | "branding";

interface SectionConfig {
  id: ExportSidebarSection;
  label: string;
  icon: React.ReactNode;
}

const SIDEBAR_SECTIONS: SectionConfig[] = [
  { id: "visual", label: "Visual", icon: <Eye size={16} /> },
  { id: "cursor", label: "Cursor", icon: <MousePointer2 size={16} /> },
  { id: "branding", label: "Branding", icon: <Sparkles size={16} /> },
];

// =============================================================================
// Main Component
// =============================================================================

export interface ExportStylizationSidebarProps {
  className?: string;
  /** Whether stylization applies to the currently selected format */
  stylizationApplies?: boolean;
  recordedVideo?: boolean;
}

/**
 * Left sidebar for export stylization controls.
 * Contains tabs for Visual, Cursor, and Branding settings.
 */
export function ExportStylizationSidebar({
  className,
  stylizationApplies = true,
  recordedVideo = false,
}: ExportStylizationSidebarProps) {
  const [activeSection, setActiveSection] = useState<ExportSidebarSection>("visual");

  // Get replay settings from the Zustand store
  const { replay, setReplaySetting } = useSettingsStore();

  // Get resize functionality
  const { width, minWidth, maxWidth, isResizing, handleResizeStart, handleResizeKeyDown } = useExportSidebarResize();
  const sidebarSizeStyle = { '--export-stylization-width': `${width}px` } as CSSProperties;

  return (
    <div
      className={clsx(
        "relative w-[var(--export-stylization-width)] min-w-[var(--export-stylization-width)] border-r border-[color:var(--color-neutral-gray-800)] flex flex-col bg-[color:var(--color-neutral-slate-950)]/40 shrink-0",
        className,
      )}
      style={sidebarSizeStyle}
    >
      {/* Resize Handle - on right edge */}
      <div
        className={clsx(
          "absolute top-0 right-0 w-1 h-full cursor-col-resize hover:bg-[color:var(--color-primary-blue-500)]/50 active:bg-[color:var(--color-primary-blue-500)] transition-colors z-10",
          isResizing && "bg-[color:var(--color-primary-blue-500)]",
          "focus-visible:outline focus-visible:outline-2 focus-visible:outline-flow-accent focus-visible:outline-offset-2",
        )}
        onMouseDown={handleResizeStart}
        onKeyDown={handleResizeKeyDown}
        role="separator"
        aria-orientation="vertical"
        aria-label="Resize sidebar"
        aria-valuemin={minWidth}
        aria-valuemax={maxWidth}
        aria-valuenow={width}
        tabIndex={0}
      />

      {/* Tab Navigation */}
      <nav className="flex border-b border-[color:var(--color-neutral-gray-800)]">
        {SIDEBAR_SECTIONS.map((section) => {
          const isActive = activeSection === section.id;
          return (
            <button
              key={section.id}
              type="button"
              onClick={() => setActiveSection(section.id)}
              className={clsx(
                "flex-1 flex items-center justify-center gap-1.5 px-3 py-2.5 text-xs font-medium transition-colors",
                isActive
                  ? "text-[color:var(--color-primary-blue-400)] bg-[color:var(--color-primary-blue-900)]/20 border-b-2 border-[color:var(--color-primary-blue-500)]"
                  : "text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-neutral-gray-200)] hover:bg-[color:var(--color-neutral-gray-800)]/50",
              )}
            >
              <span className={isActive ? "text-[color:var(--color-primary-blue-400)]" : ""}>{section.icon}</span>
              <span>{section.label}</span>
            </button>
          );
        })}
      </nav>

      {/* Section Content */}
      <div className="flex-1 overflow-y-auto p-4">
        {/* Warning when stylization doesn't apply */}
        {!stylizationApplies && (
          <div className="mb-4 p-3 rounded-lg border border-[color:var(--color-warning-amber-500)]/30 bg-[color:var(--color-warning-amber-500)]/10">
            <div className="flex items-start gap-2">
              <AlertCircle size={16} className="text-[color:var(--color-warning-amber-400)] shrink-0 mt-0.5" />
              <div className="text-xs text-[color:var(--color-warning-amber-200)]">
                <p className="font-medium">Stylization not applicable</p>
                <p className="text-[color:var(--color-warning-amber-300)]/80 mt-1">
                  The selected format (JSON Package) exports raw data. Stylization settings will
                  apply when you select a video format (MP4, GIF).
                </p>
              </div>
            </div>
          </div>
        )}

        {activeSection === "visual" && (
          <VisualSection
            presentation={replay.presentation}
            background={replay.background}
            chromeTheme={replay.chromeTheme}
            browserScale={replay.browserScale}
            deviceFrameTheme={replay.deviceFrameTheme}
            onPresentationChange={(v) => setReplaySetting("presentation", v)}
            onBackgroundChange={(v) => setReplaySetting("background", v)}
            onChromeThemeChange={(v) => setReplaySetting("chromeTheme", v)}
            onBrowserScaleChange={(v) => setReplaySetting("browserScale", v)}
            onDeviceFrameThemeChange={(v) => setReplaySetting("deviceFrameTheme", v)}
          />
        )}
        {activeSection === "cursor" && recordedVideo && <p className="text-sm text-[color:var(--color-neutral-slate-300)]">The pointer is part of this recording. Choose its appearance before capture. Select slideshow replay to edit pointer trails.</p>}
        {activeSection === "cursor" && !recordedVideo && (
          <CursorSection
            cursorTheme={replay.cursorTheme}
            cursorInitialPosition={replay.cursorInitialPosition}
            cursorClickAnimation={replay.cursorClickAnimation}
            cursorScale={replay.cursorScale}
            cursorSpeedProfile={replay.cursorSpeedProfile}
            cursorPathStyle={replay.cursorPathStyle}
            onCursorThemeChange={(v) => setReplaySetting("cursorTheme", v)}
            onCursorInitialPositionChange={(v) => setReplaySetting("cursorInitialPosition", v)}
            onCursorClickAnimationChange={(v) => setReplaySetting("cursorClickAnimation", v)}
            onCursorScaleChange={(v) => setReplaySetting("cursorScale", v)}
            onCursorSpeedProfileChange={(v) => setReplaySetting("cursorSpeedProfile", v)}
            onCursorPathStyleChange={(v) => setReplaySetting("cursorPathStyle", v)}
          />
        )}
        {activeSection === "branding" && <>{recordedVideo && <p className="mb-3 text-sm text-[color:var(--color-neutral-slate-300)]">Intro and outro cards need a slideshow replay or a separate edit. Watermarks can be applied to this recording.</p>}<BrandingSection /></>}
      </div>
    </div>
  );
}

export default ExportStylizationSidebar;
