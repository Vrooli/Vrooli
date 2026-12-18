/**
 * @libraryId react-component-library:markdown-renderer
 * @displayName markdown-renderer
 * @description Reusable markdown-renderer component implementation for the React component library.
 * @version 0.5.7
 * @tags []
 * @deps {"react":"^18","react-markdown":"^10.1.0","remark-gfm":"^4.0.1"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { StyleSheet, useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import {
  MarkdownTimeMention,
  TimeMentionProvider,
  remarkTimeMentions,
  type TimeAnchorInput,
} from "@vrooli/react-component-library/TimeMention/1";

import {
  Children,
  Component,
  cloneElement,
  Fragment,
  isValidElement,
  type ErrorInfo,
  type MouseEvent,
  type PointerEvent as ReactPointerEvent,
  type ReactElement,
  type ReactNode,
  useEffect,
  useLayoutEffect,
  useCallback,
  useMemo,
  useRef,
  useState,
} from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { CodeBlock } from "@vrooli/react-component-library/code-block/0";
import {
  InlineCode,
  type InlineTokenResolution,
} from "@vrooli/react-component-library/inline-code/0";
import { MermaidDiagram } from "@vrooli/react-component-library/mermaid-diagram/0";
import { Tooltip, TooltipParts } from "@vrooli/react-component-library/Tooltip/1";

export type { InlineTokenResolution };
export { CodeBlock, InlineCode, MermaidDiagram };

const deferredParseMinLength = 1200;
const deferredParseRootMargin = "600px 0px";

const markdownStyles = `
[data-rcl-markdown] { min-inline-size: 0; overflow-wrap: break-word; color: var(--color-foreground); font: var(--text-body); line-height: 1.55; }
[data-rcl-markdown] a, [data-rcl-markdown] .rcl-md__link, [data-rcl-markdown].rcl-md__link { color: var(--color-primary-text); text-decoration: underline; text-underline-offset: var(--space-3xs); }
[data-rcl-markdown] .rcl-md__blockquote { margin-block: var(--space-sm); border-inline-start: var(--border-strong) solid var(--color-accent); padding-inline-start: var(--space-sm); color: var(--color-muted-foreground); font-style: italic; }
[data-rcl-markdown] table { min-inline-size: 100%; border-collapse: collapse; font: var(--text-body); }
[data-rcl-markdown] th, [data-rcl-markdown] td { border: var(--border-hairline) solid var(--color-border); padding: var(--space-2xs) var(--space-xs); text-align: start; overflow-wrap: break-word; }
[data-rcl-markdown] .rcl-md__error { padding: var(--space-sm); color: var(--color-danger-foreground); font: var(--text-caption); }
[data-rcl-markdown-plain] { white-space: pre-wrap; }
[data-rcl-markdown-link-preview] { display: grid; gap: var(--space-2xs); max-inline-size: min(20rem, calc(100vw - 2rem)); }
[data-rcl-markdown-link-preview] img { max-inline-size: 100%; max-block-size: 8rem; object-fit: cover; }
`;

/**
 * The resizable table's own rules, keyed to the table rather than to the
 * renderer.
 *
 * 0.4.4 scoped these under `[data-rcl-markdown]` and shipped them in the
 * renderer's sheet. A consumer that renders its own markdown and uses only
 * `ResizableMarkdownTable` — which is what the export exists for — got neither
 * the scope nor the sheet: the handle was an unstyled, zero-size button with
 * no `touch-action`, so no column could be resized, by mouse or by touch.
 *
 * A touch screen has no hover to reveal a handle, so a coarse pointer gets a
 * wider target and a grip that is always drawn.
 */
const resizableTableStyles = `
[data-rcl-md-table] { margin-block: var(--space-sm); max-inline-size: 100%; overflow-x: auto; }
[data-rcl-md-table] th { position: relative; }
[data-rcl-md-resize-handle] { position: absolute; z-index: 1; inset-block: 0; inset-inline-end: -6px; inline-size: 12px; margin: 0; padding: 0; border: 0; background: transparent; cursor: col-resize; touch-action: none; }
[data-rcl-md-resize-handle]::after { content: ""; position: absolute; inset-block: 20%; inset-inline-start: 5px; inline-size: 2px; border-radius: var(--radius-pill); background: transparent; transition: background-color var(--dur-quick) var(--ease-standard); }
[data-rcl-md-resize-handle]:hover::after, [data-rcl-md-resize-handle]:focus-visible::after { background: var(--color-accent); }
@media (pointer: coarse) {
  [data-rcl-md-resize-handle] { inset-inline-end: -12px; inline-size: 24px; }
  [data-rcl-md-resize-handle]::after { inset-inline-start: 11px; background: var(--color-border-strong); }
}
`;

/**
 * Preserve prose paths as text nodes. The plugin is intentionally a no-op: it
 * is an opt-in seam for consumers that need path-aware remark processing.
 */
export function remarkProsePaths() {
  return () => undefined;
}

export interface MarkdownRendererProps {
  content: string;
  className?: string;
  inline?: boolean;
  /** Render the changing stream literally until the caller marks it complete. */
  isStreaming?: boolean;
  /** Parse long content only when it approaches the viewport. Defaults to false. */
  deferOffscreenParsing?: boolean;
  /** Resolve link metadata on first hover or keyboard focus. */
  resolveLinkPreview?: (
    href: string,
  ) => MarkdownLinkPreview | null | Promise<MarkdownLinkPreview | null>;
  resolveInlineToken?: (text: string) => InlineTokenResolution | null;
  looksLikeFileReference?: (text: string) => boolean;
  onLinkClick?: (href: string, event: MouseEvent<HTMLAnchorElement>) => void;
  onFileReferenceClick?: (path: string) => void;
  onMermaidOpen?: (code: string) => void;
  /**
   * When the text was written — a message's send time, a file's modified
   * time. Times without a date and words like "yesterday" resolve against it;
   * without it they render as written. Left undefined, an enclosing
   * `TimeMentionProvider` supplies it.
   */
  timeAnchor?: TimeAnchorInput;
  /** Detect times, dates and durations in prose. On by default. */
  timeMentions?: boolean;
}

export interface MarkdownLinkPreview {
  title?: string;
  description?: string;
  siteName?: string;
  favicon?: string;
  image?: string;
}

export interface ResizableMarkdownTableProps {
  children?: ReactNode;
  minColumnWidth?: number;
}

type TablePart = ReactElement<{ children?: ReactNode }>;

const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value));

const elementName = (element: ReactElement): string => {
  if (typeof element.type === "string") return element.type;
  const component = element.type as { displayName?: string; name?: string };
  return component.displayName ?? component.name ?? "";
};

const isHeaderPart = (part: ReactNode): part is TablePart => {
  if (!isValidElement<{ children?: ReactNode }>(part)) return false;
  if (elementName(part) === "thead") return true;
  const row = Children.toArray(part.props.children)[0];
  const cell = isValidElement<{ children?: ReactNode }>(row)
    ? Children.toArray(row.props.children)[0]
    : null;
  return isValidElement(cell) && elementName(cell) === "th";
};

type MarkdownLinkProps = {
  href?: string;
  title?: string;
  target?: string;
  rel?: string;
  className?: string;
  children?: ReactNode;
  onLinkClick?: (href: string, event: MouseEvent<HTMLAnchorElement>) => void;
  resolveLinkPreview?: MarkdownRendererProps["resolveLinkPreview"];
};

type LinkPreviewState =
  | { href: string; status: "loading" }
  | { href: string; status: "ready"; preview: MarkdownLinkPreview | null };

function MarkdownLink({
  href = "",
  title,
  target,
  rel,
  className,
  children,
  onLinkClick,
  resolveLinkPreview,
}: MarkdownLinkProps) {
  const [previewState, setPreviewState] = useState<LinkPreviewState | null>(null);
  const preview = previewState?.href === href ? previewState : null;
  const requestPreview = useCallback(() => {
    if (!href || !resolveLinkPreview || preview) return;
    setPreviewState({ href, status: "loading" });
    void Promise.resolve()
      .then(() => resolveLinkPreview(href))
      .then(
        (result) => setPreviewState({ href, status: "ready", preview: result }),
        () => setPreviewState({ href, status: "ready", preview: null }),
      );
  }, [href, preview, resolveLinkPreview]);
  const domain = (() => {
    try {
      return new URL(href).hostname;
    } catch {
      return href;
    }
  })();
  const data = preview?.status === "ready" ? preview.preview : null;
  const previewContent =
    preview?.status === "loading" ? (
      "Loading preview…"
    ) : (
      <span data-rcl-markdown-link-preview>
        {data?.favicon ? <img src={data.favicon} alt="" /> : null}
        {data?.siteName ? <span>{data.siteName}</span> : null}
        {data?.title ? <strong>{data.title}</strong> : null}
        {data?.description ? <span>{data.description}</span> : null}
        {data?.image ? <img src={data.image} alt="" /> : null}
        {!data?.title && !data?.description ? <span>{domain}</span> : null}
      </span>
    );
  const anchor = (
    <a
      href={href || undefined}
      title={title}
      target={target}
      rel={rel}
      data-testid="react-component-library:markdown-renderer.link"
      onClick={(event) => onLinkClick?.(href, event)}
      className={`rcl-md__link ${className ?? ""}`}
    >
      {children}
    </a>
  );

  if (!href || !resolveLinkPreview) return anchor;
  return (
    <Tooltip>
      <TooltipParts.Trigger asChild onPointerEnter={requestPreview} onFocus={requestPreview}>
        {anchor}
      </TooltipParts.Trigger>
      <TooltipParts.Content>{previewContent}</TooltipParts.Content>
    </Tooltip>
  );
}

/**
 * The markdown table keeps its natural content-based sizing until a user
 * touches a boundary. Once a boundary is moved, the two adjacent columns
 * share the delta, so the table does not silently grow or squeeze every other
 * column. The handles live in the header and also expose keyboard resizing.
 *
 * It carries its own stylesheet, so it resizes wherever it is rendered, not
 * only inside this package's renderer. See `resizableTableStyles`.
 */
export function ResizableMarkdownTable({
  children,
  minColumnWidth = 72,
}: ResizableMarkdownTableProps) {
  useLibraryStyleSheet(
    "react-component-library:ResizableMarkdownTable",
    "0.4.5",
    resizableTableStyles,
  );
  const tableRef = useRef<HTMLTableElement>(null);
  const [widths, setWidths] = useState<number[] | null>(null);
  const dragRef = useRef<{ index: number; startX: number; initial: number[] } | null>(null);
  const parts = Children.toArray(children);
  const header = parts.find(isHeaderPart);
  const headerRows = header ? Children.toArray(header.props.children) : [];
  const firstRow = headerRows[0] as TablePart | undefined;
  const columnCount =
    firstRow && isValidElement(firstRow) ? Children.count(firstRow.props.children) : 0;

  const measureWidths = useCallback(() => {
    const cells = Array.from(
      tableRef.current?.querySelectorAll<HTMLElement>("thead tr:first-child > th") ?? [],
    );
    const measured = cells.map((cell) => cell.getBoundingClientRect().width);
    if (measured.length === columnCount && measured.every((width) => width > 0)) return measured;
    const fallbackWidth = Math.max(
      minColumnWidth,
      (tableRef.current?.clientWidth || 640) / Math.max(columnCount, 1),
    );
    return Array.from({ length: columnCount }, () => fallbackWidth);
  }, [columnCount, minColumnWidth]);

  useLayoutEffect(() => {
    if (!tableRef.current || widths || columnCount === 0) return;
    const frame = requestAnimationFrame(() => {
      const measured = measureWidths();
      if (measured.length === columnCount && measured.every((width) => width > 0))
        setWidths(measured);
    });
    return () => cancelAnimationFrame(frame);
  }, [columnCount, measureWidths, widths]);

  useEffect(() => {
    const onMove = (event: PointerEvent) => {
      const drag = dragRef.current;
      if (!drag) return;
      const left = drag.initial[drag.index] ?? 0;
      const right = drag.initial[drag.index + 1] ?? 0;
      const nextLeft = clamp(
        left + event.clientX - drag.startX,
        minColumnWidth,
        left + right - minColumnWidth,
      );
      const delta = nextLeft - left;
      const next = [...drag.initial];
      next[drag.index] = nextLeft;
      next[drag.index + 1] = right - delta;
      setWidths(next);
    };
    const onUp = () => {
      dragRef.current = null;
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    return () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
    };
  }, [minColumnWidth]);

  const beginResize = (index: number, event: ReactPointerEvent<HTMLButtonElement>) => {
    event.preventDefault();
    event.stopPropagation();
    const initial = widths ?? measureWidths();
    if (initial.length !== columnCount) return;
    dragRef.current = { index, startX: event.clientX, initial };
    setWidths(initial);
  };

  const adjustResize = (index: number, delta: number) => {
    const initial = widths ?? measureWidths();
    const left = initial[index] ?? 0;
    const right = initial[index + 1] ?? 0;
    const nextLeft = clamp(left + delta, minColumnWidth, left + right - minColumnWidth);
    const next = [...initial];
    next[index] = nextLeft;
    next[index + 1] = right - (nextLeft - left);
    setWidths(next);
  };

  const enhanceHeader = (part: ReactNode) => {
    if (!isHeaderPart(part)) return part;
    const rows = Children.toArray(part.props.children);
    const row = rows[0];
    if (!row || !isValidElement(row)) return part;
    const rowElement = row as ReactElement<{ children?: ReactNode }>;
    const cells = Children.toArray(rowElement.props.children);
    const enhancedRow = cloneElement(
      rowElement,
      {},
      cells.map((cell, index) => {
        if (
          !isValidElement<{ children?: ReactNode; "aria-label"?: string }>(cell) ||
          index >= cells.length - 1
        )
          return cell;
        const value = widths?.[index] ?? 0;
        const headerLabel =
          Children.toArray(cell.props.children)
            .filter(
              (child): child is string | number =>
                typeof child === "string" || typeof child === "number",
            )
            .join("")
            .trim() || undefined;
        return cloneElement(cell, {
          ...(headerLabel ? { "aria-label": headerLabel } : {}),
          children: (
            <>
              {cell.props.children}
              {/* eslint-disable jsx-a11y/no-interactive-element-to-noninteractive-role -- A keyboard-operable column splitter follows the ARIA window-splitter pattern. */}
              <button
                data-testid="react-component-library:markdown-renderer.column-resize"
                type="button"
                role="separator"
                aria-orientation="vertical"
                aria-label={`Resize column ${index + 1}`}
                aria-valuemin={minColumnWidth}
                aria-valuemax={Math.max(
                  minColumnWidth,
                  value + (widths?.[index + 1] ?? 0) - minColumnWidth,
                )}
                aria-valuenow={Math.round(value)}
                tabIndex={0}
                data-rcl-md-resize-handle
                onPointerDown={(event) => beginResize(index, event)}
                onKeyDown={(event) => {
                  if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
                    event.preventDefault();
                    adjustResize(index, event.key === "ArrowLeft" ? -16 : 16);
                  }
                }}
              />
              {/* eslint-enable jsx-a11y/no-interactive-element-to-noninteractive-role */}
            </>
          ),
        });
      }),
    );
    return cloneElement(part, {}, [enhancedRow, ...rows.slice(1)]);
  };

  const totalWidth = widths?.reduce((sum, width) => sum + width, 0);
  return (
    <div className="rcl-md__table-scroll" data-rcl-md-table="">
      <table
        ref={tableRef}
        style={totalWidth ? { width: `${totalWidth}px`, tableLayout: "fixed" } : undefined}
      >
        {widths ? (
          <colgroup>
            {widths.map((width, index) => (
              <col key={index} style={{ width: `${width}px` }} />
            ))}
          </colgroup>
        ) : null}
        {parts.map((part, index) => (
          <Fragment key={index}>
            {header && index === parts.indexOf(header) ? enhanceHeader(part) : part}
          </Fragment>
        ))}
      </table>
    </div>
  );
}

class MarkdownErrorBoundary extends Component<
  { content: string; children: ReactNode },
  { failed: boolean }
> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  componentDidCatch(_error: Error, _info: ErrorInfo) {}
  render() {
    return this.state.failed ? (
      <pre className="rcl-md__error">{this.props.content}</pre>
    ) : (
      this.props.children
    );
  }
}

export const MarkdownRenderer = withClassName(function MarkdownRenderer({
  content,
  className,
  inline = false,
  isStreaming = false,
  deferOffscreenParsing = false,
  resolveLinkPreview,
  resolveInlineToken,
  looksLikeFileReference,
  onLinkClick,
  onFileReferenceClick,
  onMermaidOpen,
  timeAnchor,
  timeMentions = true,
}: MarkdownRendererProps) {
  const containerRef = useRef<HTMLElement | null>(null);
  const setContainerRef = useCallback((element: HTMLDivElement | HTMLSpanElement | null) => {
    containerRef.current = element;
  }, []);
  const [parsedContent, setParsedContent] = useState<string | null>(null);
  const shouldDeferParsing =
    !isStreaming && deferOffscreenParsing && content.length > deferredParseMinLength;
  const shouldParseMarkdown = !isStreaming && (!shouldDeferParsing || parsedContent === content);

  useEffect(() => {
    if (!shouldDeferParsing) return;
    const element = containerRef.current;
    if (!element || typeof IntersectionObserver === "undefined") {
      setParsedContent(content);
      return;
    }

    const observer = new IntersectionObserver(
      ([entry]) => {
        if (!entry?.isIntersecting) return;
        setParsedContent(content);
        observer.disconnect();
      },
      { rootMargin: deferredParseRootMargin },
    );
    observer.observe(element);
    return () => observer.disconnect();
  }, [content, shouldDeferParsing]);

  const components = useMemo(
    () => ({
      code: ({ children, className: codeClass }: { children?: ReactNode; className?: string }) => {
        const text = (
          typeof children === "string"
            ? children
            : typeof children === "number"
              ? String(children)
              : ""
        ).replace(/\n$/, "");
        const language = codeClass?.replace(/^language-/, "");
        if (language === "mermaid")
          return <MermaidDiagram code={text} onMermaidOpen={onMermaidOpen} />;
        if (language) return <CodeBlock code={text} language={language} />;
        return (
          <InlineCode
            resolveInlineToken={resolveInlineToken}
            looksLikeFileReference={looksLikeFileReference}
            onLinkClick={onLinkClick}
            onFileReferenceClick={onFileReferenceClick}
          >
            {text}
          </InlineCode>
        );
      },
      a: ({
        href,
        title,
        target,
        rel,
        className: linkClassName,
        children,
      }: {
        href?: string;
        title?: string;
        target?: string;
        rel?: string;
        className?: string;
        children?: ReactNode;
      }) => (
        <MarkdownLink
          href={href}
          title={title}
          target={target}
          rel={rel}
          className={linkClassName}
          onLinkClick={onLinkClick}
          resolveLinkPreview={resolveLinkPreview}
        >
          {children}
        </MarkdownLink>
      ),
      blockquote: ({ children }: { children?: ReactNode }) => (
        <blockquote className="rcl-md__blockquote">{children}</blockquote>
      ),
      table: ({ children }: { children?: ReactNode }) => (
        <ResizableMarkdownTable>{children}</ResizableMarkdownTable>
      ),
      th: ({ children }: { children?: ReactNode }) => <th>{children}</th>,
      td: ({ children }: { children?: ReactNode }) => <td>{children}</td>,
      time: MarkdownTimeMention,
    }),
    [
      looksLikeFileReference,
      onFileReferenceClick,
      onLinkClick,
      onMermaidOpen,
      resolveInlineToken,
      resolveLinkPreview,
    ],
  );
  if (!content) return null;
  const Wrapper = inline ? "span" : "div";
  return (
    <MarkdownErrorBoundary content={content}>
      <Wrapper
        ref={setContainerRef}
        className={`rcl-md__root ${className ?? ""}`}
        data-rcl-markdown
      >
        <StyleSheet
          libraryId="react-component-library:markdown-renderer"
          version="0.5.7"
          css={markdownStyles}
        />
        {shouldParseMarkdown ? (
          <TimeMentionProvider anchor={timeAnchor}>
            <ReactMarkdown
              remarkPlugins={
                timeMentions
                  ? [remarkGfm, remarkProsePaths, remarkTimeMentions]
                  : [remarkGfm, remarkProsePaths]
              }
              components={components}
            >
              {content}
            </ReactMarkdown>
          </TimeMentionProvider>
        ) : (
          <span data-rcl-markdown-plain>{content}</span>
        )}
      </Wrapper>
    </MarkdownErrorBoundary>
  );
});

export default MarkdownRenderer;
