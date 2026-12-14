/**
 * BrandingTab - Main content for the Branding settings tab
 *
 * Manages brand asset library - upload, view, organize, and delete assets.
 */

import { useEffect } from 'react';
import { Image as ImageIcon, HardDrive, Info } from 'lucide-react';
import { useAssetStore } from '@stores/assetStore';
import { AssetUploader } from './AssetUploader';
import { AssetGallery } from './AssetGallery';

export function BrandingTab() {
  const { initialize, isInitialized, storageInfo, error, clearError } = useAssetStore();

  // Initialize asset store on mount
  useEffect(() => {
    if (!isInitialized) {
      initialize();
    }
  }, [initialize, isInitialized]);

  // Format storage size
  const formatStorage = (bytes: number): string => {
    if (bytes === 0) return '0 B';
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  };

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex items-center gap-3">
        <ImageIcon size={24} className="text-[color:var(--color-accent-pink-400)]" />
        <div>
          <h2 className="text-lg font-semibold text-surface">Brand Assets</h2>
          <p className="text-sm text-[color:var(--color-neutral-gray-400)]">
            Upload logos and backgrounds for watermarks, intro, and outro cards
          </p>
        </div>
      </div>

      {/* Error Banner */}
      {error && (
        <div className="flex items-start gap-3 p-4 bg-[color:var(--color-danger-red-500)]/10 border border-[color:var(--color-danger-red-500)]/30 rounded-lg">
          <Info size={18} className="text-[color:var(--color-danger-red-400)] flex-shrink-0 mt-0.5" />
          <div className="flex-1">
            <p className="text-sm text-[color:var(--color-danger-red-300)]">{error}</p>
          </div>
          <button
            type="button"
            onClick={clearError}
            className="text-xs text-[color:var(--color-danger-red-400)] hover:text-[color:var(--color-danger-red-300)]"
          >
            Dismiss
          </button>
        </div>
      )}

      {/* Storage Info */}
      {storageInfo && (
        <div className="flex items-center gap-3 p-3 bg-[color:var(--color-neutral-gray-800)]/50 rounded-lg">
          <HardDrive size={18} className="text-[color:var(--color-neutral-gray-400)]" />
          <div className="flex-1">
            <div className="flex items-center justify-between text-sm">
              <span className="text-[color:var(--color-neutral-gray-400)]">
                {storageInfo.count} asset{storageInfo.count !== 1 ? 's' : ''} stored
              </span>
              <span className="text-[color:var(--color-neutral-gray-500)]">{formatStorage(storageInfo.used)} used</span>
            </div>
            {storageInfo.total > 0 && (
              <div className="mt-2">
                <div className="h-1.5 bg-[color:var(--color-neutral-gray-700)] rounded-full overflow-hidden">
                  <progress
                    className="w-full accent-[color:var(--color-primary-blue-500)]"
                    value={Math.min(100, (storageInfo.used / storageInfo.total) * 100)}
                    max={100}
                    aria-label="Storage used"
                  />
                </div>
                <div className="flex justify-between mt-1 text-xs text-[color:var(--color-neutral-gray-600)]">
                  <span>0</span>
                  <span>{formatStorage(storageInfo.total)}</span>
                </div>
              </div>
            )}
          </div>
        </div>
      )}

      {/* Info Box */}
      <div className="p-4 bg-[color:var(--color-primary-blue-500)]/10 border border-[color:var(--color-primary-blue-500)]/30 rounded-lg">
        <div className="flex items-start gap-3">
          <Info size={18} className="text-[color:var(--color-primary-blue-400)] flex-shrink-0 mt-0.5" />
          <div>
            <p className="text-sm text-[color:var(--color-primary-blue-200)] font-medium">How to use brand assets</p>
            <p className="text-xs text-[color:var(--color-primary-blue-300)]/80 mt-1">
              Upload your logos and background images here, then use them in the{' '}
              <span className="font-medium">Replay</span> tab to add watermarks, intro cards, and
              outro cards to your workflow replays.
            </p>
          </div>
        </div>
      </div>

      {/* Upload Section */}
      <div className="border border-[color:var(--color-neutral-gray-700)] rounded-lg overflow-hidden">
        <div className="px-4 py-3 bg-[color:var(--color-neutral-gray-800)]/50 border-b border-[color:var(--color-neutral-gray-700)]">
          <h3 className="text-sm font-medium text-surface">Upload Assets</h3>
        </div>
        <div className="p-4">
          <AssetUploader />
        </div>
      </div>

      {/* Asset Library */}
      <div className="border border-[color:var(--color-neutral-gray-700)] rounded-lg overflow-hidden">
        <div className="px-4 py-3 bg-[color:var(--color-neutral-gray-800)]/50 border-b border-[color:var(--color-neutral-gray-700)]">
          <h3 className="text-sm font-medium text-surface">Asset Library</h3>
        </div>
        <div className="p-4">
          <AssetGallery />
        </div>
      </div>
    </div>
  );
}

export default BrandingTab;
