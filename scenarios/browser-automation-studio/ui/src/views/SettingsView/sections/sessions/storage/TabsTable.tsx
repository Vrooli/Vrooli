import { useCallback, useState } from 'react';
import { Star, Trash2, Globe } from 'lucide-react';
import type { TabInfo } from '@/domains/recording/hooks/useTabs';
import { InlineDeleteConfirmation } from './InlineDeleteConfirmation';

interface TabsTableProps {
  tabs: TabInfo[];
  deleting?: boolean;
  onDelete?: (order: number) => Promise<boolean>;
}

/**
 * Get the domain from a URL for display.
 */
function getDomain(url: string): string {
  try {
    const urlObj = new URL(url);
    return urlObj.hostname;
  } catch {
    return url;
  }
}

/**
 * Get a color for the favicon placeholder based on the domain.
 */
function getPlaceholderColor(domain: string): string {
  const colors = [
    'bg-[color:var(--color-primary-blue-500)]',
    'bg-[color:var(--color-success-green-500)]',
    'bg-[color:var(--color-accent-purple-500)]',
    'bg-[color:var(--color-warning-orange-500)]',
    'bg-[color:var(--color-accent-pink-500)]',
    'bg-[color:var(--color-info-teal-500)]',
    'bg-[color:var(--color-accent-indigo-500)]',
    'bg-[color:var(--color-danger-red-500)]',
  ];
  let hash = 0;
  for (let i = 0; i < domain.length; i++) {
    hash = domain.charCodeAt(i) + ((hash << 5) - hash);
  }
  return colors[Math.abs(hash) % colors.length] ?? 'bg-[color:var(--color-primary-blue-500)]';
}

/**
 * Get the first letter of the domain for the favicon placeholder.
 */
function getFirstLetter(domain: string): string {
  // Skip common prefixes like www
  const clean = domain.replace(/^www\./, '');
  return clean.charAt(0).toUpperCase();
}

interface TabRowProps {
  tab: TabInfo;
  deleting?: boolean;
  onDelete?: (order: number) => Promise<boolean>;
}

function TabRow({ tab, deleting, onDelete }: TabRowProps) {
  const [confirmDelete, setConfirmDelete] = useState(false);
  const domain = getDomain(tab.url);
  const placeholderColor = getPlaceholderColor(domain);
  const firstLetter = getFirstLetter(domain);

  const handleDelete = useCallback(async () => {
    if (onDelete) {
      await onDelete(tab.order);
    }
    setConfirmDelete(false);
  }, [tab.order, onDelete]);

  return (
    <div className="border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] rounded-lg overflow-hidden hover:border-[color:var(--color-neutral-gray-300)] dark:hover:border-[color:var(--color-neutral-gray-600)] transition-colors">
      <div className="flex items-center p-3 gap-3">
        {/* Favicon placeholder */}
        <div
          className={`flex-shrink-0 w-8 h-8 rounded-lg flex items-center justify-center text-[color:var(--color-contrast-light)] text-sm font-semibold ${placeholderColor}`}
        >
          {firstLetter}
        </div>

        {/* Content */}
        <div className="flex-1 min-w-0">
          {/* Domain with active indicator */}
          <div className="flex items-center gap-2">
            {tab.isActive && (
              <span title="Active tab">
                <Star size={14} className="flex-shrink-0 text-[color:var(--color-warning-yellow-500)] fill-[color:var(--color-warning-yellow-500)]" />
              </span>
            )}
            <p className="text-sm font-medium text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)] truncate" title={tab.url}>
              {domain}
            </p>
          </div>

          {/* Title */}
          {tab.title && (
            <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] truncate mt-0.5" title={tab.title}>
              {tab.title}
            </p>
          )}
        </div>

        {/* Actions */}
        <div className="flex-shrink-0">
          {onDelete && (
            <button
              onClick={() => setConfirmDelete(true)}
              disabled={deleting}
              className="p-1.5 text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-danger-red-500)] dark:hover:text-[color:var(--color-danger-red-400)] disabled:opacity-50"
              title="Delete this tab"
            >
              <Trash2 size={14} />
            </button>
          )}
        </div>
      </div>

      {/* Delete confirmation */}
      {confirmDelete && (
        <InlineDeleteConfirmation
          message="Remove this tab?"
          confirmLabel="Remove"
          loadingLabel="Removing..."
          deleting={deleting}
          onConfirm={handleDelete}
          onCancel={() => setConfirmDelete(false)}
        />
      )}
    </div>
  );
}

export function TabsTable({ tabs, deleting, onDelete }: TabsTableProps) {
  if (!tabs || tabs.length === 0) {
    return (
      <div className="py-8 text-center">
        <Globe size={32} className="mx-auto text-[color:var(--color-neutral-gray-300)] dark:text-[color:var(--color-neutral-gray-600)] mb-3" />
        <p className="text-sm text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mb-1">No saved tabs</p>
        <p className="text-xs text-[color:var(--color-neutral-gray-400)] dark:text-[color:var(--color-neutral-gray-500)]">
          Start a recording session and close it to save your open tabs.
        </p>
      </div>
    );
  }

  return (
    <div className="space-y-2">
      {tabs.map((tab) => (
        <TabRow key={tab.order} tab={tab} deleting={deleting} onDelete={onDelete} />
      ))}
    </div>
  );
}
