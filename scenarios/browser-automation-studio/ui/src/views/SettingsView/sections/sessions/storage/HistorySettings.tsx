import { useCallback, useState } from 'react';
import { Camera, Clock, Database } from 'lucide-react';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';
import type { HistorySettings as HistorySettingsType } from '@/domains/recording';

interface HistorySettingsProps {
  settings: HistorySettingsType;
  loading?: boolean;
  onUpdate: (settings: Partial<HistorySettingsType>) => Promise<boolean>;
  onClose: () => void;
}

export function HistorySettings({ settings, loading, onUpdate, onClose }: HistorySettingsProps) {
  const [localSettings, setLocalSettings] = useState<HistorySettingsType>({
    maxEntries: settings.maxEntries,
    retentionDays: settings.retentionDays,
    captureThumbnails: settings.captureThumbnails,
  });
  const [hasChanges, setHasChanges] = useState(false);

  const handleChange = useCallback(
    (field: keyof HistorySettingsType, value: number | boolean) => {
      setLocalSettings((prev) => {
        const updated = { ...prev, [field]: value };
        setHasChanges(
          updated.maxEntries !== settings.maxEntries ||
            updated.retentionDays !== settings.retentionDays ||
            updated.captureThumbnails !== settings.captureThumbnails
        );
        return updated;
      });
    },
    [settings]
  );

  const handleSave = useCallback(async () => {
    const success = await onUpdate(localSettings);
    if (success) {
      setHasChanges(false);
      onClose();
    }
  }, [localSettings, onUpdate, onClose]);

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      title="History Settings"
      closeLabel="Close history settings"
      size="sm"
      contentPadding="comfortable"
      footer={
        <>
          <button
            onClick={onClose}
            className="px-4 py-2 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] bg-app-surface dark:bg-[color:var(--color-neutral-gray-800)] border border-[color:var(--color-neutral-gray-300)] dark:border-[color:var(--color-neutral-gray-600)] rounded-md hover:bg-[color:var(--color-neutral-gray-50)] dark:hover:bg-[color:var(--color-neutral-gray-700)]"
          >
            Cancel
          </button>
          <button
            onClick={handleSave}
            disabled={loading || !hasChanges}
            className="px-4 py-2 text-sm font-medium text-[color:var(--color-contrast-light)] bg-app-primary rounded-md hover:bg-[color:var(--color-primary-blue-700)] disabled:opacity-50 disabled:cursor-not-allowed"
          >
            {loading ? 'Saving...' : 'Save Settings'}
          </button>
        </>
      }
    >
        <div className="p-4 space-y-4">
          {/* Max Entries */}
          <div className="space-y-2">
            <label className="flex items-center gap-2 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)]">
              <Database size={14} />
              Maximum Entries
            </label>
            <div className="flex items-center gap-3">
              <input
                type="range"
                min="10"
                max="1000"
                step="10"
                value={localSettings.maxEntries}
                onChange={(e) => handleChange('maxEntries', parseInt(e.target.value, 10))}
                className="flex-1"
              />
              <input
                type="number"
                min="10"
                max="1000"
                value={localSettings.maxEntries}
                onChange={(e) => {
                  const value = parseInt(e.target.value, 10);
                  if (!isNaN(value) && value >= 10 && value <= 1000) {
                    handleChange('maxEntries', value);
                  }
                }}
                className="w-20 px-2 py-1 text-sm text-center border border-[color:var(--color-neutral-gray-300)] dark:border-[color:var(--color-neutral-gray-600)] rounded bg-app-surface dark:bg-[color:var(--color-neutral-gray-800)] text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)]"
              />
            </div>
            <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">
              Maximum number of history entries to store. Oldest entries are removed first.
            </p>
          </div>

          {/* Retention Days */}
          <div className="space-y-2">
            <label className="flex items-center gap-2 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)]">
              <Clock size={14} />
              Retention Period (Days)
            </label>
            <div className="flex items-center gap-3">
              <input
                type="range"
                min="0"
                max="365"
                step="1"
                value={localSettings.retentionDays}
                onChange={(e) => handleChange('retentionDays', parseInt(e.target.value, 10))}
                className="flex-1"
              />
              <input
                type="number"
                min="0"
                max="365"
                value={localSettings.retentionDays}
                onChange={(e) => {
                  const value = parseInt(e.target.value, 10);
                  if (!isNaN(value) && value >= 0 && value <= 365) {
                    handleChange('retentionDays', value);
                  }
                }}
                className="w-20 px-2 py-1 text-sm text-center border border-[color:var(--color-neutral-gray-300)] dark:border-[color:var(--color-neutral-gray-600)] rounded bg-app-surface dark:bg-[color:var(--color-neutral-gray-800)] text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)]"
              />
            </div>
            <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">
              Entries older than this are automatically removed. Set to 0 for unlimited retention.
            </p>
          </div>

          {/* Capture Thumbnails */}
          <div className="space-y-2">
            <label className="flex items-center gap-2 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)]">
              <Camera size={14} />
              Capture Thumbnails
            </label>
            <div className="flex items-center gap-3">
              <button
                onClick={() => handleChange('captureThumbnails', !localSettings.captureThumbnails)}
                className={`relative inline-flex h-6 w-11 items-center rounded-full transition-colors ${
                  localSettings.captureThumbnails
                    ? 'bg-app-primary'
                    : 'bg-[color:var(--color-neutral-gray-300)] dark:bg-[color:var(--color-neutral-gray-600)]'
                }`}
              >
                <span
                  className={`inline-block h-4 w-4 transform rounded-full bg-app-surface transition-transform ${
                    localSettings.captureThumbnails ? 'translate-x-6' : 'translate-x-1'
                  }`}
                />
              </button>
              <span className="text-sm text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)]">
                {localSettings.captureThumbnails ? 'Enabled' : 'Disabled'}
              </span>
            </div>
            <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">
              Store thumbnail screenshots for visual history browsing. Disabling reduces storage usage.
            </p>
          </div>
        </div>

    </ResponsiveDialog>
  );
}
