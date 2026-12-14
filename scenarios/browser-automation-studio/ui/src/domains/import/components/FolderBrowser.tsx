/**
 * FolderBrowser Component
 *
 * Generalized folder browser for navigating directories and selecting import targets.
 * Supports different scan modes: projects, workflows, assets, files.
 * Extracted and enhanced from FolderBrowserPanel.
 */

import { useState, useEffect, useCallback } from 'react';
import {
  FolderOpen,
  Package,
  FileCode,
  ChevronUp,
  ChevronRight,
  Check,
  Loader2,
  AlertCircle,
  RefreshCw,
} from 'lucide-react';
import { useFolderScanner } from '../hooks/useFolderScanner';
import type { FolderEntry, ScanMode } from '../types';

export interface FolderBrowserProps {
  /** Scan mode determines what we're looking for */
  mode: ScanMode;
  /** Project ID for project-scoped scans */
  projectId?: string;
  /** Callback when an import target is selected */
  onSelect: (entry: FolderEntry) => void;
  /** Callback when navigation occurs */
  onNavigate?: (path: string) => void;
  /** Initial path to start browsing */
  initialPath?: string;
  /** Whether to show already-registered items */
  showRegistered?: boolean;
  /** Scan depth */
  scanDepth?: 1 | 2;
  /** Custom class name */
  className?: string;
  /** Test ID for testing */
  testId?: string;
}

export function FolderBrowser({
  mode,
  projectId,
  onSelect,
  onNavigate,
  initialPath,
  showRegistered: initialShowRegistered = false,
  scanDepth = 1,
  className = '',
  testId,
}: FolderBrowserProps) {
  const [showRegistered, setShowRegistered] = useState(initialShowRegistered);

  const {
    isScanning,
    scanResult,
    error,
    scanFolder,
    navigateUp,
    navigateTo,
  } = useFolderScanner({
    mode,
    projectId,
    depth: scanDepth,
    initialPath,
  });

  // Initial scan on mount
  useEffect(() => {
    scanFolder(initialPath);
  }, [scanFolder, initialPath]);

  // Handle navigation with callback
  const handleNavigateTo = useCallback(
    async (path: string) => {
      await navigateTo(path);
      onNavigate?.(path);
    },
    [navigateTo, onNavigate]
  );

  const handleNavigateUp = useCallback(async () => {
    if (scanResult?.parent) {
      await navigateUp();
      onNavigate?.(scanResult.parent);
    }
  }, [navigateUp, scanResult, onNavigate]);

  // Filter entries based on showRegistered toggle
  const filteredEntries = scanResult?.entries.filter((entry) => {
    if (!entry.isRegistered) return true;
    return showRegistered;
  }) ?? [];

  // Count hidden registered items
  const hiddenCount = scanResult?.entries.filter((e) => e.isRegistered).length ?? 0;

  // Get display path (truncate if too long)
  const getDisplayPath = (path: string) => {
    const maxLength = 40;
    if (path.length <= maxLength) return path;
    return '...' + path.slice(-maxLength + 3);
  };

  // Get icon for entry based on mode
  const getEntryIcon = (entry: FolderEntry) => {
    if (!entry.isTarget) {
      return <FolderOpen size={16} className="text-[color:var(--color-primary-blue-400)]" />;
    }
    switch (mode) {
      case 'projects':
        return (
          <Package
            size={16}
            className={entry.isRegistered ? 'text-[color:var(--color-neutral-gray-500)]' : 'text-[color:var(--color-success-green-400)]'}
          />
        );
      case 'workflows':
        return (
          <FileCode
            size={16}
            className={entry.isRegistered ? 'text-[color:var(--color-neutral-gray-500)]' : 'text-[color:var(--color-accent-purple-400)]'}
          />
        );
      default:
        return (
          <FolderOpen
            size={16}
            className={entry.isRegistered ? 'text-[color:var(--color-neutral-gray-500)]' : 'text-[color:var(--color-primary-blue-400)]'}
          />
        );
    }
  };

  // Get label for registered items based on mode
  const getRegisteredLabel = () => {
    switch (mode) {
      case 'projects':
        return 'Registered';
      case 'workflows':
        return 'Indexed';
      default:
        return 'Known';
    }
  };

  if (error) {
    return (
      <div
        className={`p-4 bg-[color:var(--color-danger-red-500)]/10 border border-[color:var(--color-danger-red-500)]/30 rounded-xl ${className}`}
        data-testid={testId}
      >
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2 text-[color:var(--color-danger-red-400)]">
            <AlertCircle size={16} />
            <span className="text-sm">{error}</span>
          </div>
          <button
            type="button"
            onClick={() => scanFolder(scanResult?.path)}
            className="p-1 text-[color:var(--color-danger-red-400)] hover:text-[color:var(--color-danger-red-300)] transition-colors"
            aria-label="Retry"
          >
            <RefreshCw size={16} />
          </button>
        </div>
      </div>
    );
  }

  if (isScanning && !scanResult) {
    return (
      <div
        className={`p-6 bg-[color:var(--color-neutral-gray-800)]/30 border border-[color:var(--color-neutral-gray-700)]/50 rounded-xl flex items-center justify-center ${className}`}
        data-testid={testId}
      >
        <Loader2 size={20} className="animate-spin text-[color:var(--color-neutral-gray-400)] mr-2" />
        <span className="text-[color:var(--color-neutral-gray-400)] text-sm">Scanning...</span>
      </div>
    );
  }

  if (!scanResult) {
    return null;
  }

  return (
    <div
      className={`bg-[color:var(--color-neutral-gray-800)]/30 border border-[color:var(--color-neutral-gray-700)]/50 rounded-xl overflow-hidden ${className}`}
      data-testid={testId}
    >
      {/* Header with navigation - fixed layout so Up button never shifts */}
      <div className="flex items-center px-3 py-2 border-b border-[color:var(--color-neutral-gray-700)]/50 bg-[color:var(--color-neutral-gray-800)]/50">
        {/* Fixed-width up button container */}
        <div className="w-14 flex-shrink-0">
          <button
            type="button"
            onClick={handleNavigateUp}
            disabled={!scanResult.parent || isScanning}
            className="flex items-center gap-1.5 px-2 py-1 text-xs text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-neutral-gray-700)]/50 rounded-lg transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
            aria-label="Navigate up"
          >
            <ChevronUp size={14} />
            Up
          </button>
        </div>

        {/* Path display - fills remaining space */}
        <div
          className="flex-1 flex items-center justify-center gap-1.5 text-xs text-[color:var(--color-neutral-gray-500)] font-mono min-w-0"
          title={scanResult.path}
        >
          <FolderOpen size={12} className="flex-shrink-0" />
          <span className="truncate">{getDisplayPath(scanResult.path)}</span>
        </div>

        {/* Fixed-width spinner container */}
        <div className="w-14 flex-shrink-0 flex justify-end">
          {isScanning && <Loader2 size={14} className="animate-spin text-[color:var(--color-neutral-gray-500)]" />}
        </div>
      </div>

      {/* Show registered toggle */}
      {hiddenCount > 0 && (
        <div className="px-3 py-2 border-b border-[color:var(--color-neutral-gray-700)]/30">
          <label className="flex items-center gap-2 text-xs text-[color:var(--color-neutral-gray-400)] cursor-pointer hover:text-[color:var(--color-neutral-gray-300)]">
            <input
              type="checkbox"
              checked={showRegistered}
              onChange={(e) => setShowRegistered(e.target.checked)}
              className="w-3.5 h-3.5 rounded border-[color:var(--color-neutral-gray-600)] bg-[color:var(--color-neutral-gray-700)] text-flow-accent focus:ring-flow-accent focus:ring-offset-0"
            />
            <span>
              Show already {getRegisteredLabel().toLowerCase()} ({hiddenCount} hidden)
            </span>
          </label>
        </div>
      )}

      {/* Entry list */}
      <div className="max-h-64 overflow-y-auto">
        {filteredEntries.length === 0 ? (
          <div className="px-4 py-6 text-center text-[color:var(--color-neutral-gray-500)] text-sm">
            {scanResult.entries.length === 0
              ? 'No items found'
              : `No importable items in this folder`}
          </div>
        ) : (
          filteredEntries.map((entry) => (
            <FolderEntryRow
              key={entry.path}
              entry={entry}
              icon={getEntryIcon(entry)}
              registeredLabel={getRegisteredLabel()}
              isScanning={isScanning}
              onNavigate={() => handleNavigateTo(entry.path)}
              onSelect={() => onSelect(entry)}
            />
          ))
        )}
      </div>
    </div>
  );
}

/** Individual folder entry row */
interface FolderEntryRowProps {
  entry: FolderEntry;
  icon: React.ReactNode;
  registeredLabel: string;
  isScanning: boolean;
  onNavigate: () => void;
  onSelect: () => void;
}

function FolderEntryRow({
  entry,
  icon,
  registeredLabel,
  isScanning,
  onNavigate,
  onSelect,
}: FolderEntryRowProps) {
  const isTarget = entry.isTarget;
  const isRegistered = entry.isRegistered;
  const isDirectory = entry.isDir ?? !isTarget;

  // Handle row click - triggers appropriate action
  const handleRowClick = () => {
    if (isScanning) return;
    if (isDirectory) {
      onNavigate();
      return;
    }
    if (isTarget) {
      onSelect();
    }
  };

  // Handle keyboard navigation
  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      handleRowClick();
    }
  };

  // Styling based on type and status
  const rowStyles = isTarget
    ? isRegistered
      ? 'bg-[color:var(--color-neutral-gray-800)]/30 border-[color:var(--color-neutral-gray-600)]/30 text-[color:var(--color-neutral-gray-400)]'
      : 'bg-[color:var(--color-success-green-500)]/5 border-[color:var(--color-success-green-500)]/20 hover:border-[color:var(--color-success-green-500)]/40'
    : 'hover:bg-[color:var(--color-neutral-gray-700)]/30';

  return (
    <div
      onClick={handleRowClick}
      onKeyDown={handleKeyDown}
      role="button"
      tabIndex={isScanning ? -1 : 0}
      className={`flex items-center justify-between px-3 py-2 border-b border-[color:var(--color-neutral-gray-700)]/20 last:border-b-0 transition-colors cursor-pointer ${isScanning ? 'cursor-not-allowed' : ''} ${rowStyles}`}
      data-path={entry.path}
      data-is-target={entry.isTarget}
      data-is-registered={entry.isRegistered}
    >
      <div className="flex items-center gap-2 min-w-0 flex-1">
        {/* Icon */}
        {icon}

        {/* Name and status */}
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span
              className={`text-sm truncate ${
                isTarget && !isRegistered ? 'text-[color:var(--color-contrast-light)] font-medium' : 'text-[color:var(--color-neutral-gray-300)]'
              }`}
            >
              {entry.suggestedName || entry.name}
            </span>
            {isRegistered && (
              <span className="flex items-center gap-1 px-1.5 py-0.5 bg-[color:var(--color-neutral-gray-700)]/50 rounded text-[10px] text-[color:var(--color-neutral-gray-400)]">
                <Check size={10} />
                {registeredLabel}
              </span>
            )}
          </div>
          {entry.suggestedName && entry.suggestedName !== entry.name && (
            <span className="text-[10px] text-[color:var(--color-neutral-gray-500)] font-mono truncate block">
              {entry.name}/
            </span>
          )}
        </div>
      </div>

      {/* Action button */}
      <div className="flex-shrink-0 ml-2">
        {isTarget ? (
          <button
            type="button"
            onClick={onSelect}
            disabled={isScanning}
            className={`px-3 py-1 text-xs font-medium rounded-lg transition-colors ${
              isRegistered
                ? 'text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-neutral-gray-300)] hover:bg-[color:var(--color-neutral-gray-700)]/50'
                : 'text-[color:var(--color-success-green-300)] bg-[color:var(--color-success-green-500)]/20 hover:bg-[color:var(--color-success-green-500)]/30 border border-[color:var(--color-success-green-500)]/30'
            } disabled:opacity-50`}
          >
            Select
          </button>
        ) : (
          <button
            type="button"
            onClick={onNavigate}
            disabled={isScanning}
            className="flex items-center gap-1 px-2 py-1 text-xs text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-neutral-gray-700)]/50 rounded-lg transition-colors disabled:opacity-50"
          >
            Open
            <ChevronRight size={12} />
          </button>
        )}
      </div>
    </div>
  );
}

export default FolderBrowser;
