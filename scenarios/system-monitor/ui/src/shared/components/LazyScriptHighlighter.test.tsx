import { waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { renderWithProviders } from '../../test-utils/renderWithProviders';
import { ScriptHighlighter } from './LazyScriptHighlighter';

afterEach(() => { window.history.replaceState({}, '', '/'); });

describe('ScriptHighlighter', () => {
  it('selects appearance-specific syntax colors and a shared theme surface', async () => {
    const commentColors: string[] = [];
    for (const theme of ['light', 'dark'] as const) {
      window.history.replaceState({}, '', `/?theme=${theme}`);
      const { container, unmount } = renderWithProviders(
        <ScriptHighlighter content={'# Explain the operation\nprintf "ready\\n"'} />,
      );
      await waitFor(() => { expect(container.querySelector('code.language-bash')).not.toBeNull(); });
      const comment = Array.from(container.querySelectorAll<HTMLElement>('.token'))
        .find(token => token.textContent?.includes('Explain the operation'));
      const code = container.querySelector<HTMLElement>('pre');
      expect(comment?.style.color).toBeTruthy();
      expect(code?.style.background).toBe('var(--color-surface-sunken)');
      commentColors.push(comment?.style.color ?? '');
      unmount();
    }
    expect(new Set(commentColors).size).toBe(2);
  });
});
