/**
 * @libraryId react-component-library:mermaid-diagram
 * @displayName mermaid-diagram
 * @description Reusable mermaid-diagram component implementation for the React component library.
 * @version 0.3.6
 * @tags []
 * @deps {"react":"^18","mermaid":"^11.4.0"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import { useCallback, useEffect, useState } from "react";
export const mermaidStyles = `
[data-rcl-mermaid] { min-inline-size: 0; overflow: hidden; margin-block: var(--space-sm); border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-panel); background: var(--color-surface-muted); color: var(--color-foreground); }
[data-rcl-mermaid] .rcl-mermaid__header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-xs); border-block-end: var(--border-hairline) solid var(--color-border); padding: var(--space-xs) var(--space-sm); color: var(--color-muted-foreground); font: var(--text-caption); }
[data-rcl-mermaid] .rcl-mermaid__tabs, [data-rcl-mermaid] .rcl-mermaid__actions { display: flex; flex-wrap: wrap; min-inline-size: 0; align-items: center; gap: var(--space-xs); }
[data-rcl-mermaid] button { border: 0; border-radius: var(--radius-control); background: transparent; color: var(--color-foreground); padding: var(--space-3xs) var(--space-2xs); font: var(--text-label); cursor: pointer; min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-mermaid] button:hover, [data-rcl-mermaid] button[aria-pressed="true"] { background: color-mix(in srgb, var(--color-accent) 10%, transparent); }
[data-rcl-mermaid] button[aria-pressed="true"] { font-weight: 700; }
[data-rcl-mermaid] .rcl-mermaid__body { overflow-x: auto; padding: var(--space-sm); color: var(--color-foreground); font: var(--text-body); }
[data-rcl-mermaid] .rcl-mermaid__error { padding: var(--space-sm); border-inline-start: var(--border-strong) solid var(--color-danger); color: var(--color-foreground); font: var(--text-caption); }
[data-rcl-mermaid] .rcl-mermaid__body > svg { display: block; max-inline-size: 100%; block-size: auto; margin-inline: auto; }
[data-rcl-mermaid] .rcl-mermaid__body > svg, [data-rcl-mermaid] .rcl-mermaid__body foreignObject { overflow: visible; }
`;
/** Copies text and reports `copied` for a moment so the button can confirm it. */
function useCodeCopy(resetAfterMs = 1500) {
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), resetAfterMs);
    return () => window.clearTimeout(timer);
  }, [copied, resetAfterMs]);

  const copy = useCallback(async (value: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      return true;
    } catch {
      setCopied(false);
      return false;
    }
  }, []);

  return { copied, copy };
}

interface MermaidSvgState {
  svg?: string;
  error?: string;
  loading: boolean;
}

/** Renders a definition to SVG with mermaid loaded on demand; an empty definition renders nothing. */
function useMermaidSvg(code: string, debounceMs = 120): MermaidSvgState {
  const [state, setState] = useState<MermaidSvgState>({ loading: true });

  useEffect(() => {
    if (code.trim() === "") {
      setState({ loading: false });
      return;
    }
    let active = true;
    setState({ loading: true });
    const timer = window.setTimeout(() => {
      void import("mermaid")
        .then(({ default: mermaid }) => {
          mermaid.initialize({ startOnLoad: false, securityLevel: "strict" });
          const id = `rcl-mermaid-${Math.random().toString(36).slice(2)}`;
          return mermaid.render(id, code);
        })
        .then(({ svg }) => {
          if (active) setState({ svg, loading: false });
        })
        .catch((reason: unknown) => {
          if (active)
            setState({
              error: reason instanceof Error ? reason.message : "Unable to render Mermaid diagram",
              loading: false,
            });
        });
    }, debounceMs);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [code, debounceMs]);

  return state;
}

export interface MermaidDiagramProps {
  code: string;
  onMermaidOpen?: (code: string) => void;
  sourceLabel?: string;
  diagramLabel?: string;
  openLabel?: string;
  copyLabel?: string;
}

export const MermaidDiagram = withClassName(function MermaidDiagram({
  code,
  onMermaidOpen,
  sourceLabel = "Source",
  diagramLabel = "Diagram",
  openLabel = "Open",
  copyLabel = "Copy",
}: MermaidDiagramProps) {
  const libraryStrings = useStrings();
  const [showSource, setShowSource] = useState(false);
  const { svg, error, loading } = useMermaidSvg(code);
  const { copied, copy } = useCodeCopy();
  const empty = code.trim() === "";
  return (
    <section className="rcl-mermaid" data-rcl-mermaid>
      <StyleSheet
        libraryId="react-component-library:mermaid-diagram"
        version="0.3.6"
        css={mermaidStyles}
      />
      <header className="rcl-mermaid__header">
        <div className="rcl-mermaid__tabs">
          <button
            type="button"
            data-testid="react-component-library:mermaid-diagram.diagram"
            aria-pressed={!showSource}
            onClick={() => setShowSource(false)}
          >
            {diagramLabel}
          </button>
          <button
            type="button"
            data-testid="react-component-library:mermaid-diagram.source"
            aria-pressed={showSource}
            onClick={() => setShowSource(true)}
          >
            {sourceLabel}
          </button>
        </div>
        <div className="rcl-mermaid__actions">
          <button
            type="button"
            data-testid="react-component-library:mermaid-diagram.copy"
            disabled={empty}
            onClick={() => void copy(code)}
          >
            {copied ? libraryStrings("mermaid-diagram.copied", "Copied") : copyLabel}
          </button>
          {onMermaidOpen && (
            <button
              type="button"
              data-testid="react-component-library:mermaid-diagram.open"
              onClick={() => onMermaidOpen(code)}
              className="rcl-mermaid__open"
            >
              {openLabel}
            </button>
          )}
        </div>
      </header>
      {showSource ? (
        <pre className="rcl-mermaid__body">{code}</pre>
      ) : error ? (
        <>
          <p role="alert" className="rcl-mermaid__error">
            {error}
          </p>
          <pre className="rcl-mermaid__body">{code}</pre>
        </>
      ) : empty ? (
        <p className="rcl-mermaid__body" data-rcl-mermaid-empty>
          {libraryStrings("mermaid-diagram.empty", "No diagram to show.")}
        </p>
      ) : loading ? (
        <p className="rcl-mermaid__body">
          {libraryStrings("mermaid-diagram.rendering", "Rendering diagram…")}
        </p>
      ) : (
        <div className="rcl-mermaid__body" dangerouslySetInnerHTML={{ __html: svg ?? "" }} />
      )}
    </section>
  );
});
