import { lazy, Suspense } from 'react';
import { useTheme } from '../theme/ThemeProvider';

// The highlighter and Prism grammar/theme payload are loaded only on demand.
// It is only needed when a script is actually rendered in "view" mode, which is
// never on the initial dashboard paint. Isolating the highlighter behind
// React.lazy keeps that payload out of the main entry chunk AND out of the
// modal/page chunks until the highlighter is genuinely shown — the chunk is
// fetched on first view, with a plain <pre> fallback in the meantime so the
// script content is always legible even before the highlighter loads.

interface InnerHighlighterProps {
  content: string;
  padding: string;
}

const PrismHighlighter = lazy<React.ComponentType<InnerHighlighterProps>>(async () => {
  const [{ default: PrismLight }, { default: bash }, { default: tomorrow }, { default: vs }] = await Promise.all([
    import('react-syntax-highlighter/dist/esm/prism-light'),
    import('react-syntax-highlighter/dist/esm/languages/prism/bash'),
    import('react-syntax-highlighter/dist/esm/styles/prism/tomorrow'),
    import('react-syntax-highlighter/dist/esm/styles/prism/vs'),
  ]);
  PrismLight.registerLanguage('bash', bash);

  const Highlighter = ({ content, padding }: InnerHighlighterProps) => {
    const { theme } = useTheme();
    const syntaxTheme = theme === 'dark' ? tomorrow : vs;
    return (
      <PrismLight
        language="bash"
        style={{
          ...syntaxTheme,
          'pre[class*="language-"]': {
            ...syntaxTheme['pre[class*="language-"]'],
            background: 'var(--color-surface-sunken)',
            margin: 0,
            padding,
            fontSize: 'var(--font-size-sm)',
            fontFamily: 'var(--font-mono)',
            lineHeight: '1.5',
          },
        }}
        customStyle={{
          background: 'var(--color-surface-sunken)',
          margin: 0,
          fontSize: 'var(--font-size-sm)',
          fontFamily: 'var(--font-mono)',
        }}
      >
        {content}
      </PrismLight>
    );
  };

  return { default: Highlighter };
});

export interface ScriptHighlighterProps {
  content: string;
  /** Padding applied to the highlighted block + the plain-text fallback. */
  padding?: string;
}

/**
 * Renders bash script content with Prism syntax highlighting, lazy-loading the
 * highlighter on demand. While the highlighter chunk is in flight, the raw
 * script is shown in a monospace <pre> so content is never blank.
 */
export const ScriptHighlighter = ({ content, padding = 'var(--space-sm)' }: ScriptHighlighterProps) => {
  const fallback = (
    <pre
      style={{
        background: 'var(--color-surface-sunken)',
        margin: 0,
        padding,
        fontSize: 'var(--font-size-sm)',
        fontFamily: 'var(--font-mono)',
        lineHeight: '1.5',
        whiteSpace: 'pre',
        overflow: 'auto',
        color: 'var(--color-foreground)',
      }}
    >
      {content}
    </pre>
  );

  return (
    <Suspense fallback={fallback}>
      <PrismHighlighter content={content} padding={padding} />
    </Suspense>
  );
};
