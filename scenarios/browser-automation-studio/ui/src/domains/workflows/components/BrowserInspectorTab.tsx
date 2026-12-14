import { useState, useCallback } from 'react';
import { logger } from '@utils/logger';
import { Monitor, Search, ChevronRight, ChevronDown, Code, Loader, X } from 'lucide-react';
import { aiClient } from '@/api/ai';
import toast from 'react-hot-toast';

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null;

interface DOMNode {
  tagName: string;
  id: string | null;
  className: string | null;
  text: string | null;
  type: string | null;
  href: string | null;
  ariaLabel: string | null;
  placeholder: string | null;
  value: string | null;
  selector: string;
  children?: DOMNode[];
}

const parseDOMNode = (value: unknown): DOMNode | null => {
  if (!isRecord(value)) return null;
  if (typeof value.selector !== 'string') return null;
  const node: DOMNode = {
    tagName: typeof value.tagName === 'string' ? value.tagName : '',
    id: typeof value.id === 'string' ? value.id : null,
    className: typeof value.className === 'string' ? value.className : null,
    text: typeof value.text === 'string' ? value.text : null,
    type: typeof value.type === 'string' ? value.type : null,
    href: typeof value.href === 'string' ? value.href : null,
    ariaLabel: typeof value.ariaLabel === 'string' ? value.ariaLabel : null,
    placeholder: typeof value.placeholder === 'string' ? value.placeholder : null,
    value: typeof value.value === 'string' ? value.value : null,
    selector: value.selector,
  };
  if (Array.isArray(value.children)) {
    node.children = value.children
      .map(parseDOMNode)
      .filter((child): child is DOMNode => child !== null);
  }
  return node;
};

interface ElementInfo {
  text: string;
  tagName: string;
  type: string;
  selectors: Array<{
    selector: string;
    type: string;
    robustness: number;
    fallback: boolean;
  }>;
  boundingBox: {
    x: number;
    y: number;
    width: number;
    height: number;
  };
  confidence: number;
  category: string;
  attributes: Record<string, string>;
}

interface BrowserInspectorTabProps {
  url: string;
  onSelectElement: (selector: string, elementInfo: ElementInfo) => void;
}

const BrowserInspectorTab: React.FC<BrowserInspectorTabProps> = ({ url, onSelectElement }) => {
  const [domTree, setDomTree] = useState<DOMNode | null>(null);
  const [isLoading, setIsLoading] = useState(false);
  const [expandedNodes, setExpandedNodes] = useState<Set<string>>(new Set());
  const [selectedNode, setSelectedNode] = useState<DOMNode | null>(null);
  const [searchQuery, setSearchQuery] = useState('');

  const fetchDOMTree = useCallback(async () => {
    if (!url) return;

    setIsLoading(true);
    try {
      const resp = await aiClient.getDOMTree({ url });
      // resp.tree is generated as JsonObject (google.protobuf.Struct);
      // parseDOMNode accepts unknown and treats it as a plain JS object.
      const data = parseDOMNode(resp.tree ?? null);
      setDomTree(data);
      
      // Auto-expand first few levels
      const nodesToExpand = new Set<string>();
      const expandLevel = (node: DOMNode, level: number, maxLevel: number) => {
        if (level < maxLevel) {
          nodesToExpand.add(node.selector);
          if (node.children) {
            node.children.forEach(child => expandLevel(child, level + 1, maxLevel));
          }
        }
      };
      if (data) {
        expandLevel(data, 0, 2);
      }
      setExpandedNodes(nodesToExpand);
    } catch (error) {
      logger.error('Failed to fetch DOM tree', { component: 'BrowserInspectorTab', action: 'fetchDOMTree' }, error);
      toast.error('Failed to fetch DOM tree');
    } finally {
      setIsLoading(false);
    }
  }, [url]);

  const toggleNode = (selector: string) => {
    setExpandedNodes(prev => {
      const newSet = new Set(prev);
      if (newSet.has(selector)) {
        newSet.delete(selector);
      } else {
        newSet.add(selector);
      }
      return newSet;
    });
  };

  const selectNode = (node: DOMNode) => {
    setSelectedNode(node);
    
    // Create element info for the callback
    const elementInfo: ElementInfo = {
      text: node.text || '',
      tagName: node.tagName,
      type: node.type || 'element',
      selectors: [{
        selector: node.selector,
        type: 'css',
        robustness: node.id ? 1.0 : 0.7,
        fallback: false,
      }],
      boundingBox: { x: 0, y: 0, width: 0, height: 0 },
      confidence: 0.9,
      category: 'general',
      attributes: {
        id: node.id || '',
        class: node.className || '',
        type: node.type || '',
        href: node.href || '',
        'aria-label': node.ariaLabel || '',
        placeholder: node.placeholder || '',
      },
    };
    
    onSelectElement(node.selector, elementInfo);
  };

  const renderNode = (node: DOMNode, depth: number = 0): JSX.Element => {
    // Ensure node has required properties
    if (!node || !node.tagName) {
      return <></>;
    }
    
    const hasChildren = node.children && node.children.length > 0;
    const isExpanded = expandedNodes.has(node.selector);
    const isSelected = selectedNode?.selector === node.selector;
    const isInteractive = ['BUTTON', 'INPUT', 'SELECT', 'TEXTAREA', 'A'].includes(node.tagName);
    
    // Check if node matches search
    const matchesSearch = !searchQuery || 
      node.tagName.toLowerCase().includes(searchQuery.toLowerCase()) ||
      (node.text && node.text.toLowerCase().includes(searchQuery.toLowerCase())) ||
      (node.id && node.id.toLowerCase().includes(searchQuery.toLowerCase())) ||
      (node.selector && node.selector.toLowerCase().includes(searchQuery.toLowerCase()));

    if (!matchesSearch && !hasChildren) {
      return <></>;
    }

    return (
      <div key={node.selector} className="select-none">
        <div 
          ref={(element) => element?.style.setProperty("--tree-depth", String(depth))}
          className={`flex items-center gap-1 pl-[calc(var(--tree-depth)_*_20px_+_8px)] py-1 pr-2 hover:bg-[color:var(--color-neutral-gray-700)] rounded cursor-pointer ${
            isSelected ? 'bg-[color:var(--color-primary-blue-900)]/30 border-l-2 border-[color:var(--color-primary-blue-400)]' : ''
          } ${isInteractive ? 'text-[color:var(--color-primary-blue-300)]' : 'text-[color:var(--color-neutral-gray-300)]'}`}
          onClick={() => selectNode(node)}
        >
          {hasChildren && (
            <button
              onClick={(e) => {
                e.stopPropagation();
                toggleNode(node.selector);
              }}
              className="p-0.5 hover:bg-[color:var(--color-neutral-gray-600)] rounded"
            >
              {isExpanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
            </button>
          )}
          {!hasChildren && <span className="w-5" />}
          
          <span className="font-mono text-xs">
            &lt;{node.tagName ? node.tagName.toLowerCase() : 'unknown'}
            {node.id && <span className="text-[color:var(--color-success-green-400)]"> id="{node.id}"</span>}
            {node.className && <span className="text-[color:var(--color-warning-yellow-400)]"> class="{node.className.substring(0, 30)}..."</span>}
            &gt;
          </span>
          
          {node.text && (
            <span className="text-xs text-[color:var(--color-neutral-gray-500)] ml-2 truncate max-w-[200px]">
              {node.text.substring(0, 50)}
            </span>
          )}
        </div>
        
        {hasChildren && isExpanded && (
          <div>
            {(node.children ?? []).map(child => renderNode(child, depth + 1))}
          </div>
        )}
      </div>
    );
  };

  return (
    <div className="p-4">
      <div className="space-y-4">
        <div className="flex gap-2">
          <div className="flex-1 relative">
            <Search size={16} className="absolute left-3 top-1/2 transform -translate-y-1/2 text-[color:var(--color-neutral-gray-400)]" />
            <input
              type="text"
              placeholder="Search elements by tag, id, class, or text..."
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              className="w-full pl-10 pr-10 py-2 bg-flow-bg border border-[color:var(--color-neutral-gray-700)] rounded-lg text-sm focus:border-[color:var(--color-primary-blue-400)] focus:outline-none"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => setSearchQuery('')}
                className="absolute right-3 top-1/2 -translate-y-1/2 text-[color:var(--color-neutral-gray-500)] hover:text-[color:var(--color-neutral-gray-300)] transition-colors"
                aria-label="Clear element search"
              >
                <X size={16} />
              </button>
            )}
          </div>
          <button
            onClick={fetchDOMTree}
            disabled={isLoading || !url}
            className="px-4 py-2 bg-app-primary text-[color:var(--color-contrast-light)] rounded-lg hover:bg-[color:var(--color-primary-blue-700)] disabled:opacity-50 disabled:cursor-not-allowed transition-colors flex items-center gap-2"
          >
            {isLoading ? (
              <>
                <Loader size={16} className="animate-spin" />
                Loading DOM...
              </>
            ) : (
              <>
                <Monitor size={16} />
                Fetch DOM Tree
              </>
            )}
          </button>
        </div>

        {domTree ? (
          <div className="bg-flow-bg border border-[color:var(--color-neutral-gray-700)] rounded-lg">
            <div className="p-3 border-b border-[color:var(--color-neutral-gray-700)]">
              <h3 className="text-sm font-medium text-surface flex items-center gap-2">
                <Code size={16} />
                DOM Tree Inspector
              </h3>
              <p className="text-xs text-[color:var(--color-neutral-gray-400)] mt-1">
                Click on any element to select it. Interactive elements are highlighted in blue.
              </p>
            </div>
            
            <div className="p-2 max-h-96 overflow-y-auto font-mono text-xs">
              {renderNode(domTree)}
            </div>
            
            {selectedNode && (
              <div className="p-3 border-t border-[color:var(--color-neutral-gray-700)]">
                <h4 className="text-sm font-medium text-surface mb-2">Selected Element</h4>
                <div className="space-y-1 text-xs">
                  <p><span className="text-[color:var(--color-neutral-gray-400)]">Tag:</span> {selectedNode.tagName.toLowerCase()}</p>
                  <p><span className="text-[color:var(--color-neutral-gray-400)]">Selector:</span> <code className="text-[color:var(--color-primary-blue-300)]">{selectedNode.selector}</code></p>
                  {selectedNode.text && (
                    <p><span className="text-[color:var(--color-neutral-gray-400)]">Text:</span> "{selectedNode.text.substring(0, 100)}"</p>
                  )}
                  {selectedNode.id && (
                    <p><span className="text-[color:var(--color-neutral-gray-400)]">ID:</span> {selectedNode.id}</p>
                  )}
                  {selectedNode.className && (
                    <p><span className="text-[color:var(--color-neutral-gray-400)]">Classes:</span> {selectedNode.className}</p>
                  )}
                </div>
              </div>
            )}
          </div>
        ) : (
          <div className="text-center py-8 text-[color:var(--color-neutral-gray-500)]">
            <Monitor size={32} className="mx-auto mb-2 opacity-50" />
            <p className="text-sm">Click "Fetch DOM Tree" to inspect the page structure</p>
            <p className="text-xs mt-2">This will extract all interactive elements from the page</p>
          </div>
        )}
      </div>
    </div>
  );
};

export default BrowserInspectorTab;
