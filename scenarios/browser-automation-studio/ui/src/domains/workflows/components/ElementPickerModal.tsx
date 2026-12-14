import { useState, useEffect, useCallback, useId, useRef } from 'react';
import { logger } from '@utils/logger';
import { X, Target, Settings, Loader, Eye, Monitor, AlertCircle, Brain, ArrowUp, ArrowDown } from 'lucide-react';
import toast from 'react-hot-toast';
import BrowserInspectorTab from './BrowserInspectorTab';
import type { ElementInfo, ElementHierarchyEntry } from '@/types/elements';
import { ResponsiveDialog } from '@shared/layout';
import { aiClient, aiRequestErrorMessage, analyzeElementsWithAI, mapProtoElementInfo, mapProtoSelectionResult, newGatewayRootOperationID } from '@/api/ai';

// bytesToBase64 converts a Uint8Array (proto `bytes` field) into a standard
// base64 string for use as a data URL.
const bytesToBase64 = (bytes: Uint8Array): string => {
  let binary = '';
  const chunkSize = 0x8000;
  for (let i = 0; i < bytes.length; i += chunkSize) {
    binary += String.fromCharCode.apply(null, Array.from(bytes.subarray(i, i + chunkSize)));
  }
  return btoa(binary);
};

const deriveSelector = (entry: ElementHierarchyEntry | null | undefined): string => {
  if (!entry) {
    return '';
  }
  if (typeof entry.selector === 'string' && entry.selector.trim().length > 0) {
    return entry.selector.trim();
  }
  const selectors = Array.isArray(entry.element?.selectors) ? entry.element.selectors : [];
  const firstSelector = selectors[0];
  return firstSelector?.selector ?? '';
};

const summarizeCandidate = (entry: ElementHierarchyEntry | null | undefined): string => {
  if (!entry || !entry.element) {
    return '';
  }
  const tagName = typeof entry.element.tagName === 'string' ? entry.element.tagName.toLowerCase() : '';
  const id = entry.element.attributes?.id ? `#${entry.element.attributes.id}` : '';
  const text = typeof entry.element.text === 'string' ? entry.element.text.trim() : '';
  const textSnippet = text.length > 0 ? ` • ${text.length > 40 ? `${text.slice(0, 40)}…` : text}` : '';
  const base = `${tagName}${id}`.trim();
  return (base + textSnippet).trim() || deriveSelector(entry) || 'element';
};

const stringifyPath = (entry: ElementHierarchyEntry | null | undefined): string => {
  if (!entry) {
    return '';
  }
  if (typeof entry.pathSummary === 'string' && entry.pathSummary.trim().length > 0) {
    return entry.pathSummary;
  }
  return Array.isArray(entry.path) ? entry.path.filter(Boolean).join(' > ') : '';
};



interface ElementPickerModalProps {
  isOpen: boolean;
  onClose: () => void;
  url: string;
  onSelectElement: (selector: string, elementInfo: ElementInfo) => void;
  selectedSelector?: string;
}

type TabType = 'visual' | 'suggestions' | 'browser' | 'custom';

const ElementPickerModal: React.FC<ElementPickerModalProps> = ({
  isOpen,
  onClose,
  url,
  onSelectElement,
  selectedSelector
}) => {
  const [activeTab, setActiveTab] = useState<TabType>('visual');
  const [isLoading, setIsLoading] = useState(false);
  const [screenshot, setScreenshot] = useState<string | null>(null);
  const [customSelector, setCustomSelector] = useState(selectedSelector || '');
  const [selectedElement, setSelectedElement] = useState<ElementInfo | null>(null);
  const [clickPosition, setClickPosition] = useState<{x: number; y: number} | null>(null);
  const [screenshotDimensions, setScreenshotDimensions] = useState<{width: number; height: number} | null>(null);
  const [hoverPosition, setHoverPosition] = useState<{x: number; y: number} | null>(null);
  const [aiSuggestions, setAiSuggestions] = useState<ElementInfo[]>([]);
	const pendingRootOperation = useRef<{ key: string; id: string } | null>(null);
  const [aiAnalyzing, setAiAnalyzing] = useState(false);
  const [userIntent, setUserIntent] = useState('');
  const [hierarchyCandidates, setHierarchyCandidates] = useState<ElementHierarchyEntry[]>([]);
  const [hierarchyIndex, setHierarchyIndex] = useState<number>(-1);
  const titleId = useId();

  const hasHierarchySelection = hierarchyCandidates.length > 0 && hierarchyIndex >= 0 && hierarchyIndex < hierarchyCandidates.length;
  const selectedHierarchy = hasHierarchySelection ? hierarchyCandidates[hierarchyIndex] : null;
  const canSelectParent = hasHierarchySelection && hierarchyIndex < hierarchyCandidates.length - 1;
  const canSelectChild = hasHierarchySelection && hierarchyIndex > 0;

  const takeScreenshot = useCallback(async () => {
    if (!url) return;

    setIsLoading(true);
    try {
      const resp = await aiClient.takePreviewScreenshot({ url });
      if (resp.screenshotPng && resp.screenshotPng.length > 0) {
        setScreenshot(`data:${resp.contentType || 'image/png'};base64,${bytesToBase64(resp.screenshotPng)}`);
      }
    } catch (error) {
      logger.error('Failed to take screenshot', { component: 'ElementPickerModal', action: 'fetchScreenshot' }, error);
      toast.error('Failed to take screenshot');
    } finally {
      setIsLoading(false);
    }
  }, [url]);

  // Take screenshot when modal opens
  useEffect(() => {
    if (isOpen && url && !screenshot) {
      takeScreenshot();
    }
  }, [isOpen, url, screenshot, takeScreenshot]);

  useEffect(() => {
    if (!isOpen) {
      setHierarchyCandidates([]);
      setHierarchyIndex(-1);
      setSelectedElement(null);
    }
  }, [isOpen]);

  const getElementAtCoordinate = useCallback(async (x: number, y: number) => {
    if (!url) return;

    setIsLoading(true);
    try {
      const resp = await aiClient.getElementAtCoordinate({ url, x, y });
      const parsed = mapProtoSelectionResult(resp.selection);
      const candidates = parsed?.candidates ?? [];

      if (candidates.length === 0) {
        toast.error('No selector found at that position');
        return;
      }

      const preferredIndex =
        Number.isInteger(parsed?.selectedIndex) &&
        (parsed?.selectedIndex ?? -1) >= 0 &&
        (parsed?.selectedIndex ?? 0) < candidates.length
          ? parsed?.selectedIndex ?? 0
          : 0;
      const chosen = candidates[preferredIndex] ?? candidates[0];
      if (!chosen) {
        toast.error('No selector found at that position');
        return;
      }
      const bestSelector = deriveSelector(chosen);

      if (!bestSelector) {
        toast.error('No selector found at that position');
        return;
      }

      setHierarchyCandidates(candidates);
      setHierarchyIndex(preferredIndex);
      setSelectedElement(chosen.element);
      setCustomSelector(bestSelector);
      setActiveTab('custom');
    } catch (error) {
      logger.error('Failed to get element at coordinate', { component: 'ElementPickerModal', action: 'handleScreenshotClick' }, error);
      toast.error('Failed to get element at coordinate');
    } finally {
      setIsLoading(false);
    }
  }, [url]);

  const handleHierarchyShift = useCallback((delta: number) => {
    if (!hasHierarchySelection) {
      return;
    }

    const nextIndex = Math.max(0, Math.min(hierarchyIndex + delta, hierarchyCandidates.length - 1));
    if (nextIndex === hierarchyIndex) {
      return;
    }

    const entry = hierarchyCandidates[nextIndex];
    if (!entry) {
      return;
    }

    const nextSelector = deriveSelector(entry);
    if (!nextSelector) {
      toast.error('No selector available for that element');
      return;
    }

    setHierarchyIndex(nextIndex);
    setSelectedElement(entry.element);
    setCustomSelector(nextSelector);
    setActiveTab('custom');
  }, [hasHierarchySelection, hierarchyCandidates, hierarchyIndex]);

  const handleScreenshotClick = useCallback((e: React.MouseEvent<HTMLImageElement>) => {
    const img = e.target as HTMLImageElement;

    // Calculate coordinates relative to the image's natural size
    const x = Math.round(e.nativeEvent.offsetX * (img.naturalWidth / img.offsetWidth));
    const y = Math.round(e.nativeEvent.offsetY * (img.naturalHeight / img.offsetHeight));

    logger.debug('Click debug', {
      component: 'ElementPickerModal',
      x,
      y,
      naturalWidth: img.naturalWidth,
      naturalHeight: img.naturalHeight,
      displayWidth: img.offsetWidth,
      displayHeight: img.offsetHeight
    });

    setClickPosition({ x, y });
    getElementAtCoordinate(x, y);
  }, [getElementAtCoordinate]);

  const handleScreenshotMouseMove = useCallback((e: React.MouseEvent<HTMLImageElement>) => {
    const img = e.target as HTMLImageElement;
    const x = Math.round(e.nativeEvent.offsetX * (img.naturalWidth / img.offsetWidth));
    const y = Math.round(e.nativeEvent.offsetY * (img.naturalHeight / img.offsetHeight));
    setHoverPosition({ x, y });
  }, []);

  const handleScreenshotMouseLeave = useCallback(() => {
    setHoverPosition(null);
  }, []);

  const analyzeWithAI = async () => {
    if (!url || !userIntent.trim()) {
      toast.error('Please provide a description of what element you want to select');
      return;
    }

    setAiAnalyzing(true);
    const operationKey = JSON.stringify([url, userIntent.trim()]);
    if (pendingRootOperation.current?.key !== operationKey) {
      pendingRootOperation.current = { key: operationKey, id: newGatewayRootOperationID() };
    }
    const rootOperationID = pendingRootOperation.current.id;
    try {
      const resp = await analyzeElementsWithAI({ url, intent: userIntent.trim() }, rootOperationID);
      pendingRootOperation.current = null;
      const suggestions = resp.suggestions
        .map((entry) => mapProtoElementInfo(entry))
        .filter((entry): entry is ElementInfo => entry !== null);
      setAiSuggestions(suggestions);
      setHierarchyCandidates([]);
      setHierarchyIndex(-1);
      
      const firstSuggestion = suggestions[0];
      if (firstSuggestion) {
        // Auto-select the top suggestion
        setSelectedElement(firstSuggestion);
        setCustomSelector(firstSuggestion.selectors?.[0]?.selector ?? '');
      }
    } catch (error) {
      logger.error('Failed to analyze with AI', { component: 'ElementPickerModal', action: 'handleAIAnalysis' }, error);
      toast.error(aiRequestErrorMessage(error, 'AI analysis failed'));
    } finally {
      setAiAnalyzing(false);
    }
  };

  const handleSelectorConfirm = useCallback(() => {
    if (customSelector && selectedElement) {
      onSelectElement(customSelector, selectedElement);
      onClose();
    } else if (customSelector) {
      // Create minimal element info if no element selected
      const elementInfo: ElementInfo = {
        text: '',
        tagName: '',
        type: 'element',
        selectors: [{ selector: customSelector, type: 'custom', robustness: 0.5, fallback: false }],
        boundingBox: { x: 0, y: 0, width: 0, height: 0 },
        confidence: 0.5,
        category: 'general',
        attributes: {}
      };
      onSelectElement(customSelector, elementInfo);
      onClose();
    }
  }, [customSelector, selectedElement, onSelectElement, onClose]);


  if (!isOpen) return null;

  return (
    <ResponsiveDialog
      isOpen
      onDismiss={onClose}
      ariaLabelledBy={titleId}
      size="xl"
      className="bg-flow-node border border-[color:var(--color-neutral-gray-700)] shadow-2xl"
    >
      {/* Header */}
      <div className="flex items-center justify-between p-4 border-b border-[color:var(--color-neutral-gray-700)]">
        <div className="flex items-center gap-3">
          <Target size={20} className="text-[color:var(--color-primary-blue-400)]" />
          <div>
            <h2 id={titleId} className="text-lg font-semibold text-surface">Element Picker</h2>
            <p className="text-xs text-[color:var(--color-neutral-gray-400)]">{url}</p>
          </div>
        </div>
        <button
          onClick={onClose}
          className="p-2 text-subtle hover:text-surface hover:bg-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors"
          aria-label="Close element picker"
        >
          <X size={18} />
        </button>
      </div>

      {/* Tab Navigation */}
      <div className="flex border-b border-[color:var(--color-neutral-gray-700)] overflow-x-auto scrollbar-hide min-h-[3rem]">
          <button
            onClick={() => setActiveTab('visual')}
            className={`flex items-center gap-2 px-4 py-3 font-medium text-sm transition-colors flex-shrink-0 ${
              activeTab === 'visual'
                ? 'border-b-2 border-[color:var(--color-primary-blue-400)] text-[color:var(--color-primary-blue-400)]'
                : 'text-subtle hover:text-surface'
            }`}
          >
            <Eye size={16} />
            Visual Selection
          </button>
          <button
            onClick={() => setActiveTab('suggestions')}
            className={`flex items-center gap-2 px-4 py-3 font-medium text-sm transition-colors flex-shrink-0 ${
              activeTab === 'suggestions'
                ? 'border-b-2 border-[color:var(--color-primary-blue-400)] text-[color:var(--color-primary-blue-400)]'
                : 'text-subtle hover:text-surface'
            }`}
          >
            <Brain size={16} />
            AI Suggestions
          </button>
          <button
            onClick={() => setActiveTab('browser')}
            className={`flex items-center gap-2 px-4 py-3 font-medium text-sm transition-colors flex-shrink-0 ${
              activeTab === 'browser'
                ? 'border-b-2 border-[color:var(--color-primary-blue-400)] text-[color:var(--color-primary-blue-400)]'
                : 'text-subtle hover:text-surface'
            }`}
          >
            <Monitor size={16} />
            Browser Inspector
          </button>
          <button
            onClick={() => setActiveTab('custom')}
            className={`flex items-center gap-2 px-4 py-3 font-medium text-sm transition-colors flex-shrink-0 ${
              activeTab === 'custom'
                ? 'border-b-2 border-[color:var(--color-primary-blue-400)] text-[color:var(--color-primary-blue-400)]'
                : 'text-subtle hover:text-surface'
            }`}
          >
            <Settings size={16} />
            Custom Selector
            {selectedElement && (
              <span className="px-1.5 py-0.5 bg-[color:var(--color-success-green-600)] text-[color:var(--color-contrast-light)] text-xs rounded-full">
                ✓
              </span>
            )}
          </button>
      </div>

      {/* Content Area */}
      <div className="flex-1 overflow-hidden">
        {isLoading ? (
          <div className="flex-1 flex flex-col items-center justify-center h-64">
            <Loader size={32} className="text-[color:var(--color-primary-blue-400)] animate-spin mb-4" />
            <p className="text-[color:var(--color-neutral-gray-400)] text-sm">Analyzing page elements...</p>
            <p className="text-[color:var(--color-neutral-gray-500)] text-xs mt-2">This may take a moment</p>
          </div>
        ) : (
          <div className="overflow-auto">
            {activeTab === 'visual' && (
              <div className="p-4">
                {screenshot ? (
                  <div className="space-y-4">
                      <div className="p-3 bg-flow-bg border border-[color:var(--color-neutral-gray-700)] rounded-lg">
                        <p className="text-sm text-[color:var(--color-neutral-gray-300)]">
                          Click anywhere on the screenshot to select an element at that position.
                        </p>
                        {clickPosition && (
                          <p className="text-xs text-[color:var(--color-neutral-gray-500)] mt-1">
                            Last click: ({clickPosition.x}, {clickPosition.y})
                          </p>
                        )}
                      </div>
                      
                      <div className="relative w-full flex justify-center">
                        <img
                          src={screenshot}
                          alt="Page Screenshot"
                          className={`w-full h-auto border-2 rounded-lg cursor-crosshair transition-colors ${
                            hoverPosition ? 'border-[color:var(--color-accent-purple-400)]' : 'border-[color:var(--color-neutral-gray-700)]'
                          }`}
                          onClick={handleScreenshotClick}
                          onMouseMove={handleScreenshotMouseMove}
                          onMouseLeave={handleScreenshotMouseLeave}
                          onLoad={(e) => {
                            const img = e.target as HTMLImageElement;
                            if (img && img.offsetWidth > 0 && img.offsetHeight > 0) {
                              setScreenshotDimensions({
                                width: img.naturalWidth,
                                height: img.naturalHeight
                              });
                            }
                          }}
                        />
                        
                        {/* Hover coordinate display */}
                        {hoverPosition && (
                          <div className="absolute top-2 left-2 bg-[color:var(--color-accent-purple-600)] text-[color:var(--color-contrast-light)] px-2 py-1 rounded text-xs font-mono pointer-events-none">
                            ({hoverPosition.x}, {hoverPosition.y})
                          </div>
                        )}
                        
                        {/* Show click position indicator */}
                        {clickPosition && screenshotDimensions && (
                          <svg className="absolute inset-0 h-full w-full pointer-events-none" aria-hidden="true">
                            <circle
                              cx={`${(clickPosition.x / screenshotDimensions.width) * 100}%`}
                              cy={`${(clickPosition.y / screenshotDimensions.height) * 100}%`}
                              r="6"
                              className="fill-[color:var(--color-danger-red-500)] stroke-[color:var(--color-contrast-light)] stroke-2"
                            />
                          </svg>
                        )}
                      </div>

                      {hasHierarchySelection && selectedHierarchy && (
                        <div className="p-3 bg-flow-bg border border-[color:var(--color-neutral-gray-700)] rounded-lg">
                          <div className="flex items-center justify-between gap-2">
                            <span className="text-xs font-semibold uppercase tracking-wide text-[color:var(--color-neutral-gray-400)]">DOM context</span>
                            <div className="flex items-center gap-2">
                              <button
                                type="button"
                                onClick={() => handleHierarchyShift(1)}
                                disabled={!canSelectParent}
                                className={`inline-flex items-center gap-1 rounded border px-2 py-1 text-xs transition-colors ${
                                  canSelectParent
                                    ? 'border-[color:var(--color-neutral-gray-700)] text-[color:var(--color-neutral-gray-300)] hover:border-flow-accent hover:text-surface'
                                    : 'border-[color:var(--color-neutral-gray-800)] text-[color:var(--color-neutral-gray-600)] cursor-not-allowed'
                                }`}
                              >
                                <ArrowUp size={12} />
                                Parent
                              </button>
                              <button
                                type="button"
                                onClick={() => handleHierarchyShift(-1)}
                                disabled={!canSelectChild}
                                className={`inline-flex items-center gap-1 rounded border px-2 py-1 text-xs transition-colors ${
                                  canSelectChild
                                    ? 'border-[color:var(--color-neutral-gray-700)] text-[color:var(--color-neutral-gray-300)] hover:border-flow-accent hover:text-surface'
                                    : 'border-[color:var(--color-neutral-gray-800)] text-[color:var(--color-neutral-gray-600)] cursor-not-allowed'
                                }`}
                              >
                                <ArrowDown size={12} />
                                Child
                              </button>
                            </div>
                          </div>
                          <div className="mt-1 text-[11px] text-[color:var(--color-neutral-gray-500)]">
                            Depth {hierarchyIndex + 1} / {hierarchyCandidates.length}
                          </div>
                          <div className="mt-1 text-sm text-[color:var(--color-neutral-gray-200)]" title={summarizeCandidate(selectedHierarchy)}>
                            {summarizeCandidate(selectedHierarchy)}
                          </div>
                          <div className="mt-1 text-[11px] font-mono text-[color:var(--color-neutral-gray-500)] break-words" title={stringifyPath(selectedHierarchy)}>
                            {stringifyPath(selectedHierarchy)}
                          </div>
                        </div>
                      )}

                      {/* Selected Element Info below screenshot */}
                      {selectedElement && (
                        <div className="p-3 bg-flow-bg border border-[color:var(--color-neutral-gray-700)] rounded-lg">
                          <h3 className="text-sm font-medium text-surface mb-2">Selected Element</h3>
                          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                            <div className="space-y-2 text-sm">
                              {selectedElement.text && (
                                <p><span className="text-[color:var(--color-neutral-gray-400)]">Text:</span> "{selectedElement.text}"</p>
                              )}
                              <p><span className="text-[color:var(--color-neutral-gray-400)]">Tag:</span> {selectedElement.tagName.toLowerCase()}</p>
                              <p><span className="text-[color:var(--color-neutral-gray-400)]">Type:</span> {selectedElement.type}</p>
                              {clickPosition && (
                                <p><span className="text-[color:var(--color-neutral-gray-400)]">Position:</span> ({clickPosition.x}, {clickPosition.y})</p>
                              )}
                            </div>
                            
                            <div>
                              <h4 className="text-xs font-medium text-[color:var(--color-neutral-gray-300)] mb-2">Available Selectors</h4>
                              <div className="space-y-1 max-h-32 overflow-y-auto">
                                {selectedElement.selectors.map((selector, index) => (
                                  <div
                                    key={index}
                                    className="flex items-center justify-between p-2 bg-[color:var(--color-neutral-gray-800)] rounded cursor-pointer hover:bg-[color:var(--color-neutral-gray-700)]"
                                    onClick={() => {
                                      setCustomSelector(selector.selector);
                                      setActiveTab('custom');
                                    }}
                                  >
                                    <code className="text-xs text-[color:var(--color-neutral-gray-300)] truncate">{selector.selector}</code>
                                    <div className="flex items-center gap-2 flex-shrink-0">
                                      <span className={`px-1.5 py-0.5 text-xs rounded ${
                                        selector.robustness > 0.8 ? 'bg-[color:var(--color-success-green-900)]/20 text-[color:var(--color-success-green-300)]' :
                                        selector.robustness > 0.6 ? 'bg-[color:var(--color-warning-yellow-900)]/20 text-[color:var(--color-warning-yellow-300)]' :
                                        'bg-[color:var(--color-danger-red-900)]/20 text-[color:var(--color-danger-red-300)]'
                                      }`}>
                                        {Math.round(selector.robustness * 100)}%
                                      </span>
                                      {selector.fallback && (
                                        <div title="Fallback selector">
                                          <AlertCircle size={12} className="text-[color:var(--color-warning-orange-400)]" />
                                        </div>
                                      )}
                                    </div>
                                  </div>
                                ))}
                              </div>
                            </div>
                          </div>
                        </div>
                      )}
                    </div>
                  ) : (
                    <div className="flex flex-col items-center justify-center h-64">
                      <Monitor size={32} className="text-[color:var(--color-neutral-gray-500)] mb-4" />
                      <p className="text-[color:var(--color-neutral-gray-400)]">No screenshot available</p>
                    </div>
                  )}
                </div>
              )}

              {activeTab === 'suggestions' && (
                <div className="p-4">
                  <div className="space-y-4">
                    <div>
                      <label className="block text-sm font-medium text-[color:var(--color-neutral-gray-300)] mb-2">
                        What element are you looking for?
                      </label>
                      <div className="flex gap-2">
                        <input
                          type="text"
                          placeholder="e.g., 'search button', 'login form', 'submit button'..."
                          value={userIntent}
                          onChange={(e) => setUserIntent(e.target.value)}
                          className="flex-1 px-3 py-2 bg-flow-bg border border-[color:var(--color-neutral-gray-700)] rounded-lg text-sm focus:border-[color:var(--color-primary-blue-400)] focus:outline-none"
                          onKeyPress={(e) => e.key === 'Enter' && !aiAnalyzing && analyzeWithAI()}
                        />
                        <button
                          onClick={analyzeWithAI}
                          disabled={aiAnalyzing || !userIntent.trim()}
                          className="px-4 py-2 bg-[color:var(--color-accent-purple-600)] text-[color:var(--color-contrast-light)] rounded-lg hover:bg-[color:var(--color-accent-purple-700)] disabled:opacity-50 disabled:cursor-not-allowed transition-colors flex items-center gap-2"
                        >
                          {aiAnalyzing ? (
                            <>
                              <Loader size={16} className="animate-spin" />
                              Analyzing...
                            </>
                          ) : (
                            <>
                              <Brain size={16} />
                              Analyze
                            </>
                          )}
                        </button>
                      </div>
                      <p className="text-xs text-[color:var(--color-neutral-gray-500)] mt-1">
                        Describe what you want to interact with and AI will suggest the best elements
                      </p>
                    </div>

                    {aiSuggestions.length > 0 && (
                      <div className="space-y-2">
                        <h3 className="text-sm font-medium text-[color:var(--color-contrast-light)]">AI Suggestions</h3>
                        {aiSuggestions.map((suggestion, index) => (
                          <div
                            key={index}
                            className="p-3 bg-flow-bg border border-[color:var(--color-neutral-gray-700)] rounded-lg cursor-pointer hover:border-[color:var(--color-accent-purple-400)] transition-colors"
                            onClick={() => {
                              setSelectedElement(suggestion);
                              setCustomSelector(suggestion.selectors?.[0]?.selector || '');
                              setActiveTab('custom');
                            }}
                          >
                            <div className="flex items-center justify-between mb-2">
                              <span className="text-sm font-medium text-[color:var(--color-accent-purple-300)]">
                                Suggestion #{index + 1}
                              </span>
                              <span className={`px-2 py-1 text-xs rounded ${
                                suggestion.confidence > 0.8 ? 'bg-[color:var(--color-success-green-900)]/20 text-[color:var(--color-success-green-300)]' :
                                suggestion.confidence > 0.6 ? 'bg-[color:var(--color-warning-yellow-900)]/20 text-[color:var(--color-warning-yellow-300)]' :
                                'bg-[color:var(--color-danger-red-900)]/20 text-[color:var(--color-danger-red-300)]'
                              }`}>
                                {Math.round(suggestion.confidence * 100)}% confidence
                              </span>
                            </div>
                            <p className="text-sm text-[color:var(--color-neutral-gray-300)] mb-2">
                              {suggestion.text || `${suggestion.tagName.toLowerCase()} element`}
                            </p>
                            <code className="text-xs text-[color:var(--color-neutral-gray-400)] bg-[color:var(--color-neutral-gray-800)] px-2 py-1 rounded">
                              {suggestion.selectors?.[0]?.selector}
                            </code>
                          </div>
                        ))}
                      </div>
                    )}

                    {aiSuggestions.length === 0 && userIntent && !aiAnalyzing && (
                      <div className="text-center py-8 text-[color:var(--color-neutral-gray-500)]">
                        <Brain size={32} className="mx-auto mb-2 opacity-50" />
                        <p className="text-sm">No suggestions found. Try a different description.</p>
                      </div>
                    )}
                  </div>
                </div>
              )}

              {activeTab === 'browser' && (
                <BrowserInspectorTab
                  url={url}
                  onSelectElement={(selector, elementInfo) => {
                    setSelectedElement(elementInfo);
                    setCustomSelector(selector);
                    setActiveTab('custom');
                  }}
                />
              )}

              {activeTab === 'custom' && (
                <div className="p-4">
                  <div className="space-y-4">
                    <div>
                      <label className="block text-sm font-medium text-[color:var(--color-neutral-gray-300)] mb-2">
                        CSS Selector
                      </label>
                      <input
                        type="text"
                        placeholder="Enter CSS selector..."
                        value={customSelector}
                        onChange={(e) => setCustomSelector(e.target.value)}
                        className="w-full px-3 py-2 bg-flow-bg border border-[color:var(--color-neutral-gray-700)] rounded-lg text-sm focus:border-[color:var(--color-primary-blue-400)] focus:outline-none font-mono"
                      />
                    </div>
                    
                    {selectedElement && (
                      <div className="p-3 bg-flow-bg border border-[color:var(--color-neutral-gray-700)] rounded-lg">
                        <h3 className="text-sm font-medium text-[color:var(--color-contrast-light)] mb-2">Selected Element</h3>
                        <div className="space-y-2">
                          {selectedElement.text && (
                            <p className="text-sm">Text: "{selectedElement.text}"</p>
                          )}
                          <p className="text-sm">Type: {selectedElement.type}</p>
                          <p className="text-sm">Tag: {selectedElement.tagName.toLowerCase()}</p>
                          
                          <div className="mt-3">
                            <h4 className="text-xs font-medium text-[color:var(--color-neutral-gray-300)] mb-2">Available Selectors</h4>
                            <div className="space-y-1">
                              {selectedElement.selectors.map((selector, index) => (
                                <div
                                  key={index}
                                  className="flex items-center justify-between p-2 bg-[color:var(--color-neutral-gray-800)] rounded cursor-pointer hover:bg-[color:var(--color-neutral-gray-700)]"
                                  onClick={() => setCustomSelector(selector.selector)}
                                >
                                  <code className="text-xs text-[color:var(--color-neutral-gray-300)]">{selector.selector}</code>
                                  <div className="flex items-center gap-2">
                                    <span className={`px-1.5 py-0.5 text-xs rounded ${
                                      selector.robustness > 0.8 ? 'bg-[color:var(--color-success-green-900)]/20 text-[color:var(--color-success-green-300)]' :
                                      selector.robustness > 0.6 ? 'bg-[color:var(--color-warning-yellow-900)]/20 text-[color:var(--color-warning-yellow-300)]' :
                                      'bg-[color:var(--color-danger-red-900)]/20 text-[color:var(--color-danger-red-300)]'
                                    }`}>
                                      {Math.round(selector.robustness * 100)}%
                                    </span>
                                    {selector.fallback && (
                                      <div title="Fallback selector">
                                        <AlertCircle size={12} className="text-[color:var(--color-warning-orange-400)]" />
                                      </div>
                                    )}
                                  </div>
                                </div>
                              ))}
                            </div>
                          </div>
                        </div>
                      </div>
                    )}
                  </div>
                </div>
              )}
          </div>
        )}
      </div>

      {/* Footer */}
      <div className="border-t border-[color:var(--color-neutral-gray-700)] p-4">
        <div className="flex items-center justify-between">
          <div className="text-xs text-[color:var(--color-neutral-gray-500)]">
            <p>
              Page: {url}
              {selectedElement && ' • Element selected'}
              {clickPosition && ` • Click: (${clickPosition.x}, ${clickPosition.y})`}
            </p>
          </div>
          <div className="flex gap-2">
            <button
              onClick={onClose}
              className="px-4 py-2 text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-contrast-light)] transition-colors"
            >
              Cancel
            </button>
            <button
              onClick={handleSelectorConfirm}
              disabled={!customSelector}
              className="px-4 py-2 bg-app-primary text-[color:var(--color-contrast-light)] rounded-lg hover:bg-[color:var(--color-primary-blue-700)] disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
            >
              Use Selector
            </button>
          </div>
        </div>
      </div>
    </ResponsiveDialog>
  );
};

export default ElementPickerModal;
