import { render, type RenderOptions } from '@testing-library/react';
import type { ReactElement } from 'react';

// The application shell owns its providers. Keep the same entry point for
// component tests and allow a wrapper for tests with additional context.
export function renderWithProviders(ui: ReactElement, options?: RenderOptions) {
  return render(ui, options);
}
