import { useState, lazy, Suspense, type CSSProperties, type MouseEvent as ReactMouseEvent } from 'react';
import { ChevronLeft, ChevronRight } from 'lucide-react';

const NodePalette = lazy(() => import('@/domains/workflows/builder/NodePalette'));

function Sidebar() {
  const COLLAPSED_WIDTH = 48;
  const MIN_WIDTH = 220;
  const MAX_WIDTH = 420;
  const DEFAULT_WIDTH = 256;

  const clampWidth = (value: number) => Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, value));
  const getInitialCollapsed = () => {
    if (typeof window === 'undefined') {
      return false;
    }
    return window.matchMedia('(max-width: 768px)').matches;
  };

  const [isCollapsed, setIsCollapsed] = useState(getInitialCollapsed);
  const [sidebarWidth, setSidebarWidth] = useState(DEFAULT_WIDTH);
  const [savedWidth, setSavedWidth] = useState(DEFAULT_WIDTH);
  const [isResizing, setIsResizing] = useState(false);
  const sidebarSizeStyle = {
    '--recording-sidebar-width': `${isCollapsed ? COLLAPSED_WIDTH : sidebarWidth}px`,
  } as CSSProperties;

  const handleToggleCollapse = () => {
    setIsCollapsed((prev) => {
      if (prev) {
        setSidebarWidth(() => clampWidth(savedWidth));
        return false;
      }

      setSavedWidth(sidebarWidth);
      return true;
    });
  };

  const handleResizeMouseDown = (event: ReactMouseEvent<HTMLDivElement>) => {
    if (isCollapsed) {
      return;
    }

    event.preventDefault();
    event.stopPropagation();

    const startX = event.clientX;
    const startWidth = sidebarWidth;

    setIsResizing(true);
    document.body.style.userSelect = 'none';
    document.body.style.cursor = 'col-resize';

    const onMouseMove = (moveEvent: MouseEvent) => {
      const deltaX = moveEvent.clientX - startX;
      const nextWidth = clampWidth(startWidth + deltaX);
      setSidebarWidth(nextWidth);
      setSavedWidth(nextWidth);
    };

    const onMouseUp = () => {
      setIsResizing(false);
      document.body.style.userSelect = '';
      document.body.style.cursor = '';
      window.removeEventListener('mousemove', onMouseMove);
      window.removeEventListener('mouseup', onMouseUp);
    };

    window.addEventListener('mousemove', onMouseMove);
    window.addEventListener('mouseup', onMouseUp);
  };

  const handleResizeKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    const step = event.shiftKey ? 64 : 16;
    const nextWidth = event.key === 'ArrowLeft' ? sidebarWidth - step
      : event.key === 'ArrowRight' ? sidebarWidth + step
      : event.key === 'Home' ? MIN_WIDTH
      : event.key === 'End' ? MAX_WIDTH
      : null;
    if (nextWidth === null || isCollapsed) return;
    event.preventDefault();
    const boundedWidth = clampWidth(nextWidth);
    setSidebarWidth(boundedWidth);
    setSavedWidth(boundedWidth);
  };

  return (
    <div
      className={`w-[var(--recording-sidebar-width)] bg-flow-node border-r border-[color:var(--color-neutral-gray-800)] flex flex-col transition-[width] duration-150 ${
        isResizing ? 'select-none' : ''
      }`}
      style={sidebarSizeStyle}
    >
      <div className="flex items-center justify-between border-b border-[color:var(--color-neutral-gray-800)] px-3 py-2">
        {!isCollapsed && (
          <span className="text-sm font-semibold text-surface uppercase tracking-wide">
          Node Palette
        </span>
        )}
        <button
          type="button"
          onClick={handleToggleCollapse}
          className="p-2 text-subtle hover:text-surface hover:bg-[color:var(--color-neutral-gray-700)] rounded-md transition-colors"
          title={isCollapsed ? 'Expand sidebar' : 'Collapse sidebar'}
          aria-label={isCollapsed ? 'Expand sidebar' : 'Collapse sidebar'}
        >
          {isCollapsed ? <ChevronRight size={18} /> : <ChevronLeft size={18} />}
        </button>
      </div>

      {!isCollapsed && (
        <div className="flex flex-1 min-h-0">
          <div className="flex-1 overflow-y-auto">
            <Suspense
              fallback={
                <div className="p-4 text-sm text-subtle">
                  Loading palette…
                </div>
              }
            >
              <NodePalette />
            </Suspense>
          </div>
          <div
            role="separator"
            aria-orientation="vertical"
            className={`w-1 cursor-col-resize transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-flow-accent focus-visible:outline-offset-2 ${
              isResizing ? 'bg-flow-accent/50' : 'bg-transparent hover:bg-flow-accent/40'
            }`}
            onMouseDown={handleResizeMouseDown}
            onKeyDown={handleResizeKeyDown}
            aria-label="Resize node palette sidebar"
            aria-valuemin={MIN_WIDTH}
            aria-valuemax={MAX_WIDTH}
            aria-valuenow={sidebarWidth}
            tabIndex={0}
          />
        </div>
      )}
    </div>
  );
}

export default Sidebar;
