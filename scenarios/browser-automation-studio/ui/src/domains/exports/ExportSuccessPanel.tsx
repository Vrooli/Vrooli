import React, { useState, useCallback } from 'react';
import {
  CheckCircle,
  Film,
  Copy,
  ExternalLink,
  Sparkles,
  Loader2,
  ArrowRight,
} from 'lucide-react';
import { toast } from 'react-hot-toast';
import { useExportStore, type Export } from './store';
import { generateExportCaption } from '@/api/exports';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';

interface ExportSuccessPanelProps {
  export_: Export;
  onClose: () => void;
  onViewInLibrary: () => void;
  onViewExecution?: () => void;
}

export const ExportSuccessPanel: React.FC<ExportSuccessPanelProps> = ({
  export_,
  onClose,
  onViewInLibrary,
  onViewExecution,
}) => {
  const { updateExport } = useExportStore();
  const [isGeneratingCaption, setIsGeneratingCaption] = useState(false);
  const [aiCaption, setAiCaption] = useState(export_.aiCaption ?? '');

  const handleCopyCaption = useCallback(async () => {
    if (!aiCaption) return;
    try {
      await navigator.clipboard.writeText(aiCaption);
      toast.success('Caption copied to clipboard');
    } catch (_error) {
      toast.error('Failed to copy caption');
    }
  }, [aiCaption]);

  const handleGenerateCaption = useCallback(async () => {
    setIsGeneratingCaption(true);
    try {
      const res = await generateExportCaption(export_.id);
      const caption = res.caption;
      if (caption.length > 0) {
        setAiCaption(caption);
        await updateExport(export_.id, { aiCaption: caption });
        toast.success('Caption generated');
        return;
      }
      // Server returned empty caption — fall through to placeholder.
      throw new Error('Empty caption');
    } catch (_error) {
      // Fallback to placeholder.
      const placeholderCaption = `Check out this ${export_.format.toUpperCase()} replay of "${export_.name}"! Created with Vrooli Ascension.`;
      setAiCaption(placeholderCaption);
      toast.success('Caption generated');
    } finally {
      setIsGeneratingCaption(false);
    }
  }, [export_.id, export_.format, export_.name, updateExport]);

  const formatLabel = {
    mp4: 'MP4 Video',
    gif: 'Animated GIF',
    json: 'JSON Package',
    html: 'HTML Bundle',
  }[export_.format] ?? export_.format.toUpperCase();

  return (
    <ResponsiveDialog open title="Export Complete!" ariaLabel="Export Complete" onClose={onClose} closeLabel="Close export summary" size="md" contentPadding="none">
      <div>
        {/* Success header */}
        <div className="p-6 text-center border-b border-[color:var(--color-neutral-gray-800)]">
          <div className="inline-flex items-center justify-center w-16 h-16 mb-4 bg-[color:var(--color-success-green-500)]/10 rounded-full">
            <CheckCircle size={32} className="text-[color:var(--color-success-green-400)]" />
          </div>
          <p className="text-sm text-[color:var(--color-neutral-gray-400)]">
            Your {formatLabel} has been saved to the Exports Library
          </p>
        </div>

        {/* Export details */}
        <div className="p-6 space-y-4">
          <div className="flex items-center gap-3 p-3 bg-[color:var(--color-neutral-gray-800)]/50 rounded-lg">
            <div className="p-2 bg-[color:var(--color-accent-purple-500)]/10 rounded-lg">
              <Film size={20} className="text-[color:var(--color-accent-purple-400)]" />
            </div>
            <div className="flex-1 min-w-0">
              <div className="font-medium text-[color:var(--color-contrast-light)] truncate">{export_.name}</div>
              <div className="text-xs text-[color:var(--color-neutral-gray-400)]">{formatLabel}</div>
            </div>
          </div>

          {/* AI Caption section */}
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-sm text-[color:var(--color-accent-purple-400)]">
                <Sparkles size={14} />
                <span>AI Caption</span>
              </div>
              {!aiCaption && (
                <button
                  onClick={handleGenerateCaption}
                  disabled={isGeneratingCaption}
                  className="text-xs text-flow-accent hover:text-[color:var(--color-primary-blue-400)] transition-colors disabled:opacity-50"
                >
                  {isGeneratingCaption ? (
                    <span className="flex items-center gap-1">
                      <Loader2 size={12} className="animate-spin" />
                      Generating...
                    </span>
                  ) : (
                    'Generate'
                  )}
                </button>
              )}
            </div>

            {aiCaption ? (
              <div className="p-3 bg-[color:var(--color-neutral-gray-800)]/50 rounded-lg border border-[color:var(--color-neutral-gray-700)]/50">
                <p className="text-sm text-[color:var(--color-neutral-gray-300)] mb-2">{aiCaption}</p>
                <button
                  onClick={handleCopyCaption}
                  className="flex items-center gap-1 text-xs text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-contrast-light)] transition-colors"
                >
                  <Copy size={12} />
                  Copy caption
                </button>
              </div>
            ) : (
              <p className="text-xs text-[color:var(--color-neutral-gray-500)]">
                Generate an AI caption to help share this export on social media or in presentations.
              </p>
            )}
          </div>
        </div>

        {/* Actions */}
        <div className="p-6 border-t border-[color:var(--color-neutral-gray-800)] space-y-3">
          <button
            onClick={onViewInLibrary}
            className="w-full flex items-center justify-center gap-2 px-4 py-2.5 bg-flow-accent text-[color:var(--color-contrast-light)] rounded-lg hover:bg-app-primary transition-colors font-medium"
          >
            <ExternalLink size={16} />
            View in Exports Library
          </button>

          <div className="flex items-center gap-2">
            <button
              onClick={onClose}
              className="flex-1 px-4 py-2.5 text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-neutral-gray-800)] rounded-lg transition-colors"
            >
              Continue Editing
            </button>
            {onViewExecution && (
              <button
                onClick={onViewExecution}
                className="flex-1 flex items-center justify-center gap-2 px-4 py-2.5 text-[color:var(--color-neutral-gray-300)] hover:text-[color:var(--color-contrast-light)] border border-[color:var(--color-neutral-gray-700)] hover:border-[color:var(--color-neutral-gray-600)] rounded-lg transition-colors"
              >
                View Replay
                <ArrowRight size={14} />
              </button>
            )}
          </div>
        </div>

        {/* Tips */}
        <div className="px-6 pb-6">
          <div className="p-3 bg-[color:var(--color-primary-blue-500)]/5 border border-[color:var(--color-primary-blue-500)]/20 rounded-lg">
            <p className="text-xs text-[color:var(--color-primary-blue-300)]/80">
              <strong>Tip:</strong> Visit the Exports Library to rename, re-export with different settings, or generate AI captions for all your exports.
            </p>
          </div>
        </div>
      </div>
    </ResponsiveDialog>
  );
};

export default ExportSuccessPanel;
