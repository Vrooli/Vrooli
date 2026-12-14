import type { ProfilePreset } from '@/domains/recording/types/types';
import { PRESET_METADATA } from './presets';

interface PresetsSectionProps {
  preset: ProfilePreset;
  onPresetChange: (preset: ProfilePreset) => void;
}

export function PresetsSection({ preset, onPresetChange }: PresetsSectionProps) {
  return (
    <div className="space-y-4">
      <p className="text-sm text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)]">
        Choose a preset to configure interaction behavior and legacy browser signal options. Site compatibility is not
        implied; you can customize individual settings in other tabs.
      </p>
      <div className="grid grid-cols-2 gap-4">
        {PRESET_METADATA.map((p) => (
          <button
            key={p.id}
            onClick={() => onPresetChange(p.id)}
            className={`p-4 rounded-lg border-2 text-left transition-colors ${
              preset === p.id
                ? 'border-[color:var(--color-primary-blue-500)] bg-[color:var(--color-primary-blue-50)] dark:bg-[color:var(--color-primary-blue-900)]/20'
                : 'border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] hover:border-[color:var(--color-neutral-gray-300)] dark:hover:border-[color:var(--color-neutral-gray-600)]'
            }`}
          >
            <div className="flex items-center gap-2">
              <span className="font-medium text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)]">{p.name}</span>
              {p.recommended && (
                <span className="text-xs px-2 py-0.5 rounded-full bg-[color:var(--color-success-green-100)] text-[color:var(--color-success-green-700)] dark:bg-[color:var(--color-success-green-900)]/40 dark:text-[color:var(--color-success-green-300)]">
                  Recommended
                </span>
              )}
            </div>
            <p className="mt-1 text-sm text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)]">{p.description}</p>
          </button>
        ))}
      </div>
    </div>
  );
}
