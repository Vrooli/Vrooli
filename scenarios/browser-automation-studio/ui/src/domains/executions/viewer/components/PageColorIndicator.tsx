/**
 * PageColorIndicator Component
 *
 * A small colored dot that indicates which page/tab a timeline entry belongs to.
 * Uses consistent colors from the ExecutionTabBar color palette.
 */

import { useMemo } from 'react';
import type { CSSProperties } from 'react';
import type { ExecutionPage } from '../../store';

/** Color palette for page indicators (must match ExecutionTabBar). */
const PAGE_COLORS = [
  { bg: 'bg-[color:var(--color-primary-blue-500)]', text: 'text-[color:var(--color-primary-blue-500)]', border: 'border-[color:var(--color-primary-blue-500)]', hex: 'var(--color-primary-blue-500)' },
  { bg: 'bg-[color:var(--color-success-emerald-500)]', text: 'text-[color:var(--color-success-emerald-500)]', border: 'border-[color:var(--color-success-emerald-500)]', hex: 'var(--color-success-emerald-500)' },
  { bg: 'bg-[color:var(--color-accent-purple-500)]', text: 'text-[color:var(--color-accent-purple-500)]', border: 'border-[color:var(--color-accent-purple-500)]', hex: 'var(--color-accent-violet-500)' },
  { bg: 'bg-[color:var(--color-warning-orange-500)]', text: 'text-[color:var(--color-warning-orange-500)]', border: 'border-[color:var(--color-warning-orange-500)]', hex: 'var(--color-warning-orange-500)' },
  { bg: 'bg-[color:var(--color-accent-pink-500)]', text: 'text-[color:var(--color-accent-pink-500)]', border: 'border-[color:var(--color-accent-pink-500)]', hex: 'var(--color-accent-pink-500)' },
  { bg: 'bg-[color:var(--color-info-cyan-500)]', text: 'text-[color:var(--color-info-cyan-500)]', border: 'border-[color:var(--color-info-cyan-500)]', hex: 'var(--color-info-cyan-500)' },
  { bg: 'bg-[color:var(--color-warning-yellow-500)]', text: 'text-[color:var(--color-warning-yellow-500)]', border: 'border-[color:var(--color-warning-yellow-500)]', hex: 'var(--color-warning-yellow-500)' },
  { bg: 'bg-[color:var(--color-danger-rose-500)]', text: 'text-[color:var(--color-danger-rose-500)]', border: 'border-[color:var(--color-danger-rose-500)]', hex: 'var(--color-danger-rose-500)' },
];

/** Default color fallback if somehow we can't find a color. */
const DEFAULT_PAGE_COLOR = PAGE_COLORS[0] ?? { bg: 'bg-[color:var(--color-primary-blue-500)]', text: 'text-[color:var(--color-primary-blue-500)]', border: 'border-[color:var(--color-primary-blue-500)]', hex: 'var(--color-primary-blue-500)' };

/** Get consistent color for a page based on its index. */
function getPageColor(pageIndex: number) {
  return PAGE_COLORS[pageIndex % PAGE_COLORS.length] ?? DEFAULT_PAGE_COLOR;
}

interface PageColorIndicatorProps {
  /** The page ID to show the color for. */
  pageId?: string;
  /** List of all pages for color lookup. */
  pages: ExecutionPage[];
  /** Size variant. */
  size?: 'sm' | 'md' | 'lg';
  /** Whether to show the page title on hover. */
  showTooltip?: boolean;
  /** Additional CSS classes. */
  className?: string;
}

export function PageColorIndicator({
  pageId,
  pages,
  size = 'sm',
  showTooltip = true,
  className = '',
}: PageColorIndicatorProps) {
  const pageInfo = useMemo(() => {
    if (!pageId || pages.length <= 1) return null;
    const index = pages.findIndex((p) => p.id === pageId);
    if (index < 0) return null;
    const page = pages[index];
    if (!page) return null;
    return {
      page,
      color: getPageColor(index),
      index,
    };
  }, [pageId, pages]);

  // Don't render if single page or page not found
  if (!pageInfo) return null;

  const sizeClasses = {
    sm: 'w-2 h-2',
    md: 'w-2.5 h-2.5',
    lg: 'w-3 h-3',
  };

  return (
    <span
      className={`inline-block rounded-full flex-shrink-0 ${pageInfo.color.bg} ${sizeClasses[size]} ${className}`}
      title={showTooltip ? `Page ${pageInfo.index + 1}: ${pageInfo.page.title || pageInfo.page.url}` : undefined}
    />
  );
}

interface PageBadgeProps {
  /** The page ID to show the badge for. */
  pageId?: string;
  /** List of all pages for lookup. */
  pages: ExecutionPage[];
  /** Whether to show the badge in compact mode. */
  compact?: boolean;
  /** Additional CSS classes. */
  className?: string;
}

/** A more detailed page badge with color and abbreviated title. */
export function PageBadge({ pageId, pages, compact = false, className = '' }: PageBadgeProps) {
  const pageInfo = useMemo(() => {
    if (!pageId || pages.length <= 1) return null;
    const index = pages.findIndex((p) => p.id === pageId);
    if (index < 0) return null;
    const page = pages[index];
    if (!page) return null;
    return {
      page,
      color: getPageColor(index),
      index,
    };
  }, [pageId, pages]);

  // Get short label for the page - must be called unconditionally
  const label = useMemo(() => {
    if (!pageInfo) return '';
    const { page, index } = pageInfo;
    if (page.isInitial) return 'main';
    // Try to get a meaningful short label from the URL
    try {
      const url = new URL(page.url);
      const pathSegments = url.pathname.split('/').filter(Boolean);
      const path = pathSegments[pathSegments.length - 1];
      if (path && path.length <= 10) return path;
    } catch {
      // ignore
    }
    return `tab ${index + 1}`;
  }, [pageInfo]);

  // Don't render if single page or page not found
  if (!pageInfo) return null;

  const { page, color } = pageInfo;
  const badgeColorStyle = { '--page-badge-color': color.hex } as CSSProperties;

  if (compact) {
    return (
      <span
        className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[9px] font-medium bg-[color:var(--page-badge-color)]/[0.125] text-[color:var(--page-badge-color)] ${className}`}
        style={badgeColorStyle}
        title={`${page.title || page.url}`}
      >
        <span className={`w-1.5 h-1.5 rounded-full ${color.bg}`} />
        {label}
      </span>
    );
  }

  return (
    <span
      className={`inline-flex items-center gap-1.5 px-2 py-1 rounded-md text-xs font-medium bg-[color:var(--page-badge-color)]/[0.08235] text-[color:var(--page-badge-color)] ${className}`}
      style={badgeColorStyle}
      title={`${page.title || page.url}`}
    >
      <span className={`w-2 h-2 rounded-full ${color.bg}`} />
      {label}
    </span>
  );
}

export default PageColorIndicator;
