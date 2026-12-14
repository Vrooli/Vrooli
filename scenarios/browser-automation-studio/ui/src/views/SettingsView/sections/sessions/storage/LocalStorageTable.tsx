import { useState, useCallback } from 'react';
import { ChevronDown, ChevronRight, Globe, Database, Trash2 } from 'lucide-react';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';
import type { StorageStateOrigin } from '@/domains/recording';
import { InlineDeleteConfirmation } from './InlineDeleteConfirmation';

interface LocalStorageTableProps {
  origins: StorageStateOrigin[];
  deleting?: boolean;
  onDeleteOrigin?: (origin: string) => Promise<boolean>;
  onDeleteItem?: (origin: string, name: string) => Promise<boolean>;
}

interface ExpandedValueModalProps {
  itemName: string;
  value: string;
  onClose: () => void;
}

function ExpandedValueModal({ itemName, value, onClose }: ExpandedValueModalProps) {
  // Try to format as JSON if possible
  let formattedValue = value;
  try {
    const parsed: unknown = JSON.parse(value);
    formattedValue = JSON.stringify(parsed, null, 2);
  } catch {
    // Not JSON, keep as is
  }

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      title={itemName}
      closeLabel={`Close ${itemName}`}
      size="md"
    >
        <div className="p-4">
          <pre className="whitespace-pre-wrap break-all font-mono text-sm text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)]">
            {formattedValue}
          </pre>
        </div>
    </ResponsiveDialog>
  );
}

interface OriginSectionProps {
  origin: StorageStateOrigin;
  deleting?: boolean;
  onDeleteOrigin?: (origin: string) => Promise<boolean>;
  onDeleteItem?: (origin: string, name: string) => Promise<boolean>;
}

function OriginSection({ origin, deleting, onDeleteOrigin, onDeleteItem }: OriginSectionProps) {
  const [isExpanded, setIsExpanded] = useState(true);
  const [expandedItem, setExpandedItem] = useState<{ name: string; value: string } | null>(null);
  const [confirmDelete, setConfirmDelete] = useState<'origin' | string | null>(null);

  const toggleExpanded = useCallback(() => {
    setIsExpanded((prev) => !prev);
  }, []);

  const truncateValue = (value: string, maxLength = 100): string => {
    if (value.length <= maxLength) return value;
    return value.substring(0, maxLength) + '...';
  };

  const handleDeleteOrigin = useCallback(async () => {
    if (onDeleteOrigin) {
      await onDeleteOrigin(origin.origin);
    }
    setConfirmDelete(null);
  }, [origin.origin, onDeleteOrigin]);

  const handleDeleteItem = useCallback(
    async (itemName: string) => {
      if (onDeleteItem) {
        await onDeleteItem(origin.origin, itemName);
      }
      setConfirmDelete(null);
    },
    [origin.origin, onDeleteItem]
  );

  return (
    <div className="border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] rounded-lg overflow-hidden">
      {/* Origin header */}
      <div className="flex items-center bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-800)]/50">
        <button
          onClick={toggleExpanded}
          className="flex-1 flex items-center gap-2 px-4 py-3 hover:bg-[color:var(--color-neutral-gray-100)] dark:hover:bg-[color:var(--color-neutral-gray-800)] text-left"
        >
          {isExpanded ? (
            <ChevronDown size={16} className="text-[color:var(--color-neutral-gray-500)]" />
          ) : (
            <ChevronRight size={16} className="text-[color:var(--color-neutral-gray-500)]" />
          )}
          <Globe size={14} className="text-[color:var(--color-neutral-gray-500)]" />
          <span className="font-medium text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)] font-mono text-sm">{origin.origin}</span>
          <span className="ml-auto text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">
            {origin.localStorage.length} item{origin.localStorage.length !== 1 ? 's' : ''}
          </span>
        </button>
        {onDeleteOrigin && (
          <button
            onClick={() => setConfirmDelete('origin')}
            disabled={deleting}
            className="p-2 mr-2 text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-danger-red-500)] dark:hover:text-[color:var(--color-danger-red-400)] disabled:opacity-50"
            title={`Delete all items for ${origin.origin}`}
          >
            <Trash2 size={14} />
          </button>
        )}
      </div>

      {isExpanded && (
        <div className="divide-y divide-[color:var(--color-neutral-gray-100)] dark:divide-[color:var(--color-neutral-gray-800)]">
          {origin.localStorage.map((item, index) => (
            <div key={`${item.name}-${index}`} className="px-4 py-2 hover:bg-[color:var(--color-neutral-gray-50)] dark:hover:bg-[color:var(--color-neutral-gray-800)]/30">
              <div className="flex items-start gap-3">
                <div className="flex-shrink-0 w-1/3">
                  <span className="font-medium text-sm text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)] break-all">{item.name}</span>
                </div>
                <div className="flex-1 min-w-0">
                  <button
                    onClick={() => setExpandedItem({ name: item.name, value: item.value })}
                    className="text-left w-full"
                  >
                    <span
                      className="text-sm font-mono text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)] break-all hover:text-app-primary dark:hover:text-[color:var(--color-primary-blue-400)]"
                      title="Click to expand"
                    >
                      {truncateValue(item.value)}
                    </span>
                  </button>
                </div>
                {onDeleteItem && (
                  <button
                    onClick={() => setConfirmDelete(item.name)}
                    disabled={deleting}
                    className="flex-shrink-0 p-1.5 text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-danger-red-500)] dark:hover:text-[color:var(--color-danger-red-400)] disabled:opacity-50"
                    title={`Delete ${item.name}`}
                  >
                    <Trash2 size={12} />
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      )}

      {/* Delete confirmation inline */}
      {confirmDelete && (
        <InlineDeleteConfirmation
          message={
            confirmDelete === 'origin'
              ? `Delete all ${origin.localStorage.length} items for ${origin.origin}?`
              : `Delete item "${confirmDelete}"?`
          }
          deleting={deleting}
          onConfirm={() =>
            confirmDelete === 'origin' ? handleDeleteOrigin() : handleDeleteItem(confirmDelete)
          }
          onCancel={() => setConfirmDelete(null)}
        />
      )}

      {expandedItem && (
        <ExpandedValueModal itemName={expandedItem.name} value={expandedItem.value} onClose={() => setExpandedItem(null)} />
      )}
    </div>
  );
}

export function LocalStorageTable({ origins, deleting, onDeleteOrigin, onDeleteItem }: LocalStorageTableProps) {
  const nonEmptyOrigins = origins.filter((o) => o.localStorage.length > 0);

  if (nonEmptyOrigins.length === 0) {
    return (
      <div className="py-8 text-center text-sm text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">
        <Database size={24} className="mx-auto mb-2 opacity-50" />
        No localStorage data stored in this session.
      </div>
    );
  }

  return (
    <div className="space-y-3">
      {nonEmptyOrigins.map((origin, index) => (
        <OriginSection
          key={`${origin.origin}-${index}`}
          origin={origin}
          deleting={deleting}
          onDeleteOrigin={onDeleteOrigin}
          onDeleteItem={onDeleteItem}
        />
      ))}
    </div>
  );
}
