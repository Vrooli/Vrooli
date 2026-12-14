import { useState, useCallback } from 'react';
import { ChevronDown, ChevronRight, Globe, Trash2, Cog } from 'lucide-react';
import type { ServiceWorkerInfo } from '@/domains/recording';
import { InlineDeleteConfirmation } from './InlineDeleteConfirmation';

interface ServiceWorkersTableProps {
  workers: ServiceWorkerInfo[];
  controlMode?: string;
  hasActiveSession: boolean;
  deleting?: boolean;
  onUnregister?: (scopeURL: string) => Promise<boolean>;
}

interface ScopeGroupProps {
  scopeURL: string;
  worker: ServiceWorkerInfo;
  hasActiveSession: boolean;
  deleting?: boolean;
  onUnregister?: (scopeURL: string) => Promise<boolean>;
}

function getStatusBadgeClasses(status: string): string {
  switch (status) {
    case 'running':
      return 'bg-[color:var(--color-success-green-100)] text-[color:var(--color-success-green-700)] dark:bg-[color:var(--color-success-green-900)]/40 dark:text-[color:var(--color-success-green-300)]';
    case 'activating':
      return 'bg-[color:var(--color-warning-yellow-100)] text-[color:var(--color-warning-yellow-700)] dark:bg-[color:var(--color-warning-yellow-900)]/40 dark:text-[color:var(--color-warning-yellow-300)]';
    case 'installed':
      return 'bg-[color:var(--color-primary-blue-100)] text-[color:var(--color-primary-blue-700)] dark:bg-[color:var(--color-primary-blue-900)]/40 dark:text-[color:var(--color-primary-blue-300)]';
    case 'stopped':
    default:
      return 'bg-[color:var(--color-neutral-gray-100)] text-[color:var(--color-neutral-gray-600)] dark:bg-[color:var(--color-neutral-gray-800)] dark:text-[color:var(--color-neutral-gray-400)]';
  }
}

function extractDomain(url: string): string {
  try {
    return new URL(url).hostname;
  } catch {
    return url;
  }
}

function ScopeGroup({ scopeURL, worker, hasActiveSession, deleting, onUnregister }: ScopeGroupProps) {
  const [isExpanded, setIsExpanded] = useState(true);
  const [confirmDelete, setConfirmDelete] = useState(false);

  const toggleExpanded = useCallback(() => {
    setIsExpanded((prev) => !prev);
  }, []);

  const handleUnregister = useCallback(async () => {
    if (onUnregister) {
      await onUnregister(scopeURL);
    }
    setConfirmDelete(false);
  }, [scopeURL, onUnregister]);

  const domain = extractDomain(scopeURL);

  return (
    <div className="border border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] rounded-lg overflow-hidden">
      {/* Scope header */}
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
          <span className="font-medium text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)] font-mono text-sm">{domain}</span>
          <span
            className={`ml-2 px-1.5 py-0.5 text-[10px] font-medium rounded ${getStatusBadgeClasses(worker.status)}`}
          >
            {worker.status}
          </span>
        </button>
        {onUnregister && hasActiveSession && (
          <button
            onClick={() => setConfirmDelete(true)}
            disabled={deleting}
            className="p-2 mr-2 text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-danger-red-500)] dark:hover:text-[color:var(--color-danger-red-400)] disabled:opacity-50"
            title={`Unregister service worker for ${domain}`}
          >
            <Trash2 size={14} />
          </button>
        )}
      </div>

      {/* Service worker details */}
      {isExpanded && (
        <div className="px-4 py-3 text-sm border-t border-[color:var(--color-neutral-gray-100)] dark:border-[color:var(--color-neutral-gray-800)]">
          <div className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2">
            <span className="text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">Scope URL:</span>
            <span className="font-mono text-xs text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] break-all">{scopeURL}</span>

            <span className="text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">Script URL:</span>
            <span className="font-mono text-xs text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] break-all">{worker.scriptURL}</span>

            <span className="text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">Status:</span>
            <span className={`inline-flex w-fit px-1.5 py-0.5 text-[10px] font-medium rounded ${getStatusBadgeClasses(worker.status)}`}>
              {worker.status}
            </span>

            {worker.versionId && (
              <>
                <span className="text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">Version:</span>
                <span className="font-mono text-xs text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)]">{worker.versionId}</span>
              </>
            )}
          </div>
        </div>
      )}

      {/* Delete confirmation inline */}
      {confirmDelete && (
        <InlineDeleteConfirmation
          message={`Unregister service worker for ${domain}?`}
          confirmLabel="Unregister"
          loadingLabel="Unregistering..."
          deleting={deleting}
          onConfirm={handleUnregister}
          onCancel={() => setConfirmDelete(false)}
        />
      )}
    </div>
  );
}

export function ServiceWorkersTable({
  workers,
  controlMode = 'allow',
  hasActiveSession,
  deleting,
  onUnregister,
}: ServiceWorkersTableProps) {
  if (!hasActiveSession) {
    return (
      <div className="py-8 text-center">
        <Cog size={24} className="mx-auto mb-2 text-[color:var(--color-neutral-gray-400)] opacity-50" />
        <p className="text-sm text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">
          No active session for this profile.
        </p>
        <p className="text-xs text-[color:var(--color-neutral-gray-400)] dark:text-[color:var(--color-neutral-gray-500)] mt-1">
          Start a recording session to view and manage service workers.
        </p>
      </div>
    );
  }

  if (workers.length === 0) {
    return (
      <div className="py-8 text-center">
        <Cog size={24} className="mx-auto mb-2 text-[color:var(--color-neutral-gray-400)] opacity-50" />
        <p className="text-sm text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">
          No service workers registered.
        </p>
        {controlMode === 'block' && (
          <p className="text-xs text-[color:var(--color-warning-amber-600)] dark:text-[color:var(--color-warning-amber-400)] mt-1">
            Service workers are currently blocked for this session.
          </p>
        )}
      </div>
    );
  }

  // Sort workers by scope URL
  const sortedWorkers = [...workers].sort((a, b) => a.scopeURL.localeCompare(b.scopeURL));

  return (
    <div className="space-y-3">
      {sortedWorkers.map((worker) => (
        <ScopeGroup
          key={worker.registrationId}
          scopeURL={worker.scopeURL}
          worker={worker}
          hasActiveSession={hasActiveSession}
          deleting={deleting}
          onUnregister={onUnregister}
        />
      ))}
    </div>
  );
}
