import { screen, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '../../test-utils/renderWithProviders';
import { describe, expect, it } from 'vitest';
import { ScriptHighlighter } from './LazyScriptHighlighter';

describe('development-only and lazy script surfaces', () => {
  it('renders readable script text while the highlighter is loading', async () => {
    const { container } = render(<ScriptHighlighter content="echo hello" padding="1rem" />);
    expect(screen.getByText('echo hello')).toBeInTheDocument();
    await waitFor(() => { expect(container.querySelector('code.language-bash')).toBeInTheDocument(); }, { timeout: 8_000 });
  }, 10_000);

});
