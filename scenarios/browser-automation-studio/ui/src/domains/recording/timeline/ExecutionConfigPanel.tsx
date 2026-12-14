/**
 * ExecutionConfigPanel Component
 *
 * A collapsible panel for configuring execution settings before running a workflow.
 * Extracted from WorkflowCreationForm's advanced settings for reuse in WorkflowInfoCard.
 *
 * Features:
 * - Navigation wait strategy
 * - Action timeout
 * - Viewport size
 * - Continue on error toggle
 * - Artifact collection profile (optional)
 */

import { useState, useCallback, useEffect } from 'react';
import { ChevronDown, ChevronRight, Settings2 } from 'lucide-react';
import type { NavigationWaitUntil } from '@/types/workflow';
import { ArtifactProfileSelector } from '@/domains/executions/components/ArtifactProfileSelector';
import { ViewportPicker } from '@shared/ui';
import { DEFAULT_EXECUTION_SETTINGS, NAVIGATION_WAIT_OPTIONS } from './executionConfigConstants';
import type { ExecutionConfigSettings } from './executionConfigTypes';

// ============================================================================
// Types
// ============================================================================

export type { ExecutionConfigSettings } from './executionConfigTypes';

export interface ExecutionConfigPanelProps {
  /** Initial values from workflow settings */
  defaults: ExecutionConfigSettings;
  /** Current values (controlled mode) */
  value?: ExecutionConfigSettings;
  /** Callback when settings change */
  onChange: (settings: ExecutionConfigSettings) => void;
  /** Whether panel is collapsed */
  collapsed?: boolean;
  /** Callback when collapse state changes */
  onCollapseChange?: (collapsed: boolean) => void;
  /** Show artifact profile selector */
  showArtifactProfile?: boolean;
  /** Additional CSS classes */
  className?: string;
}

// ============================================================================
// Component
// ============================================================================

export function ExecutionConfigPanel({
  defaults,
  value,
  onChange,
  collapsed: controlledCollapsed,
  onCollapseChange,
  showArtifactProfile = true,
  className = '',
}: ExecutionConfigPanelProps) {
  // Use controlled collapsed state if provided, otherwise internal
  const [internalCollapsed, setInternalCollapsed] = useState(true);
  const collapsed = controlledCollapsed ?? internalCollapsed;

  // Initialize settings from defaults
  const [settings, setSettings] = useState<ExecutionConfigSettings>(() => ({
    ...DEFAULT_EXECUTION_SETTINGS,
    ...defaults,
  }));

  // Sync with controlled value if provided
  useEffect(() => {
    if (value) {
      setSettings(value);
    }
  }, [value]);

  // Update a single setting
  const updateSetting = useCallback(
    <K extends keyof ExecutionConfigSettings>(key: K, newValue: ExecutionConfigSettings[K]) => {
      setSettings((prev) => {
        const updated = { ...prev, [key]: newValue };
        onChange(updated);
        return updated;
      });
    },
    [onChange]
  );

  const handleToggleCollapse = useCallback(() => {
    const newCollapsed = !collapsed;
    if (onCollapseChange) {
      onCollapseChange(newCollapsed);
    } else {
      setInternalCollapsed(newCollapsed);
    }
  }, [collapsed, onCollapseChange]);

  return (
    <div className={`bg-app-surface dark:bg-[color:var(--color-neutral-gray-800)] rounded-lg border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] overflow-hidden ${className}`}>
      {/* Collapse Header */}
      <button
        type="button"
        onClick={handleToggleCollapse}
        className="w-full flex items-center justify-between p-4 text-left hover:bg-[color:var(--color-neutral-gray-50)] dark:hover:bg-[color:var(--color-neutral-gray-700)]/50 transition-colors"
      >
        <div className="flex items-center gap-2">
          <Settings2 size={16} className="text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]" />
          <span className="text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)]">
            Execution Settings
          </span>
        </div>
        {collapsed ? (
          <ChevronRight size={16} className="text-[color:var(--color-neutral-gray-400)]" />
        ) : (
          <ChevronDown size={16} className="text-[color:var(--color-neutral-gray-400)]" />
        )}
      </button>

      {/* Expanded Settings */}
      {!collapsed && (
        <div className="border-t border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] divide-y divide-[color:var(--color-neutral-gray-200)] dark:divide-[color:var(--color-neutral-gray-700)]">
          {/* Navigation Wait */}
          <div className="p-4">
            <label className="block text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] mb-2">
              Navigation Wait
            </label>
            <select
              value={settings.navigationWaitUntil}
              onChange={(e) => updateSetting('navigationWaitUntil', e.target.value as NavigationWaitUntil)}
              className="w-full px-3 py-2 text-sm border border-[color:var(--color-neutral-gray-300)] dark:border-[color:var(--color-neutral-gray-600)] rounded-lg bg-app-surface dark:bg-[color:var(--color-neutral-gray-900)] text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)] focus:outline-none focus:ring-2 focus:ring-[color:var(--color-primary-blue-500)] focus:border-transparent"
            >
              {NAVIGATION_WAIT_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </select>
            <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mt-1.5">
              {NAVIGATION_WAIT_OPTIONS.find((o) => o.value === settings.navigationWaitUntil)?.description}
            </p>
          </div>

          {/* Action Timeout */}
          <div className="p-4">
            <label className="block text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] mb-2">
              Action Timeout
            </label>
            <div className="flex items-center gap-2">
              <input
                type="number"
                min={1}
                max={300}
                value={settings.actionTimeoutSeconds}
                onChange={(e) =>
                  updateSetting(
                    'actionTimeoutSeconds',
                    Math.max(1, Math.min(300, parseInt(e.target.value) || 30))
                  )
                }
                className="w-24 px-3 py-2 text-sm border border-[color:var(--color-neutral-gray-300)] dark:border-[color:var(--color-neutral-gray-600)] rounded-lg bg-app-surface dark:bg-[color:var(--color-neutral-gray-900)] text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)] focus:outline-none focus:ring-2 focus:ring-[color:var(--color-primary-blue-500)] focus:border-transparent"
              />
              <span className="text-sm text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">seconds</span>
            </div>
            <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mt-1.5">
              How long to wait for elements before timing out.
            </p>
          </div>

          {/* Viewport Size */}
          <div className="p-4">
            <label className="block text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] mb-2">
              Viewport Size
            </label>
            <ViewportPicker
              value={{ width: settings.viewportWidth, height: settings.viewportHeight }}
              onChange={({ width, height }) => {
                updateSetting('viewportWidth', width);
                updateSetting('viewportHeight', height);
              }}
              showCustomToggle={false}
              variant="light"
            />
          </div>

          {/* Continue on Error */}
          <div className="p-4">
            <div className="flex items-center justify-between">
              <div>
                <label className="text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)]">
                  Continue on Error
                </label>
                <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mt-0.5">
                  Keep running even if a step fails.
                </p>
              </div>
              <button
                type="button"
                role="switch"
                aria-checked={settings.continueOnError}
                onClick={() => updateSetting('continueOnError', !settings.continueOnError)}
                className={`relative w-11 h-6 rounded-full transition-colors ${
                  settings.continueOnError ? 'bg-[color:var(--color-primary-blue-500)]' : 'bg-[color:var(--color-neutral-gray-300)] dark:bg-[color:var(--color-neutral-gray-600)]'
                }`}
              >
                <span
                  className={`absolute top-0.5 left-0.5 w-5 h-5 bg-app-surface rounded-full shadow transition-transform ${
                    settings.continueOnError ? 'translate-x-5' : 'translate-x-0'
                  }`}
                />
              </button>
            </div>
          </div>

          {/* Artifact Collection Profile */}
          {showArtifactProfile && (
            <div className="p-4">
              <label className="block text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] mb-2">
                Artifact Collection
              </label>
              <ArtifactProfileSelector className="w-full" />
              <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mt-1.5">
                What data to collect during execution (screenshots, logs, network, etc.).
              </p>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

export default ExecutionConfigPanel;
